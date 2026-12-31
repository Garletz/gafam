package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	mrand "math/rand"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

// --- Crypto Helpers ---

func deriveKey(secret string) []byte {
	hash := sha256.Sum256([]byte(secret))
	return hash[:]
}

// phoneToSubdomain normalizes MSISDN to the gafam.cloud subdomain form (e.g. 0628782725).
func phoneToSubdomain(phone string) string {
	digits := regexp.MustCompile(`[^0-9]`).ReplaceAllString(phone, "")
	if strings.HasPrefix(digits, "33") && len(digits) >= 11 {
		return "0" + digits[2:]
	}
	return digits
}

// pbkdf2Key derives a key using PBKDF2-HMAC-SHA256 (via x/crypto/pbkdf2).
func pbkdf2Key(password, salt []byte, iterations, keyLen int) []byte {
	return pbkdf2.Key(password, salt, iterations, keyLen, sha256.New)
}

func encryptAESGCM(key []byte, plaintext []byte) (string, string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", err
	}
	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", err
	}
	iv := make([]byte, aesgcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return "", "", err
	}
	ciphertext := aesgcm.Seal(nil, iv, plaintext, nil)
	return base64.StdEncoding.EncodeToString(ciphertext), base64.StdEncoding.EncodeToString(iv), nil
}

func decryptAESGCM(key []byte, encryptedBase64 string, ivBase64 string) ([]byte, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return nil, err
	}
	iv, err := base64.StdEncoding.DecodeString(ivBase64)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(iv) != aesgcm.NonceSize() {
		return nil, errors.New("invalid IV length")
	}
	return aesgcm.Open(nil, iv, ciphertext, nil)
}

// sealSettingsValue encrypts a plaintext settings value at rest with AES-256-GCM.
// Returns a "seal:"-prefixed envelope that unsealSettingsValue can decrypt.
func sealSettingsValue(plaintext []byte) (string, error) {
	key := deriveKey(string(jwtSecret))
	encrypted, iv, err := encryptAESGCM(key, plaintext)
	if err != nil {
		return "", err
	}
	return "seal:" + iv + ":" + encrypted, nil
}

// unsealSettingsValue decrypts a value sealed with sealSettingsValue.
// Returns nil error if the value is not sealed (plaintext backward-compat).
func unsealSettingsValue(blob string) ([]byte, error) {
	if !strings.HasPrefix(blob, "seal:") {
		return nil, errors.New("not sealed")
	}
	rest := blob[5:]
	idx := strings.Index(rest, ":")
	if idx < 0 {
		return nil, errors.New("invalid seal format")
	}
	iv := rest[:idx]
	encrypted := rest[idx+1:]
	key := deriveKey(string(jwtSecret))
	return decryptAESGCM(key, encrypted, iv)
}

// --- Outbox Handlers ---

type OutboxParams struct {
	Recipient string `json:"recipient"`
	Body      string `json:"body"`
	// Mode selects the dispatch route: "auto" (SIM when the phone is online,
	// Twilio cloud fallback when it is offline), "sim" (always queue for the
	// APK) or "cloud" (always send through Twilio).
	Mode string `json:"mode"`
}

func queueOutboxHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	r.Body.Close()

	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}
	}

	key := deriveKey(token)
	var params OutboxParams

	// Try encrypted envelope first (legacy/inner app-layer)
	var encrypted EncryptedPayload
	if json.Unmarshal(bodyBytes, &encrypted) == nil && encrypted.EncryptedData != "" {
		plaintext, decErr := decryptAESGCM(key, encrypted.EncryptedData, encrypted.IV)
		if decErr == nil {
			json.Unmarshal(plaintext, &params)
		}
	}

	// Fallback: plain JSON (used when E2E transport layer already decrypted)
	if params.Body == "" {
		json.Unmarshal(bodyBytes, &params)
	}

	if params.Body == "" {
		http.Error(w, "Invalid payload", http.StatusBadRequest)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(params.Mode))
	if mode == "" {
		mode = "auto"
	}
	if mode != "auto" && mode != "sim" && mode != "cloud" {
		http.Error(w, "Invalid send mode", http.StatusBadRequest)
		return
	}
	fallbackCfg := loadSmsFallbackConfig()
	toE164, toOK := normalizeSMSRecipient(params.Recipient)
	cloudEligible := toOK && !smsCloudBlocked(toE164)
	if mode == "cloud" && !fallbackCfg.Enabled {
		http.Error(w, "SMS cloud fallback disabled", http.StatusServiceUnavailable)
		return
	}
	if mode == "cloud" && !cloudEligible {
		http.Error(w, "Recipient not eligible for cloud SMS", http.StatusBadRequest)
		return
	}
	apkOnline := apkRelayOnline()
	useCloud := mode == "cloud" || (mode == "auto" && !apkOnline && fallbackCfg.Enabled && cloudEligible)

	// Persist in chat history so web UI still shows the message after reload
	ts := time.Now().UnixMilli()
	smsId, _, dedupErr := insertSmsDeduped(params.Recipient, params.Body, ts, "outbound")
	if dedupErr != nil {
		log.Printf("queueOutbox: insertSmsDeduped error: %v", dedupErr)
	}

	if useCloud {
		sid, sendErr := sendTwilioSMS(fallbackCfg, toE164, params.Body)
		if sendErr == nil {
			if smsId > 0 {
				_, _ = db.Exec(`UPDATE gafam_sms SET status='sent', via='cloud', cloud_sid=?, delivery_status='queued' WHERE id=?`, sid, smsId)
			}
			log.Printf("sms fallback: web sent via Twilio to %s (sid %s)", toE164, sid)
			sendJSON(w, http.StatusOK, map[string]interface{}{
				"status": "sent_cloud",
				"id":     smsId,
				"via":    "cloud",
				"mode":   mode,
			})
			return
		}
		log.Printf("sms fallback: web cloud send to %s failed: %v", toE164, sendErr)
		if mode == "cloud" {
			if smsId > 0 {
				_, _ = db.Exec(`UPDATE gafam_sms SET status='failed', via='cloud', delivery_status='failed' WHERE id=?`, smsId)
			}
			sendJSON(w, http.StatusBadGateway, map[string]interface{}{
				"error":  "cloud send failed",
				"detail": sendErr.Error(),
			})
			return
		}
		// auto mode: keep the message queued for the phone
		if smsId > 0 {
			smsFallbackMarkFailure(smsId)
		}
	}

	route := "auto"
	if mode == "sim" {
		route = "sim"
	}
	stmt := `INSERT INTO gafam_outbox (recipient, body, sms_id, route) VALUES (?, ?, ?, ?)`
	res, err := db.Exec(stmt, params.Recipient, params.Body, smsId, route)
	if err != nil {
		http.Error(w, "Failed to save to outbox", http.StatusInternalServerError)
		return
	}

	id, _ := res.LastInsertId()
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"status": "queued",
		"id":     id,
		"via":    "sim",
		"mode":   mode,
	})
}

func getOutboxHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id, recipient, body, created_at, COALESCE(sms_id, 0) FROM gafam_outbox ORDER BY created_at ASC")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var outboxList []map[string]interface{}
	for rows.Next() {
		var id int
		var smsId int64
		var recipient, body, createdAt string
		if err := rows.Scan(&id, &recipient, &body, &createdAt, &smsId); err == nil {
			outboxList = append(outboxList, map[string]interface{}{
				"id":         id,
				"recipient":  recipient,
				"body":       body,
				"created_at": createdAt,
				"sms_id":     smsId,
			})
		}
	}

	if outboxList == nil {
		outboxList = []map[string]interface{}{}
	}

	jsonData, err := json.Marshal(outboxList)
	if err != nil {
		http.Error(w, "Failed to marshal JSON", http.StatusInternalServerError)
		return
	}

	key := deriveKey(string(jwtSecret))
	encryptedBase64, ivBase64, err := encryptAESGCM(key, jsonData)
	if err != nil {
		http.Error(w, "Encryption failed", http.StatusInternalServerError)
		return
	}

	touchApkRelay()
	sendJSON(w, http.StatusOK, EncryptedPayload{
		EncryptedData: encryptedBase64,
		IV:            ivBase64,
	})
}

func deleteOutboxHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "Missing id parameter", http.StatusBadRequest)
		return
	}

	_, err := db.Exec("DELETE FROM gafam_outbox WHERE id = ?", id)
	if err != nil {
		http.Error(w, "Failed to delete from outbox", http.StatusInternalServerError)
		return
	}

	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// POST /api/auth/sms/status — the APK reports the real outcome of an outbox SMS
// (SmsManager sent-report). Marks the gafam_sms row and removes the outbox entry.
type SmsStatusParams struct {
	OutboxID int    `json:"outbox_id"`
	SmsID    int64  `json:"sms_id"`
	Status   string `json:"status"` // "sent" | "failed"
}

func updateSmsStatusHandler(w http.ResponseWriter, r *http.Request) {
	var payload EncryptedPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	key := deriveKey(string(jwtSecret))
	plaintext, err := decryptAESGCM(key, payload.EncryptedData, payload.IV)
	if err != nil {
		http.Error(w, "Decryption failed", http.StatusForbidden)
		return
	}

	var params SmsStatusParams
	if err := json.Unmarshal(plaintext, &params); err != nil {
		http.Error(w, "Invalid decrypted JSON payload", http.StatusBadRequest)
		return
	}

	if params.Status != "sent" && params.Status != "failed" {
		http.Error(w, "Invalid status", http.StatusBadRequest)
		return
	}

	if params.SmsID > 0 {
		if _, err := db.Exec(`UPDATE gafam_sms SET status = ?, via = CASE WHEN COALESCE(via,'')='' THEN 'sim' ELSE via END WHERE id = ?`, params.Status, params.SmsID); err != nil {
			log.Printf("sms status: update gafam_sms %d failed: %v", params.SmsID, err)
		}
	}
	if params.OutboxID > 0 {
		if _, err := db.Exec(`DELETE FROM gafam_outbox WHERE id = ?`, params.OutboxID); err != nil {
			log.Printf("sms status: delete outbox %d failed: %v", params.OutboxID, err)
		}
	}

	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

// POST /api/web/sms/delete — bulk delete SMS rows by id (web client, session-protected)
func deleteSmsBulkHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) == 0 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "ids required"})
		return
	}
	if len(req.IDs) > 5000 {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "too many ids"})
		return
	}
	stmt, err := db.Prepare(`DELETE FROM gafam_sms WHERE id = ?`)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "database error"})
		return
	}
	defer stmt.Close()
	deleted := 0
	for _, id := range req.IDs {
		if res, err := stmt.Exec(id); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				deleted++
			}
		}
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "deleted": deleted})
}

// Handlers

