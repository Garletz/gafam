package main

// sms_fallback.go — outbound SMS continuity when the relay phone is off.
//
// Normal path: the web/agents queue an SMS in gafam_outbox; the Android APK
// polls it every second and sends it through the SIM (`via='sim'`).
// Fallback path: when the APK has been silent for more than the presence
// window, the VPC sends the queued SMS through Twilio (`SMS_CLOUD_FROM`,
// default the Twilio US number) and marks the gafam_sms row `via='cloud'`.
// Cloud-sent messages and cloud inbound replies are exposed to the APK via
// /api/auth/sms/cloud-sync so the native SMS store is caught up on wake-up.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type smsFallbackConfig struct {
	Enabled    bool
	From       string
	StatusURL  string
	AccountSID string
	AuthToken  string
}

func loadSmsFallbackConfig() smsFallbackConfig {
	sid := strings.TrimSpace(os.Getenv("TWILIO_ACCOUNT_SID"))
	tok := strings.TrimSpace(os.Getenv("TWILIO_AUTH_TOKEN"))
	from := strings.TrimSpace(os.Getenv("SMS_CLOUD_FROM"))
	if from == "" {
		from = "+18787788940"
	}
	statusURL := strings.TrimSpace(os.Getenv("TWILIO_SMS_STATUS_URL"))
	if statusURL == "" {
		statusURL = "https://gafam.cloud/api/voice/twilio-sms-status"
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("SMS_FALLBACK")))
	enabled := sid != "" && tok != "" && mode != "off" && mode != "none" && mode != "false" && mode != "0"
	return smsFallbackConfig{
		Enabled:    enabled,
		From:       from,
		StatusURL:  statusURL,
		AccountSID: sid,
		AuthToken:  tok,
	}
}

// initSmsFallback migrates the columns used by the fallback (idempotent).
func initSmsFallback() {
	migrations := []struct{ table, column, def string }{
		{"gafam_sms", "via", "TEXT DEFAULT ''"},
		{"gafam_sms", "cloud_sid", "TEXT DEFAULT ''"},
		{"gafam_sms", "delivery_status", "TEXT DEFAULT ''"},
		{"gafam_outbox", "route", "TEXT DEFAULT 'auto'"},
	}
	for _, m := range migrations {
		if !columnExists(m.table, m.column) {
			if _, err := db.Exec("ALTER TABLE " + m.table + " ADD COLUMN " + m.column + " " + m.def); err != nil {
				log.Printf("sms fallback: migration %s.%s failed: %v", m.table, m.column, err)
			}
		}
	}
}

var smsDigitsRe = regexp.MustCompile(`[^0-9]`)

var smsEmergencyNumbers = map[string]bool{
	// FR + common short/emergency codes
	"112": true, "911": true, "15": true, "17": true, "18": true,
	"196": true, "191": true, "197": true, "199": true,
	"114": true, "115": true, "116000": true, "116111": true, "116123": true,
	"119": true, "3018": true, "3919": true, "33700": true,
}

// normalizeSMSRecipient converts common formats to E.164 for the cloud sender.
// Accepts +E.164, 00-prefixed, French 0X numbers and US 10/11-digit numbers.
func normalizeSMSRecipient(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	s = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(s)
	switch {
	case strings.HasPrefix(s, "+"):
		d := smsDigitsRe.ReplaceAllString(s[1:], "")
		if len(d) < 8 || len(d) > 15 {
			return "", false
		}
		return "+" + d, true
	case strings.HasPrefix(s, "00"):
		d := smsDigitsRe.ReplaceAllString(s[2:], "")
		if len(d) < 8 || len(d) > 15 {
			return "", false
		}
		return "+" + d, true
	}
	d := smsDigitsRe.ReplaceAllString(s, "")
	if len(d) == 10 && strings.HasPrefix(d, "0") {
		return "+33" + d[1:], true
	}
	if len(d) == 11 && strings.HasPrefix(d, "1") {
		return "+" + d, true
	}
	if len(d) == 10 && !strings.HasPrefix(d, "0") {
		return "+1" + d, true
	}
	return "", false
}

