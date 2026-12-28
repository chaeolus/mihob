package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/curve25519"
)

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func RandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func RandomToken(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func RandomBase64(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func NewUUID() string {
	return uuid.NewString()
}

func SHA256Hex(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

// GenerateRealityKeyPair generates an X25519 keypair encoded with RawURLEncoding,
// matching `mihomo generate reality-keypair`.
func GenerateRealityKeyPair() (privateKey string, publicKey string, err error) {
	priv, pub, err := generateX25519KeyPair()
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(priv[:]),
		base64.RawURLEncoding.EncodeToString(pub),
		nil
}

// GenerateWireGuardKeyPair generates a standard Curve25519 WireGuard keypair in StdEncoding Base64.
func GenerateWireGuardKeyPair() (privateKey string, publicKey string, err error) {
	priv, pub, err := generateX25519KeyPair()
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv[:]),
		base64.StdEncoding.EncodeToString(pub),
		nil
}

// GenerateMASQUEKeyPair generates an ECDSA P-256 keypair encoded in Base64 DER
// (SEC1 ECPrivateKey for private_key, PKIX SPKI for public_key), matching Mihomo / usque MASQUE expectations.
func GenerateMASQUEKeyPair() (privateKey string, publicKey string, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	privDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(privDER),
		base64.StdEncoding.EncodeToString(pubDER),
		nil
}

// GenerateSudokuV2KeyPair generates an X25519 keypair encoded with RawURLEncoding,
// matching MetaCubeX/mihomo `mihomo generate sudoku-v2-keypair`.
func GenerateSudokuV2KeyPair() (privateKey string, publicKey string, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(k.Bytes()),
		base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()),
		nil
}

func parseSudokuV2PrivateKey(priv string) (*ecdh.PrivateKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(priv))
	if err != nil || len(b) != 32 {
		return nil, errors.New("sudoku v2: malformed private key")
	}
	k, err := ecdh.X25519().NewPrivateKey(b)
	if err != nil {
		return nil, errors.New("sudoku v2: malformed private key")
	}
	return k, nil
}

// SudokuV2PublicKey derives the base64url-encoded X25519 public key from a Sudoku v2 private key.
func SudokuV2PublicKey(priv string) (string, error) {
	k, err := parseSudokuV2PrivateKey(priv)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

// SudokuV2Credential returns the server-side user credential for a Sudoku v2 private key:
// base64url(sha256(priv)[:8] || pub).
func SudokuV2Credential(priv string) (string, error) {
	k, err := parseSudokuV2PrivateKey(priv)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(k.Bytes())
	cred := make([]byte, 0, 8+len(k.PublicKey().Bytes()))
	cred = append(cred, sum[:8]...)
	cred = append(cred, k.PublicKey().Bytes()...)
	return base64.RawURLEncoding.EncodeToString(cred), nil
}

func generateX25519KeyPair() ([32]byte, []byte, error) {
	var priv [32]byte
	if _, err := rand.Read(priv[:]); err != nil {
		return priv, nil, err
	}
	// Standard Curve25519 clamping
	priv[0] &= 248
	priv[31] &= 127
	priv[31] |= 64

	pub, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		return priv, nil, err
	}
	return priv, pub, nil
}

func GenerateShortID() string {
	return RandomHex(4) // 8 hex chars
}

// GenerateSelfSignedCert creates an ECDSA P-256 self-signed certificate valid for days.
func GenerateSelfSignedCert(domain string, sans []string, validDays int) (certPEM, keyPEM string, notBefore, notAfter time.Time, err error) {
	if validDays <= 0 {
		validDays = 3650
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}
	now := time.Now().UTC().Add(-5 * time.Minute)
	expiry := now.Add(time.Duration(validDays) * 24 * time.Hour)

	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: domain,
		},
		NotBefore:             now,
		NotAfter:              expiry,
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	seen := map[string]struct{}{}
	addHost := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		if _, ok := seen[h]; ok {
			return
		}
		seen[h] = struct{}{}
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	addHost(domain)
	for _, s := range sans {
		addHost(s)
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}
	cPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	kPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(cPEM), string(kPEM), now, expiry, nil
}

type CertMetadata struct {
	CommonName  string
	SANs        []string
	Issuer      string
	NotBefore   time.Time
	NotAfter    time.Time
	Fingerprint string
}

