package db

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
)

func TestStoreSecretEncryptionAtRestAndLegacyPlaintext(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	// Seed a legacy plaintext row before enabling secret key
	if err := store.SetSetting("github_token", "ghp_legacy_plaintext"); err != nil {
		t.Fatalf("set legacy github_token: %v", err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	store.SetSecretKey(key)

	// Legacy plaintext must still be readable seamlessly
	gotLegacy, err := store.GetSetting("github_token")
	if err != nil || gotLegacy != "ghp_legacy_plaintext" {
		t.Fatalf("expected legacy plaintext token, got %q err=%v", gotLegacy, err)
	}

	// New writes to jwt_secret and github_token must be stored encrypted in SQLite
	if err := store.SetSetting("jwt_secret", "super-secret-jwt"); err != nil {
		t.Fatalf("set jwt_secret: %v", err)
	}
	if err := store.SetSetting("github_token", "ghp_new_secret"); err != nil {
		t.Fatalf("set github_token: %v", err)
	}
	var rawJWT, rawGH string
	if err := store.db.QueryRow(`SELECT value FROM settings WHERE key = 'jwt_secret'`).Scan(&rawJWT); err != nil {
		t.Fatalf("scan raw jwt_secret: %v", err)
	}
	if err := store.db.QueryRow(`SELECT value FROM settings WHERE key = 'github_token'`).Scan(&rawGH); err != nil {
		t.Fatalf("scan raw github_token: %v", err)
	}
	if !strings.HasPrefix(rawJWT, "enc:v1:") || !strings.HasPrefix(rawGH, "enc:v1:") {
		t.Fatalf("expected enc:v1: ciphertext in SQLite, got jwt=%q gh=%q", rawJWT, rawGH)
	}
	if got, _ := store.GetSetting("jwt_secret"); got != "super-secret-jwt" {
		t.Fatalf("decrypted jwt_secret mismatch: %q", got)
	}
	st, err := store.GetSystemSettings()
	if err != nil || st.GitHubToken != "ghp_new_secret" {
		t.Fatalf("decrypted system github_token mismatch: %q err=%v", st.GitHubToken, err)
	}

	// Certificates key_pem and acme_credentials encrypted at rest
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("example.com", nil, 30)
	if err != nil {
		t.Fatalf("gen cert: %v", err)
	}
	cert := &model.Certificate{
		Name:            "c1",
		Domain:          "example.com",
		Source:          "acme",
		ACMEProvider:    "cloudflare",
		ACMEEmail:       "ops@example.com",
		ACMECredentials: map[string]string{"api_token": "cf-secret-token"},
		CertPEM:         cPEM,
		KeyPEM:          kPEM,
		NotBefore:       &nb,
		NotAfter:        &na,
	}
	if err := store.CreateCertificate(cert); err != nil {
		t.Fatalf("create cert: %v", err)
	}
	var rawKeyPEM, rawCreds string
	if err := store.db.QueryRow(`SELECT key_pem, acme_credentials FROM certificates WHERE id = ?`, cert.ID).Scan(&rawKeyPEM, &rawCreds); err != nil {
		t.Fatalf("scan raw cert: %v", err)
	}
	if !strings.HasPrefix(rawKeyPEM, "enc:v1:") || !strings.Contains(rawCreds, "enc:v1:") {
		t.Fatalf("expected encrypted cert key & creds, got key=%q creds=%q", rawKeyPEM[:min(20, len(rawKeyPEM))], rawCreds)
	}
	loadedCert, err := store.GetCertificate(cert.ID)
	if err != nil {
		t.Fatalf("get cert: %v", err)
	}
	if loadedCert.KeyPEM != kPEM || loadedCert.ACMECredentials["api_token"] != "cf-secret-token" {
		t.Fatalf("decrypted cert mismatch")
	}

	// Notification channel url encrypted at rest
	ch := &model.NotificationChannel{
		Name:     "tg",
		Provider: "telegram",
		URL:      "telegram://123456:ABCDEF@telegram?chats=-1001",
		Enabled:  true,
		Events:   []string{"node_offline"},
	}
	if err := store.CreateNotificationChannel(ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	var rawURL string
	if err := store.db.QueryRow(`SELECT url FROM notification_channels WHERE id = ?`, ch.ID).Scan(&rawURL); err != nil {
		t.Fatalf("scan raw channel url: %v", err)
	}
	if !strings.HasPrefix(rawURL, "enc:v1:") {
		t.Fatalf("expected encrypted notification url, got %q", rawURL)
	}
	loadedCh, err := store.GetNotificationChannel(ch.ID)
	if err != nil || loadedCh.URL != ch.URL {
		t.Fatalf("decrypted notification url mismatch: %q err=%v", loadedCh.URL, err)
	}

	// Ensure transactional maintenance cleanup works cleanly
	if err := store.RecordTrafficHourly(1, 100, 200); err != nil {
		t.Fatalf("record hourly: %v", err)
	}
	deleted, err := store.ClearAllTrafficHistory()
	if err != nil || deleted == 0 {
		t.Fatalf("expected ClearAllTrafficHistory to delete rows, got %d err=%v", deleted, err)
	}
	if _, err := store.PruneTrafficHistoryRange("2026-01-01 00:00", "2026-01-02 00:00"); err != nil {
		t.Fatalf("PruneTrafficHistoryRange failed: %v", err)
	}
	if _, _, err := store.CleanupMaintenanceData(30, true); err != nil {
		t.Fatalf("CleanupMaintenanceData failed: %v", err)
	}
	_ = time.Now()
}