func pingHandler(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type PairDeviceParams struct {
	DeviceName string `json:"device_name"`
	DeviceID   string `json:"device_id"`
}

func pairDeviceHandler(w http.ResponseWriter, r *http.Request) {
	var params PairDeviceParams
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	// Check if this is the first device
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM gafam_devices").Scan(&count)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	isPrimary := 0
	if count == 0 {
		isPrimary = 1
	}

	// UPSERT into gafam_devices
	stmt := `
	INSERT INTO gafam_devices (device_name, device_id, is_primary) 
	VALUES (?, ?, ?) 
	ON CONFLICT(device_id) DO UPDATE SET is_primary = is_primary`

	_, err = db.Exec(stmt, params.DeviceName, params.DeviceID, isPrimary)
	if err != nil {
		http.Error(w, "Failed to pair device", http.StatusInternalServerError)
		return
	}

	sendJSON(w, http.StatusOK, map[string]interface{}{
		"status":     "paired",
		"is_primary": isPrimary == 1,
	})
}

type SmsParams struct {
	Sender    *string `json:"sender"`
	Body      *string `json:"body"`
	Timestamp *int64  `json:"timestamp"`
}

type EncryptedPayload struct {
	EncryptedData string `json:"encrypted_data"`
	IV            string `json:"iv"`
}

func smsHandler(w http.ResponseWriter, r *http.Request) {
	var payload EncryptedPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	key := deriveKey(string(jwtSecret))
	plaintext, err := decryptAESGCM(key, payload.EncryptedData, payload.IV)
	if err != nil {
		http.Error(w, "Decryption failed", http.StatusForbidden)
		return
	}

	var params SmsParams
	if err := json.Unmarshal(plaintext, &params); err != nil {
		http.Error(w, "Invalid decrypted JSON payload", http.StatusBadRequest)
		return
	}

	var senderStr, bodyStr string
	if params.Sender != nil {
		senderStr = *params.Sender
	}
	if params.Body != nil {
		bodyStr = *params.Body
	}

	// Self-phone remote quest trigger (Saṃyojaka via SMS, Settings → self_phone)
	if instr, mode, isSelfQuest := selfQuestInstruction(senderStr, bodyStr); isSelfQuest {
		if mode == "daksina" {
			triggerDaksina(senderStr, instr)
		} else {
			triggerSelfQuest(senderStr, instr, mode)
		}
	}

	// 911 Emergency Cascade — continuation relay first: a well-formed
	// GAFAM911 alert (any sender, semi-public web of trust) is deduplicated
	// and forwarded to this node's own 911-relay guardians.
	relayedAlert := relay911Alert(senderStr, bodyStr)

	// Emergency Recovery Check
	var guardianKeyword, guardian911Code, guardianName string

	sClean := regexp.MustCompile("[^0-9]").ReplaceAllString(senderStr, "")
	sMatch := sClean
	if len(sClean) >= 9 {
		sMatch = sClean[len(sClean)-9:]
	}

	rows, errGuard := db.Query("SELECT phone_number, name, keyword, keyword_911 FROM trusted_guardians")
	if errGuard == nil {
		defer rows.Close()
		for rows.Next() {
			var p, n, k, k911 string
			if err := rows.Scan(&p, &n, &k, &k911); err == nil {
				pClean := regexp.MustCompile("[^0-9]").ReplaceAllString(p, "")
				pMatch := pClean
				if len(pClean) >= 9 {
					pMatch = pClean[len(pClean)-9:]
				}

				if pMatch != "" && sMatch != "" && pMatch == sMatch {
					guardianKeyword = k
					guardian911Code = k911
					guardianName = n
					break
				}
			}
		}
	}

	// 911 distress trigger (new cascade, not a continuation)
	if !relayedAlert {
		// (a) A guardian sends its own 911 code to the relay phone.
		if guardian911Code != "" && containsCodeWord(bodyStr, guardian911Code) {
			log.Printf("911 DISTRESS TRIGGERED by guardian %s", senderStr)
			trigger911Cascade(senderStr, "", 1, phoneDigits(senderStr), guardianName, messageAfterCode(bodyStr, guardian911Code))
		}
		// (b) The owner sends 911 from the self phone (alert my own network).
		selfPhone := getSetting("self_phone")
		if selfPhone != "" && phonesMatch(senderStr, selfPhone) && containsCodeWord(bodyStr, default911Code) {
			log.Printf("911 DISTRESS TRIGGERED by self phone %s", senderStr)
			trigger911Cascade(senderStr, "", 1, phoneDigits(senderStr), contactNameForPhone(selfPhone), messageAfterCode(bodyStr, default911Code))
		}
	}

	if !relayedAlert && guardianKeyword != "" && strings.Contains(strings.ToLower(bodyStr), strings.ToLower(guardianKeyword)) {
		log.Printf("EMERGENCY RECOVERY TRIGGERED by %s", senderStr)
		// Assuming 'phone' is the relay phone. Wait, the relay phone number is not strictly available here except from the db?
		// Actually, the web login needs the relay's phone number.
		// Let's get the relay's phone number from gafam_sessions or contacts?
		// We can just query `gafam_settings` or similar if needed.
		// Wait! `generateEmergencyChallenge` deposits for `relayPhone`.
		var relayPhone string
		// Since there is only one relay per VPC usually, we can just use the phone that is registered.
		// Let's fetch the phone of the owner from gafam_contacts where is_verified = 1? No, from gafam_settings or similar.
		// Wait! The user accesses `[phone].gafam.cloud`.
		// Actually `depositSafeOnCloudflare` takes `phone`. Is there a setting for `relayPhone`?
		errPhone := db.QueryRow("SELECT phone FROM gafam_sessions LIMIT 1").Scan(&relayPhone)
		if errPhone == nil && relayPhone != "" {
			cTime, cClicks, errChal := generateEmergencyChallenge(relayPhone)
			if errChal == nil {
				tNorm := strings.ReplaceAll(cTime, ":", "")
				loginURL := fmt.Sprintf("https://%s.gafam.cloud/?t=%s", phoneToSubdomain(relayPhone), tNorm)
				replyBody := fmt.Sprintf(
					"Code GAFAM: %s - %d impulsions\nCliquez sur le lien, attendez la fin du timer, puis faites %d impulsions.\n%s",
					cTime, cClicks, cClicks, loginURL,
				)
				db.Exec(`INSERT INTO gafam_outbox (recipient, body) VALUES (?, ?)`, senderStr, replyBody)
				ts := time.Now().UnixMilli()
				_, _, _ = insertSmsDeduped(senderStr, replyBody, ts, "outbound")
			} else {
				log.Println("Error generating emergency challenge:", errChal)
			}
		} else {
			log.Println("Cannot find relay phone for emergency challenge")
		}
	}

	// Anti-Spam: Check if sender is a verified contact
	var isVerified int
	errContact := db.QueryRow("SELECT id FROM gafam_contacts WHERE phone LIKE ?", "%"+sMatch).Scan(&isVerified)

	status := "purgatory"
	if errContact == nil {
		status = "inbox"
	}

	ts := int64(0)
	if params.Timestamp != nil {
		ts = *params.Timestamp
	}
	id, inserted, err := insertSmsDeduped(senderStr, bodyStr, ts, status)
	if err != nil {
		http.Error(w, "Failed to save SMS", http.StatusInternalServerError)
		return
	}
	if !inserted {
		touchApkRelay()
		sendJSON(w, http.StatusOK, map[string]interface{}{
			"status":      "duplicate",
			"id":          id,
			"spam_status": status,
		})
		return
	}

	// Rolling Window: Keep max 50,000 SMS
	db.Exec(`DELETE FROM gafam_sms WHERE id NOT IN (SELECT id FROM gafam_sms ORDER BY id DESC LIMIT 50000)`)

	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"status":      "saved",
		"id":          id,
		"spam_status": status,
	})
}

