package main

import "testing"

func TestNormalizeSMSRecipient(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"+33628782725", "+33628782725", true},
		{"06 28 78 27 25", "+33628782725", true},
		{"0628782725", "+33628782725", true},
		{"0033628782725", "+33628782725", true},
		{"+1 (412) 939-1569", "+14129391569", true},
		{"4129391569", "+14129391569", true},
		{"1 412 939 1569", "+14129391569", true},
		{"38601", "", false},
		{"123", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := normalizeSMSRecipient(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("normalizeSMSRecipient(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestSMSCloudBlocked(t *testing.T) {
	if smsCloudBlocked("+33628782725") {
		t.Fatal("normal FR mobile should be allowed")
	}
	if smsCloudBlocked("+14129391569") {
		t.Fatal("normal US number should be allowed")
	}
	for _, short := range []string{"+112", "+1911", "+38601", "+33700", "+119"} {
		if !smsCloudBlocked(short) {
			t.Errorf("short/emergency %q should be blocked for cloud SMS", short)
		}
	}
}

func TestSMSFallbackConfigDefaults(t *testing.T) {
	t.Setenv("TWILIO_ACCOUNT_SID", "ACtest")
	t.Setenv("TWILIO_AUTH_TOKEN", "tok")
	t.Setenv("SMS_CLOUD_FROM", "")
	t.Setenv("TWILIO_SMS_STATUS_URL", "")
	t.Setenv("SMS_FALLBACK", "")
	cfg := loadSmsFallbackConfig()
	if !cfg.Enabled {
		t.Fatal("fallback should be enabled when Twilio creds are set")
	}
	if cfg.From != "+18787788940" {
		t.Fatalf("default From = %q", cfg.From)
	}
	if cfg.StatusURL != "https://gafam.cloud/api/voice/twilio-sms-status" {
		t.Fatalf("default StatusURL = %q", cfg.StatusURL)
	}
	t.Setenv("SMS_FALLBACK", "off")
	if loadSmsFallbackConfig().Enabled {
		t.Fatal("SMS_FALLBACK=off should disable the fallback")
	}
}
