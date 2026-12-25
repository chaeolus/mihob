package crypto

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestPasswordHashAndCheck(t *testing.T) {
	h, err := HashPassword("s3cr3t-pass!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !CheckPassword(h, "s3cr3t-pass!") {
		t.Fatal("expected CheckPassword to accept matching password")
	}
	if CheckPassword(h, "wrong-pass") {
		t.Fatal("expected CheckPassword to reject wrong password")
	}
}

func TestKeyPairGenerators(t *testing.T) {
	rPriv, rPub, err := GenerateRealityKeyPair()
	if err != nil || rPriv == "" || rPub == "" || rPriv == rPub {
		t.Fatalf("unexpected Reality keypair: priv=%q pub=%q err=%v", rPriv, rPub, err)
	}
	if b, err := base64.RawURLEncoding.DecodeString(rPriv); err != nil || len(b) != 32 {
		t.Fatalf("expected 32-byte raw-url Reality privkey, got len=%d err=%v", len(b), err)
	}

	wgPriv, wgPub, err := GenerateWireGuardKeyPair()
	if err != nil || wgPriv == "" || wgPub == "" {
		t.Fatalf("unexpected WG keypair: err=%v", err)
	}
	if b, err := base64.StdEncoding.DecodeString(wgPub); err != nil || len(b) != 32 {
		t.Fatalf("expected 32-byte std-b64 WG pubkey, got len=%d err=%v", len(b), err)
	}

	mPriv, mPub, err := GenerateMASQUEKeyPair()
	if err != nil || mPriv == "" || mPub == "" {
		t.Fatalf("unexpected MASQUE keypair: err=%v", err)
	}

	sPriv, sPub, err := GenerateSudokuV2KeyPair()
	if err != nil || sPriv == "" || sPub == "" || sPriv == sPub {
		t.Fatalf("unexpected Sudoku v2 keypair: priv=%q pub=%q err=%v", sPriv, sPub, err)
	}
	derivedPub, err := SudokuV2PublicKey(sPriv)
	if err != nil || derivedPub != sPub {
		t.Fatalf("SudokuV2PublicKey mismatch: got=%q want=%q err=%v", derivedPub, sPub, err)
	}
	cred, err := SudokuV2Credential(sPriv)
	if err != nil {
		t.Fatalf("SudokuV2Credential: %v", err)
	}
	credBytes, err := base64.RawURLEncoding.DecodeString(cred)
	if err != nil || len(credBytes) != 40 {
		t.Fatalf("expected 40-byte raw-url Sudoku v2 credential, got len=%d err=%v", len(credBytes), err)
	}
	if _, err := SudokuV2PublicKey("invalid"); err == nil {
		t.Fatal("expected SudokuV2PublicKey to reject invalid key")
	}
	if _, err := SudokuV2Credential("invalid"); err == nil {
		t.Fatal("expected SudokuV2Credential to reject invalid key")
	}
}

func TestSelfSignedCertAndFingerprint(t *testing.T) {
	certPEM, keyPEM, _, _, err := GenerateSelfSignedCert("node.example.com", []string{"1.2.3.4"}, 30)
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert: %v", err)
	}
	meta, err := ParseCertPEM(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("ParseCertPEM: %v", err)
	}
	if meta.CommonName != "node.example.com" || len(meta.SANs) != 2 {
		t.Fatalf("unexpected cert metadata: %+v", meta)
	}
	fp := CertFingerprintSHA256(certPEM)
	if fp == "" || fp != meta.Fingerprint {
		t.Fatalf("fingerprint mismatch: %q vs %q", fp, meta.Fingerprint)
	}
	if got := NormalizeCertFingerprint("SHA256 Fingerprint=" + fp[:4] + ":" + fp[4:]); got != fp {
		t.Fatalf("NormalizeCertFingerprint got %q want %q", got, fp)
	}
}

func TestAdminJWT(t *testing.T) {
	tok, err := SignAdminJWT("test-secret", 42, "admin", time.Hour)
	if err != nil {
		t.Fatalf("SignAdminJWT: %v", err)
	}
	claims, err := VerifyAdminJWT("test-secret", tok)
	if err != nil {
		t.Fatalf("VerifyAdminJWT: %v", err)
	}
	if claims.AdminID != 42 || claims.Username != "admin" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if _, err := VerifyAdminJWT("wrong-secret", tok); err == nil {
		t.Fatal("expected VerifyAdminJWT to reject wrong secret")
	}
	expiredTok, err := SignAdminJWT("test-secret", 42, "admin", -time.Minute)
	if err != nil {
		t.Fatalf("SignAdminJWT expired: %v", err)
	}
	if _, err := VerifyAdminJWT("test-secret", expiredTok); err == nil {
		t.Fatal("expected VerifyAdminJWT to reject expired token")
	}
}