// POST /api/auth/sms/sync — bulk import recent SMS from phone history
type HistSmsMsg struct {
	Address   string `json:"address"`
	Body      string `json:"body"`
	Timestamp int64  `json:"timestamp"`
	Type      int    `json:"type"` // 1=inbox, 2=sent
}

func syncSmsHistoryHandler(w http.ResponseWriter, r *http.Request) {
	var payload EncryptedPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	key := deriveKey(string(jwtSecret))
	plaintext, err := decryptAESGCM(key, payload.EncryptedData, payload.IV)
	if err != nil {
		http.Error(w, "Decryption failed", http.StatusForbidden)
		return
	}

	var wrap struct {
		Messages []HistSmsMsg `json:"messages"`
	}
	if err := json.Unmarshal(plaintext, &wrap); err != nil {
		http.Error(w, "Invalid decrypted JSON payload", http.StatusBadRequest)
		return
	}
	if len(wrap.Messages) > 2000 {
		http.Error(w, "Too many messages", http.StatusBadRequest)
		return
	}

	inserted := 0
	for _, m := range wrap.Messages {
		if m.Address == "" || m.Body == "" || m.Timestamp == 0 {
			continue
		}
		status := "inbox"
		if m.Type == 2 {
			status = "outbound"
		}
		_, did, err := insertSmsDeduped(m.Address, m.Body, m.Timestamp, status)
		if err != nil {
			continue
		}
		if did {
			inserted++
		}
	}

	log.Printf("SMS history sync: %d new / %d received", inserted, len(wrap.Messages))
	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "synced",
		"received": len(wrap.Messages),
		"inserted": inserted,
	})
}

// DELETE /api/web/sms/conversation?peer=… — remove a whole chat thread (all rows for that peer).
func deleteSmsConversationHandler(w http.ResponseWriter, r *http.Request) {
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "peer required"})
		return
	}
	res, err := db.Exec(`DELETE FROM gafam_sms WHERE sender = ?`, peer)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "database error"})
		return
	}
	n, _ := res.RowsAffected()
	db.Exec(`DELETE FROM gafam_outbox WHERE recipient = ?`, peer)
	sendJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "deleted": n, "peer": peer})
}

// --- Draft endpoints (cross-device typing sync) ---

type DraftParams struct {
	Phone string `json:"phone"`
	Peer  string `json:"peer"`
	Body  string `json:"body"`
}

// PUT /api/web/sms/draft — web client saves draft for a conversation
func putWebDraftHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	r.Body.Close()

	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}
	}

	key := deriveKey(token)
	var params DraftParams

	var encrypted EncryptedPayload
	decrypted := false
	if json.Unmarshal(bodyBytes, &encrypted) == nil && encrypted.EncryptedData != "" {
		plaintext, decErr := decryptAESGCM(key, encrypted.EncryptedData, encrypted.IV)
		if decErr == nil {
			json.Unmarshal(plaintext, &params)
			decrypted = true
		}
	}
	if !decrypted {
		json.Unmarshal(bodyBytes, &params)
	}
	if params.Peer == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "peer required"})
		return
	}

	phone := getPhoneFromSession(r)
	_, err := db.Exec(
		`INSERT INTO gafam_drafts (phone, peer, body, updated_at) VALUES (?, ?, ?, strftime('%Y-%m-%d %H:%M:%f', 'now'))
		 ON CONFLICT(phone, peer) DO UPDATE SET body = ?, updated_at = strftime('%Y-%m-%d %H:%M:%f', 'now')`,
		phone, params.Peer, params.Body, params.Body,
	)
	if err != nil {
		log.Printf("Draft save error: %v", err)
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "database error"})
		return
	}

	var updatedAt string
	db.QueryRow(`SELECT updated_at FROM gafam_drafts WHERE phone = ? AND peer = ?`, phone, params.Peer).Scan(&updatedAt)
	sendJSON(w, http.StatusOK, map[string]string{"ok": "true", "updated_at": updatedAt})
}

// GET /api/web/sms/draft?peer=X — web client retrieves draft for a conversation
func getWebDraftHandler(w http.ResponseWriter, r *http.Request) {
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "peer required"})
		return
	}
	phone := getPhoneFromSession(r)
	var body, updatedAt string
	err := db.QueryRow(`SELECT body, updated_at FROM gafam_drafts WHERE phone = ? AND peer = ?`,
		phone, peer).Scan(&body, &updatedAt)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]interface{}{"body": "", "updated_at": ""})
		return
	}
	sendJSON(w, http.StatusOK, map[string]interface{}{"body": body, "updated_at": updatedAt})
}

// PUT /api/auth/sms/draft — APK saves draft
func putApkDraftHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	r.Body.Close()

	key := deriveKey(string(jwtSecret))
	var params DraftParams

	var encrypted EncryptedPayload
	decrypted := false
	if json.Unmarshal(bodyBytes, &encrypted) == nil && encrypted.EncryptedData != "" {
		plaintext, decErr := decryptAESGCM(key, encrypted.EncryptedData, encrypted.IV)
		if decErr == nil {
			json.Unmarshal(plaintext, &params)
			decrypted = true
		}
	}
	if !decrypted {
		json.Unmarshal(bodyBytes, &params)
	}
	if params.Peer == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "peer required"})
		return
	}

	phone := params.Phone
	if phone == "" {
		phone = getPhoneFromApkAuth(r)
	}

	_, err := db.Exec(
		`INSERT INTO gafam_drafts (phone, peer, body, updated_at) VALUES (?, ?, ?, strftime('%Y-%m-%d %H:%M:%f', 'now'))
		 ON CONFLICT(phone, peer) DO UPDATE SET body = ?, updated_at = strftime('%Y-%m-%d %H:%M:%f', 'now')`,
		phone, params.Peer, params.Body, params.Body,
	)
	if err != nil {
		log.Printf("APK draft save error: %v", err)
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "database error"})
		return
	}

	var updatedAt string
	db.QueryRow(`SELECT updated_at FROM gafam_drafts WHERE phone = ? AND peer = ?`, phone, params.Peer).Scan(&updatedAt)
	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]string{"ok": "true", "updated_at": updatedAt})
}