// smsCloudBlocked refuses short codes (OTP/services) and emergency numbers:
// those must always go through the phone SIM, never the cloud fallback.
func smsCloudBlocked(e164 string) bool {
	d := strings.TrimPrefix(e164, "+")
	if len(d) < 9 {
		return true
	}
	return smsEmergencyNumbers[d]
}

func sendTwilioSMS(cfg smsFallbackConfig, to, body string) (string, error) {
	if !cfg.Enabled {
		return "", errors.New("SMS cloud fallback disabled")
	}
	form := url.Values{}
	form.Set("From", cfg.From)
	form.Set("To", to)
	form.Set("Body", body)
	if cfg.StatusURL != "" {
		form.Set("StatusCallback", cfg.StatusURL)
		form.Set("StatusCallbackMethod", "POST")
	}
	endpoint := "https://api.twilio.com/2010-04-01/Accounts/" + cfg.AccountSID + "/Messages.json"
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(cfg.AccountSID, cfg.AuthToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var out struct {
		SID          string `json:"sid"`
		Status       string `json:"status"`
		ErrorCode    *int   `json:"error_code"`
		ErrorMessage string `json:"error_message"`
		Message      string `json:"message"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(out.Message)
		if out.ErrorMessage != "" {
			msg = strings.TrimSpace(out.ErrorMessage)
		}
		return "", fmt.Errorf("twilio HTTP %d: %s", resp.StatusCode, msg)
	}
	if out.SID == "" {
		return "", errors.New("twilio response missing sid")
	}
	return out.SID, nil
}

// smsComposeConfigHandler — session protected: the web composer shows the
// current dispatch state and offers the Auto / SIM / Cloud switch.
func smsComposeConfigHandler(w http.ResponseWriter, r *http.Request) {
	cfg := loadSmsFallbackConfig()
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"apk_online":    apkRelayOnline(),
		"apk_last_seen": apkRelayLastSeenUTC(),
		"cloud_enabled": cfg.Enabled,
		"cloud_from":    cfg.From,
		"default_mode":  "auto",
	})
}

// voiceTwilioSmsStatusHandler — Twilio outbound StatusCallback.
func voiceTwilioSmsStatusHandler(w http.ResponseWriter, r *http.Request) {
	cfg := loadVoiceConfig()
	_ = r.ParseForm()
	if !validateTwilioSignature(cfg.AuthToken, cfg.TwilioSmsStatusURL, r) {
		http.Error(w, "invalid Twilio signature", http.StatusForbidden)
		return
	}
	sid := strings.TrimSpace(r.FormValue("MessageSid"))
	st := strings.ToLower(strings.TrimSpace(r.FormValue("MessageStatus")))
	if sid != "" && st != "" {
		newStatus := "sent"
		if st == "failed" || st == "undelivered" {
			newStatus = "failed"
		}
		if _, err := db.Exec(`UPDATE gafam_sms SET delivery_status=?, status=CASE WHEN ?='failed' THEN 'failed' ELSE 'sent' END WHERE cloud_sid=?`, st, newStatus, sid); err != nil {
			log.Printf("sms fallback: status update failed: %v", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// smsCloudSyncHandler — APK protected: cloud-sent messages and cloud inbound
// replies since `since` (gafam_sms id), encrypted for the paired APK so it can
// mirror them into the native SMS store when the phone wakes up.
func smsCloudSyncHandler(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("since")), 10, 64)
	rows, err := db.Query(`SELECT id, COALESCE(sender,''), COALESCE(body,''), COALESCE(timestamp,0), COALESCE(status,'')
		FROM gafam_sms
		WHERE via='cloud' AND (status='sent' OR status='inbox') AND id > ?
		ORDER BY id ASC LIMIT 200`, since)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	items := []map[string]interface{}{}
	for rows.Next() {
		var id int
		var sender, body, status string
		var ts int64
		if err := rows.Scan(&id, &sender, &body, &ts, &status); err == nil {
			typ := 1 // inbox
			if status == "sent" {
				typ = 2 // sent
			}
			items = append(items, map[string]interface{}{
				"id":        id,
				"address":   sender,
				"body":      body,
				"timestamp": ts,
				"type":      typ,
			})
		}
	}
	jsonData, err := json.Marshal(items)
	if err != nil {
		http.Error(w, "Failed to marshal JSON", http.StatusInternalServerError)
		return
	}
	key := deriveKey(string(jwtSecret))
	enc, iv, err := encryptAESGCM(key, jsonData)
	if err != nil {
		http.Error(w, "Encryption failed", http.StatusInternalServerError)
		return
	}
	sendJSON(w, http.StatusOK, EncryptedPayload{EncryptedData: enc, IV: iv})
}

// --- Dispatcher: queued auto/sim rows left behind when the phone goes offline ---

var smsFallbackFailures = struct {
	sync.Mutex
	at map[int64]time.Time
}{at: map[int64]time.Time{}}

func smsFallbackInCooldown(key int64) bool {
	smsFallbackFailures.Lock()
	defer smsFallbackFailures.Unlock()
	last := smsFallbackFailures.at[key]
	return !last.IsZero() && time.Since(last) < 5*time.Minute
}

func smsFallbackMarkFailure(key int64) {
	smsFallbackFailures.Lock()
	smsFallbackFailures.at[key] = time.Now()
	smsFallbackFailures.Unlock()
}

func startSmsFallbackDispatcher() {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			dispatchPendingOutbox()
		}
	}()
}

func dispatchPendingOutbox() {
	cfg := loadSmsFallbackConfig()
	if !cfg.Enabled {
		return
	}
	if apkRelayOnline() {
		return
	}
	rows, err := db.Query(`SELECT id, COALESCE(recipient,''), COALESCE(body,''), COALESCE(sms_id,0)
		FROM gafam_outbox
		WHERE COALESCE(route,'auto') <> 'sim'
		  AND COALESCE(CAST(strftime('%s', created_at) AS INTEGER), 0) <= CAST(strftime('%s','now') AS INTEGER) - 5
		ORDER BY id ASC LIMIT 20`)
	if err != nil {
		log.Printf("sms fallback: outbox query failed: %v", err)
		return
	}
	type pendingRow struct {
		id, smsID       int64
		recipient, body string
	}
	var pending []pendingRow
	for rows.Next() {
		var p pendingRow
		if err := rows.Scan(&p.id, &p.recipient, &p.body, &p.smsID); err == nil {
			pending = append(pending, p)
		}
	}
	rows.Close()
	for _, p := range pending {
		to, ok := normalizeSMSRecipient(p.recipient)
		if !ok || smsCloudBlocked(to) {
			continue
		}
		cooldownKey := p.smsID
		if cooldownKey == 0 {
			cooldownKey = -p.id
		}
		if smsFallbackInCooldown(cooldownKey) {
			continue
		}
		// Claim the row atomically (same eager-delete pattern as the APK).
		res, err := db.Exec(`DELETE FROM gafam_outbox WHERE id = ?`, p.id)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n != 1 {
			continue
		}
		sid, err := sendTwilioSMS(cfg, to, p.body)
		if err != nil {
			log.Printf("sms fallback: twilio send to %s failed: %v (requeued for APK)", to, err)
			smsFallbackMarkFailure(cooldownKey)
			_, _ = db.Exec(`INSERT INTO gafam_outbox (recipient, body, sms_id, route) VALUES (?, ?, ?, 'auto')`, p.recipient, p.body, p.smsID)
			continue
		}
		if p.smsID > 0 {
			_, _ = db.Exec(`UPDATE gafam_sms SET status='sent', via='cloud', cloud_sid=?, delivery_status='queued' WHERE id=?`, sid, p.smsID)
		} else {
			_, _ = db.Exec(`UPDATE gafam_sms SET status='sent', via='cloud', cloud_sid=?, delivery_status='queued'
				WHERE id = (SELECT id FROM gafam_sms WHERE sender=? AND body=? AND status='outbound' ORDER BY id DESC LIMIT 1)`, sid, p.recipient, p.body)
		}
		log.Printf("sms fallback: sent via Twilio to %s (sid %s)", to, sid)
	}
}