// CertFingerprintSHA256 returns the lowercase hex SHA-256 fingerprint of the leaf
// X.509 certificate in certPEM, matching Mihomo's TLS `fingerprint` field.
func CertFingerprintSHA256(certPEM string) string {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// NormalizeCertFingerprint cleans a user-supplied SHA-256 certificate fingerprint
// (e.g. output from `openssl x509 -noout -fingerprint -sha256` or Chrome's viewer)
// into a compact lowercase hex string suitable for Mihomo's `fingerprint` field.
func NormalizeCertFingerprint(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, prefix := range []string{"sha256 fingerprint=", "sha-256 fingerprint=", "sha256:", "sha-256:"} {
		if strings.HasPrefix(lower, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			break
		}
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == ':' || r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

func ParseCertPEM(certPEM, keyPEM string) (*CertMetadata, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return nil, errors.New("invalid certificate PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse x509 cert: %w", err)
	}
	if strings.TrimSpace(keyPEM) != "" {
		kblock, _ := pem.Decode([]byte(keyPEM))
		if kblock == nil {
			return nil, errors.New("invalid private key PEM")
		}
	}
	var sans []string
	sans = append(sans, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}
	issuer := cert.Issuer.CommonName
	if issuer == "" && len(cert.Issuer.Organization) > 0 {
		issuer = cert.Issuer.Organization[0]
	}
	sum := sha256.Sum256(cert.Raw)
	return &CertMetadata{
		CommonName:  cert.Subject.CommonName,
		SANs:        sans,
		Issuer:      issuer,
		NotBefore:   cert.NotBefore,
		NotAfter:    cert.NotAfter,
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}

type AdminClaims struct {
	AdminID  int64  `json:"aid"`
	Username string `json:"usr"`
	jwt.RegisteredClaims
}

func SignAdminJWT(secret string, adminID int64, username string, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := AdminClaims{
		AdminID:   adminID,
		Username:  username,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		Issuer:    "mihob",
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString([]byte(secret))
}

func VerifyAdminJWT(secret, tokenStr string) (*AdminClaims, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &AdminClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := tok.Claims.(*AdminClaims)
	if !ok || !tok.Valid {
		return nil, errors.New("invalid token claims")
	}
	return claims, nil
}

const secretEncPrefix = "enc:v1:"

// LoadOrCreateSecretKey loads a 32-byte master key for encrypting stored secrets at rest.
// Precedence: MIHOB_SECRET_KEY env var (SHA-256 derived) > key file at path > newly generated key file (0600).
// When path is empty (e.g. in-memory tests), an ephemeral 32-byte key is returned.
func LoadOrCreateSecretKey(path string) ([]byte, error) {
	if envKey := strings.TrimSpace(os.Getenv("MIHOB_SECRET_KEY")); envKey != "" {
		sum := sha256.Sum256([]byte(envKey))
		return sum[:], nil
	}
	path = strings.TrimSpace(path)
	if path == "" {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		return k, nil
	}
	if raw, err := os.ReadFile(path); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if decoded, decErr := hex.DecodeString(trimmed); decErr == nil && len(decoded) == 32 {
			return decoded, nil
		}
		if len(trimmed) > 0 {
			sum := sha256.Sum256([]byte(trimmed))
			return sum[:], nil
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read secret key: %w", err)
	}

	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create secret key dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write secret key: %w", err)
	}
	return k, nil
}

// EncryptSecret encrypts plaintext with AES-256-GCM and encodes it with the enc:v1: prefix.
func EncryptSecret(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errors.New("invalid encryption key length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return secretEncPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptSecret decrypts an enc:v1: AES-256-GCM ciphertext produced by EncryptSecret.
func DecryptSecret(key []byte, encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errors.New("invalid decryption key length")
	}
	payload, ok := strings.CutPrefix(encoded, secretEncPrefix)
	if !ok {
		return "", errors.New("unsupported secret ciphertext format")
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("decode secret: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("corrupted secret ciphertext")
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}

// EncryptSecretIfNeeded encrypts plaintext with AES-256-GCM when key is 32 bytes,
// plaintext is non-empty, and plaintext is not already enc:v1:-prefixed.
func EncryptSecretIfNeeded(key []byte, plaintext string) (string, error) {
	if len(key) != 32 || plaintext == "" || strings.HasPrefix(plaintext, secretEncPrefix) {
		return plaintext, nil
	}
	return EncryptSecret(key, plaintext)
}

// DecryptSecretOrPlaintext decrypts enc:v1:-prefixed ciphertexts when key is 32 bytes,
// returning legacy plaintext values unchanged for seamless migration.
func DecryptSecretOrPlaintext(key []byte, value string) (string, error) {
	if len(key) != 32 || value == "" || !strings.HasPrefix(value, secretEncPrefix) {
		return value, nil
	}
	return DecryptSecret(key, value)
}