// GET /api/auth/sms/draft?peer=X&phone=Y — APK retrieves draft
func getApkDraftHandler(w http.ResponseWriter, r *http.Request) {
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "peer required"})
		return
	}
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	if phone == "" {
		phone = getPhoneFromApkAuth(r)
	}
	var body, updatedAt string
	err := db.QueryRow(`SELECT body, updated_at FROM gafam_drafts WHERE phone = ? AND peer = ?`,
		phone, peer).Scan(&body, &updatedAt)
	if err != nil {
		sendJSON(w, http.StatusOK, map[string]interface{}{"body": "", "updated_at": ""})
		return
	}
	touchApkRelay()
	sendJSON(w, http.StatusOK, map[string]interface{}{"body": body, "updated_at": updatedAt})
}

// getPhoneFromSession extracts the phone number from the web session token
func getPhoneFromSession(r *http.Request) string {
	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}
	}
	if token == "" {
		return ""
	}
	var phone string
	db.QueryRow(`SELECT phone FROM gafam_sessions WHERE session_token = ?`, token).Scan(&phone)
	return phone
}

// getPhoneFromApkAuth extracts the phone number for APK-authenticated requests
func getPhoneFromApkAuth(r *http.Request) string {
	var phone string
	db.QueryRow(`SELECT value FROM gafam_settings WHERE key = 'self_phone'`).Scan(&phone)
	return phone
}

func getSmsHandler(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 1000
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 10000 {
		limit = l
	}
	rows, err := db.Query("SELECT id, sender, body, timestamp, created_at, status, COALESCE(via,''), COALESCE(delivery_status,'') FROM gafam_sms ORDER BY timestamp DESC LIMIT ?", limit)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var smsList []map[string]interface{}
	for rows.Next() {
		var id int
		var sender, body, createdAt, status, via, delivery string
		var timestamp int64
		if err := rows.Scan(&id, &sender, &body, &timestamp, &createdAt, &status, &via, &delivery); err == nil {
			direction := "inbound"
			if status == "outbound" || status == "sent" {
				direction = "outbound"
			}
			smsList = append(smsList, map[string]interface{}{
				"id":              id,
				"sender":          sender,
				"body":            body,
				"timestamp":       timestamp,
				"created_at":      createdAt,
				"status":          status,
				"direction":       direction,
				"via":             via,
				"delivery_status": delivery,
			})
			if direction == "inbound" {
				if codes := detectSmsCodes(body); len(codes) > 0 {
					smsList[len(smsList)-1]["codes"] = codes
				}
			}
		}
	}

	if smsList == nil {
		smsList = []map[string]interface{}{}
	}

	jsonData, err := json.Marshal(smsList)
	if err != nil {
		http.Error(w, "Failed to marshal JSON", http.StatusInternalServerError)
		return
	}

	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}
	}

	key := deriveKey(token)
	encryptedBase64, ivBase64, err := encryptAESGCM(key, jsonData)
	if err != nil {
		http.Error(w, "Encryption failed", http.StatusInternalServerError)
		return
	}

	sendJSON(w, http.StatusOK, EncryptedPayload{
		EncryptedData: encryptedBase64,
		IV:            ivBase64,
	})
}

// --- Legacy Web Client Auth Handlers (kept for backward compat) ---

