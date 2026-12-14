package safenet

import (
	"net"
	"testing"
)

func TestIsDisallowedIP(t *testing.T) {
	disallowed := []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1",
		"169.254.169.254", "100.100.100.200", "0.0.0.0",
		"192.0.2.1", "198.51.100.1", "203.0.113.1",
		"::1", "fe80::1", "fc00::1", "2001:db8::1", "::ffff:127.0.0.1",
	}
	for _, s := range disallowed {
		if !IsDisallowedIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be disallowed", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if IsDisallowedIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be allowed", s)
		}
	}
}

func TestValidateHTTPURL(t *testing.T) {
	if _, err := ValidateHTTPURL("https://example.com/sub", false); err != nil {
		t.Fatalf("expected public https URL allowed, got %v", err)
	}
	if _, err := ValidateHTTPURL("http://127.0.0.1:8080/a", false); err == nil {
		t.Fatal("expected loopback URL rejected when allowPrivate=false")
	}
	if _, err := ValidateHTTPURL("http://127.0.0.1:8080/a", true); err != nil {
		t.Fatalf("expected loopback URL allowed when allowPrivate=true, got %v", err)
	}
	if _, err := ValidateHTTPURL("http://service.internal/x", false); err == nil {
		t.Fatal("expected .internal host rejected")
	}
	if _, err := ValidateHTTPURL("file:///etc/passwd", true); err == nil {
		t.Fatal("expected non-http scheme rejected")
	}
}