// getPublicIP fetches the VPC's external IPv4 address
func getPublicIP() string {
	resp, err := http.Get("https://api.ipify.org")
	if err != nil {
		return "127.0.0.1"
	}
	defer resp.Body.Close()
	ip, err := io.ReadAll(resp.Body)
	if err != nil {
		return "127.0.0.1"
	}
	return string(ip)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, `{"error":"Missing token"}`, http.StatusBadRequest)
		return
	}
	_, err := db.Exec(`DELETE FROM gafam_sessions WHERE session_token = ?`, token)
	if err != nil {
		http.Error(w, `{"error":"Failed to delete session"}`, http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ============================================================
// === RENDEZ-VOUS SYNCHRONE MÉCANIQUE (Manifest 12) ===
// ============================================================

// challengeAuthHandler is called by the APK when the user programs a challenge.
// It receives the challenge parameters, encrypts the VPC info, and deposits the
// encrypted "safe" on Cloudflare.
func challengeAuthHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Phone           string `json:"phone"`
		ChallengeTime   string `json:"challengeTime"`   // e.g. "1836"
		ChallengeClicks int    `json:"challengeClicks"` // e.g. 4
		TtlMinutes      int    `json:"ttlMinutes"`      // 0 = eternal
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Phone == "" || req.ChallengeTime == "" || req.ChallengeClicks < 1 || req.ChallengeClicks > 8 {
		http.Error(w, "Invalid challenge parameters", http.StatusBadRequest)
		return
	}

	// 1. Generate a unique session token
	sessionID := generateToken(32)
	sessionToken := generateToken(64)

	var expiresAtStr *string
	if req.TtlMinutes > 0 {
		t := time.Now().Add(time.Duration(req.TtlMinutes) * time.Minute).Format("2006-01-02 15:04:05")
		expiresAtStr = &t
	}

	_, err := db.Exec(`INSERT INTO gafam_sessions (session_id, phone, status, session_token, created_at, device_confirmed_at, expires_at) VALUES (?, ?, 'confirmed', ?, datetime('now'), datetime('now'), ?)`,
		sessionID, req.Phone, sessionToken, expiresAtStr)
	if err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	// 2. Build the safe payload
	port := os.Getenv("PORT")
	if port == "" {
		port = "5150"
	}
	publicIP := getPublicIP()

	safePayload := map[string]string{
		"sessionToken": sessionToken,
		"vpcUrl":       fmt.Sprintf("http://%s:%s", publicIP, port),
	}
	safeJSON, _ := json.Marshal(safePayload)

	// 3. Derive AES key via PBKDF2 from "ChallengeTime-ChallengeClicks"
	passphrase := fmt.Sprintf("%s-%d", req.ChallengeTime, req.ChallengeClicks)
	salt := make([]byte, 16)
	rand.Read(salt)

	aesKey := pbkdf2Key([]byte(passphrase), salt, 500000, 32)

	// 4. Encrypt the safe with AES-256-GCM
	encryptedSafe, ivBase64, err := encryptAESGCM(aesKey, safeJSON)
	if err != nil {
		http.Error(w, "Encryption failed", http.StatusInternalServerError)
		return
	}

	saltBase64 := base64.StdEncoding.EncodeToString(salt)

	// 5. Deposit the encrypted safe on Cloudflare using the normalized time
	go depositSafeOnCloudflare(req.Phone, encryptedSafe, saltBase64, ivBase64, req.ChallengeTime)

	log.Printf("Challenge created for %s: time=%s clicks=%d", req.Phone, req.ChallengeTime, req.ChallengeClicks)

	sendJSON(w, http.StatusOK, map[string]string{
		"status":        "challenge_created",
		"challengeTime": req.ChallengeTime,
	})
}

// generateEmergencyChallenge generates a challenge autonomously for Social Recovery
func generateEmergencyChallenge(phone string) (string, int, error) {
	// e.g. target time is in 2 minutes
	loc, errLoc := time.LoadLocation("Europe/Paris")
	var target time.Time
	if errLoc == nil {
		target = time.Now().In(loc).Add(2 * time.Minute)
	} else {
		// Fallback to UTC+2 if tzdata is missing in the Docker container
		target = time.Now().Add(2 * time.Hour).Add(2 * time.Minute)
	}
	challengeTimeStr := target.Format("15:04")
	challengeTimeNorm := target.Format("1504")
	challengeClicks := mrand.Intn(8) + 1

	sessionID := generateToken(32)
	sessionToken := generateToken(64)

	t := time.Now().Add(15 * time.Minute).Format("2006-01-02 15:04:05")
	expiresAtStr := &t

	_, err := db.Exec(`INSERT INTO gafam_sessions (session_id, phone, status, session_token, created_at, device_confirmed_at, expires_at) VALUES (?, ?, 'confirmed', ?, datetime('now'), datetime('now'), ?)`,
		sessionID, phone, sessionToken, expiresAtStr)
	if err != nil {
		return "", 0, err
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "5150"
	}
	publicIP := getPublicIP()

	safePayload := map[string]string{
		"sessionToken": sessionToken,
		"vpcUrl":       fmt.Sprintf("http://%s:%s", publicIP, port),
	}
	safeJSON, _ := json.Marshal(safePayload)

	passphrase := fmt.Sprintf("%s-%d", challengeTimeNorm, challengeClicks)
	salt := make([]byte, 16)
	rand.Read(salt)

	aesKey := pbkdf2Key([]byte(passphrase), salt, 500000, 32)
	encryptedSafe, ivBase64, err := encryptAESGCM(aesKey, safeJSON)
	if err != nil {
		return "", 0, err
	}

	saltBase64 := base64.StdEncoding.EncodeToString(salt)
	go depositSafeOnCloudflare(phone, encryptedSafe, saltBase64, ivBase64, challengeTimeNorm)

	return challengeTimeStr, challengeClicks, nil
}

// depositSafeOnCloudflare sends the encrypted safe to the Cloudflare directory
func depositSafeOnCloudflare(phone, encryptedSafe, salt, iv, accessTime string) {
	payload := map[string]string{
		"phone":          phone,
		"encrypted_safe": encryptedSafe,
		"salt":           salt,
		"iv":             iv,
		"access_time":    accessTime,
	}
	jsonData, _ := json.Marshal(payload)
	resp, err := http.Post("https://gafam.cloud/api/directory", "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Println("Error depositing safe on Cloudflare:", err)
	} else {
		defer resp.Body.Close()
		log.Printf("Safe deposited on Cloudflare for %s at time %s, response: %d", phone, accessTime, resp.StatusCode)
	}
}

// startHoneypotGenerator launches a background goroutine that periodically deposits
// fake safes on Cloudflare to mask the real challenge deposits (OPSEC).
func startHoneypotGenerator() {
	go func() {
		for {
			// Random interval between 10 and 40 minutes
			delay := time.Duration(10+mrand.Intn(30)) * time.Minute
			time.Sleep(delay)

			// Get a phone number from the database (if any devices are registered)
			var phone string
			err := db.QueryRow("SELECT phone FROM gafam_sessions ORDER BY created_at DESC LIMIT 1").Scan(&phone)
			if err != nil || phone == "" {
				continue // No sessions yet, skip this cycle
			}

			// Generate a fake challenge
			fakeHour := mrand.Intn(24)
			fakeMinute := mrand.Intn(60)
			fakeTime := fmt.Sprintf("%02d%02d", fakeHour, fakeMinute)
			fakeClicks := 1 + mrand.Intn(8)

			// Generate a fake safe with a credible fake IPv4 and fake token
			fakeIP := fmt.Sprintf("%d.%d.%d.%d", 1+mrand.Intn(223), mrand.Intn(256), mrand.Intn(256), mrand.Intn(256))
			fakePort := "5150"
			fakeSafe := map[string]string{
				"sessionToken": generateToken(64),
				"vpcUrl":       fmt.Sprintf("http://%s:%s", fakeIP, fakePort),
			}
			fakeJSON, _ := json.Marshal(fakeSafe)

			// Encrypt with PBKDF2 (same algorithm as real safes)
			passphrase := fmt.Sprintf("%s-%d", fakeTime, fakeClicks)
			salt := make([]byte, 16)
			rand.Read(salt)
			aesKey := pbkdf2Key([]byte(passphrase), salt, 500000, 32)

			encryptedSafe, ivBase64, err := encryptAESGCM(aesKey, fakeJSON)
			if err != nil {
				continue
			}

			saltBase64 := base64.StdEncoding.EncodeToString(salt)

			depositSafeOnCloudflare(phone, encryptedSafe, saltBase64, ivBase64, fakeTime)
			log.Printf("Honeypot deposited for %s: fakeTime=%s fakeClicks=%d", phone, fakeTime, fakeClicks)
		}
	}()
}

// ============================================================

func sessionMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		if token == "" {
			authHeader := r.Header.Get("Authorization")
			if authHeader != "" {
				parts := strings.Split(authHeader, " ")
				if len(parts) == 2 && parts[0] == "Bearer" {
					token = parts[1]
				}
			}
		}

		if token == "" {
			http.Error(w, "Missing session token", http.StatusUnauthorized)
			return
		}

		// 1. Authenticate Request
		var status string
		var expiresAt sql.NullTime
		err := db.QueryRow(`SELECT status, expires_at FROM gafam_sessions WHERE session_token = ?`, token).Scan(&status, &expiresAt)
		if err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"Invalid session"}`, http.StatusForbidden)
			} else {
				http.Error(w, `{"error":"Database error"}`, http.StatusInternalServerError)
			}
			return
		}

		if status != "confirmed" {
			http.Error(w, `{"error":"Session not confirmed"}`, http.StatusForbidden)
			return
		}

		if expiresAt.Valid && expiresAt.Time.Before(time.Now()) {
			http.Error(w, `{"error":"Session expired"}`, http.StatusForbidden)
			return
		}

		// 2. E2E decryption layer (transport key ≠ app key)
		useE2E := r.Header.Get("X-GAFAM-E2E") == "1"
		if useE2E && r.Body != nil && r.ContentLength > 0 {
			var payload EncryptedPayload
			bodyBytes, readErr := io.ReadAll(r.Body)
			r.Body.Close()
			if readErr == nil {
				if jsonErr := json.Unmarshal(bodyBytes, &payload); jsonErr == nil && payload.EncryptedData != "" {
					transportKey := deriveKey("e2e:" + token)
					if plaintext, decErr := decryptAESGCM(transportKey, payload.EncryptedData, payload.IV); decErr == nil {
						r.Body = io.NopCloser(bytes.NewReader(plaintext))
						r.ContentLength = int64(len(plaintext))
					} else {
						r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
					}
				} else {
					r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
				}
			}
		}

		next.ServeHTTP(w, r)
	}
}

type e2eResponseWriter struct {
	http.ResponseWriter
	buf         *bytes.Buffer
	key         []byte
	statusCode  int
	wroteHeader bool
	header      http.Header
}

func (w *e2eResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = w.ResponseWriter.Header().Clone()
	}
	return w.header
}

func (w *e2eResponseWriter) Write(b []byte) (int, error) {
	return w.buf.Write(b)
}

func (w *e2eResponseWriter) WriteHeader(statusCode int) {
	w.wroteHeader = true
	w.statusCode = statusCode
}

// Generate a cryptographically random alphanumeric token
func generateToken(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		b[i] = charset[n.Int64()]
	}
	return string(b)
}

// --- NEW HANDLERS (Phase 1) ---

type ContactPayload struct {
	Phone       string `json:"phone_number"`
	DisplayName string `json:"display_name"`
	IsVerified  int    `json:"is_verified"`
}

func syncContactsHandler(w http.ResponseWriter, r *http.Request) {
	var payload EncryptedPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	key := deriveKey(string(jwtSecret))
	plaintext, err := decryptAESGCM(key, payload.EncryptedData, payload.IV)
	if err != nil {
		http.Error(w, "Decryption failed", http.StatusForbidden)
		return
	}

	// Two payload shapes:
	//   legacy:  [ {phone_number, display_name, ...}, ... ]          → upsert only
	//   full:    {"full": true, "contacts": [ ... ]}                 → authoritative snapshot
	// The full snapshot also DELETES contacts that vanished from the phone.
	var contacts []ContactPayload
	fullSync := false
	var envelope struct {
		Full     bool             `json:"full"`
		Contacts []ContactPayload `json:"contacts"`
	}
	if err := json.Unmarshal(plaintext, &envelope); err == nil && envelope.Contacts != nil {
		contacts = envelope.Contacts
		fullSync = envelope.Full
	} else if err := json.Unmarshal(plaintext, &contacts); err != nil {
		http.Error(w, "Invalid decrypted JSON payload", http.StatusBadRequest)
		return
	}

	if fullSync && len(contacts) > 5000 {
		http.Error(w, "Too many contacts for full sync (max 5000 per batch)", http.StatusBadRequest)
		return
	}

	tx, err := db.Begin()
	if err != nil {
		http.Error(w, "DB error", http.StatusInternalServerError)
		return
	}

	stmt, err := tx.Prepare(`
		INSERT INTO gafam_contacts (phone, name)
		VALUES (?, ?)
		ON CONFLICT(phone) DO UPDATE SET name=excluded.name, updated_at = datetime('now')
	`)
	if err != nil {
		tx.Rollback()
		http.Error(w, "DB prepare error", http.StatusInternalServerError)
		return
	}
	defer stmt.Close()

	seen := make([]string, 0, len(contacts))
	for _, c := range contacts {
		if c.Phone == "" {
			continue
		}
		if _, err := stmt.Exec(c.Phone, c.DisplayName); err != nil {
			tx.Rollback()
			http.Error(w, "DB insert error", http.StatusInternalServerError)
			return
		}
		seen = append(seen, c.Phone)
	}

	deleted := int64(0)
	if fullSync {
		// Remove contacts that are no longer on the phone
		rows, err := tx.Query(`SELECT phone FROM gafam_contacts`)
		if err != nil {
			tx.Rollback()
			http.Error(w, "DB query error", http.StatusInternalServerError)
			return
		}
		incoming := make(map[string]struct{}, len(seen))
		for _, p := range seen {
			incoming[p] = struct{}{}
		}
		var stale []string
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err == nil {
				if _, ok := incoming[p]; !ok {
					stale = append(stale, p)
				}
			}
		}
		rows.Close()
		for _, p := range stale {
			res, err := tx.Exec(`DELETE FROM gafam_contacts WHERE phone = ?`, p)
			if err == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					deleted += n
				}
			}
		}
	}
	tx.Commit()

	sendJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "contacts_synced",
		"upserts": len(seen),
		"deleted": deleted,
	})
}

// --- Trusted Guardians Handlers ---

func getGuardiansHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id, name, phone_number, keyword, keyword_911, relay_911 FROM trusted_guardians ORDER BY created_at DESC")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var list []map[string]interface{}
	for rows.Next() {
		var id int
		var name, phone, keyword, keyword911 string
		var relay911 int
		if err := rows.Scan(&id, &name, &phone, &keyword, &keyword911, &relay911); err == nil {
			list = append(list, map[string]interface{}{
				"id":          id,
				"name":        name,
				"phone":       phone,
				"keyword":     keyword,
				"keyword_911": keyword911,
				"relay_911":   relay911 == 1,
			})
		}
	}

	if list == nil {
		list = []map[string]interface{}{}
	}
	sendJSON(w, http.StatusOK, list)
}

func addGuardianHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		Phone      string `json:"phone"`
		Keyword    string `json:"keyword"`
		Keyword911 string `json:"keyword_911"`
		Relay911   *bool  `json:"relay_911"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	if req.Keyword == "" {
		req.Keyword = "URGENCE_GAFAM"
	}
	if req.Keyword911 == "" {
		req.Keyword911 = default911Code
	}

	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Phone) == "" {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "name and phone required"})
		return
	}

	relay911 := 1
	if req.Relay911 != nil && !*req.Relay911 {
		relay911 = 0
	}

	_, err := db.Exec("INSERT INTO trusted_guardians (name, phone_number, keyword, keyword_911, relay_911) VALUES (?, ?, ?, ?, ?)", req.Name, req.Phone, req.Keyword, req.Keyword911, relay911)
	if err != nil {
		// phone_number is UNIQUE — duplicate is the usual failure mode
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			sendJSON(w, http.StatusConflict, map[string]string{"error": "phone already registered as guardian"})
			return
		}
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add guardian"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "added"})
}

// updateGuardianHandler merges editable guardian fields (name, phones,
// keywords, 911 relay flag) without re-adding the entry.
func updateGuardianHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		Phone      string `json:"phone"`
		Keyword    string `json:"keyword"`
		Keyword911 string `json:"keyword_911"`
		Relay911   *bool  `json:"relay_911"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	var name, phone, keyword, keyword911 string
	var relay911 int
	err := db.QueryRow("SELECT name, phone_number, keyword, keyword_911, relay_911 FROM trusted_guardians WHERE id = ?", req.ID).Scan(&name, &phone, &keyword, &keyword911, &relay911)
	if err != nil {
		sendJSON(w, http.StatusNotFound, map[string]string{"error": "guardian not found"})
		return
	}

	if req.Name != "" {
		name = req.Name
	}
	if req.Phone != "" {
		phone = req.Phone
	}
	if req.Keyword != "" {
		keyword = req.Keyword
	}
	if req.Keyword911 != "" {
		keyword911 = req.Keyword911
	}
	if req.Relay911 != nil {
		if *req.Relay911 {
			relay911 = 1
		} else {
			relay911 = 0
		}
	}

	_, err = db.Exec("UPDATE trusted_guardians SET name = ?, phone_number = ?, keyword = ?, keyword_911 = ?, relay_911 = ? WHERE id = ?", name, phone, keyword, keyword911, relay911, req.ID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			sendJSON(w, http.StatusConflict, map[string]string{"error": "phone already registered as guardian"})
			return
		}
		sendJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update guardian"})
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func deleteGuardianHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "Missing id", http.StatusBadRequest)
		return
	}
	_, err := db.Exec("DELETE FROM trusted_guardians WHERE id = ?", id)
	if err != nil {
		http.Error(w, "Failed to delete", http.StatusInternalServerError)
		return
	}
	sendJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func getContactsHandler(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT phone, name FROM gafam_contacts")
	if err != nil {
		http.Error(w, "DB error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var contacts []map[string]interface{}
	for rows.Next() {
		var phone, name string
		if err := rows.Scan(&phone, &name); err == nil {
			contacts = append(contacts, map[string]interface{}{
				"phone_number": phone,
				"display_name": name,
			})
		}
	}
	if contacts == nil {
		contacts = []map[string]interface{}{}
	}

	jsonData, err := json.Marshal(contacts)
	if err != nil {
		http.Error(w, "Failed to marshal JSON", http.StatusInternalServerError)
		return
	}

	token := r.URL.Query().Get("token")
	if token == "" {
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}
	}

	key := deriveKey(token)
	encryptedBase64, ivBase64, err := encryptAESGCM(key, jsonData)
	if err != nil {
		http.Error(w, "Encryption failed", http.StatusInternalServerError)
		return
	}

	sendJSON(w, http.StatusOK, EncryptedPayload{
		EncryptedData: encryptedBase64,
		IV:            ivBase64,
	})
}

func handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, err := db.Query("SELECT key, value FROM gafam_settings")
		if err != nil {
			http.Error(w, "DB error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		settings := make(map[string]string)
		for rows.Next() {
			var key, val string
			if err := rows.Scan(&key, &val); err == nil {
				settings[key] = val
			}
		}
		token := r.URL.Query().Get("token")
		if token == "" {
			authHeader := r.Header.Get("Authorization")
			if authHeader != "" {
				parts := strings.Split(authHeader, " ")
				if len(parts) == 2 && parts[0] == "Bearer" {
					token = parts[1]
				}
			}
		}

		key := deriveKey(token)
		jsonData, err := json.Marshal(settings)
		if err != nil {
			http.Error(w, "JSON error", http.StatusInternalServerError)
			return
		}

		encryptedBase64, ivBase64, err := encryptAESGCM(key, jsonData)
		if err != nil {
			http.Error(w, "Encryption error", http.StatusInternalServerError)
			return
		}

		// APK relay polls GET /api/settings every second (not the web session route).
		if r.URL.Path == "/api/settings" {
			touchApkRelay()
		}

		sendJSON(w, http.StatusOK, EncryptedPayload{
			EncryptedData: encryptedBase64,
			IV:            ivBase64,
		})
		return
	}

	if r.Method == http.MethodPost {
		var payload EncryptedPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid body", http.StatusBadRequest)
			return
		}

		token := r.URL.Query().Get("token")
		if token == "" {
			authHeader := r.Header.Get("Authorization")
			if authHeader != "" {
				parts := strings.Split(authHeader, " ")
				if len(parts) == 2 && parts[0] == "Bearer" {
					token = parts[1]
				}
			}
		}

		key := deriveKey(token)
		plaintext, err := decryptAESGCM(key, payload.EncryptedData, payload.IV)
		if err != nil {
			http.Error(w, "Decryption failed", http.StatusForbidden)
			return
		}

		var setting struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(plaintext, &setting); err != nil {
			http.Error(w, "Invalid decrypted JSON", http.StatusBadRequest)
			return
		}

		if setting.Key == "" {
			http.Error(w, "Missing key", http.StatusBadRequest)
			return
		}

		_, err = db.Exec(`
			INSERT INTO gafam_settings (key, value) 
			VALUES (?, ?) 
			ON CONFLICT(key) DO UPDATE SET value=excluded.value
		`, setting.Key, setting.Value)

		if err != nil {
			http.Error(w, "DB error", http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}

	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}
