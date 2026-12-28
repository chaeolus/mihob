package acme

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServeHTTPChallenge(t *testing.T) {
	m := NewManager(t.TempDir())
	m.challenges.Store("valid-token", "key-auth-123")

	// Hit
	req := httptest.NewRequest(http.MethodGet, "/.well-known/acme-challenge/valid-token", nil)
	rec := httptest.NewRecorder()
	m.ServeHTTPChallenge(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "key-auth-123" {
		t.Fatalf("expected 200 key-auth-123, got %d %q", rec.Code, rec.Body.String())
	}

	// Miss
	req = httptest.NewRequest(http.MethodGet, "/.well-known/acme-challenge/missing", nil)
	rec = httptest.NewRecorder()
	m.ServeHTTPChallenge(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}

	// Path traversal / nested path rejection
	for _, p := range []string{
		"/.well-known/acme-challenge/",
		"/.well-known/acme-challenge/a/b",
	} {
		req = httptest.NewRequest(http.MethodGet, p, nil)
		rec = httptest.NewRecorder()
		m.ServeHTTPChallenge(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %q, got %d", p, rec.Code)
		}
	}
}

func TestIssueValidationAndContextCancel(t *testing.T) {
	m := NewManager(t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Issue(ctx, IssueRequest{Domain: "example.com", Email: "a@example.com"}); err == nil {
		t.Fatalf("expected cancelled context error")
	}

	if _, err := m.Issue(context.Background(), IssueRequest{Email: "a@example.com"}); err == nil || !strings.Contains(err.Error(), "domain") {
		t.Fatalf("expected domain required error, got %v", err)
	}
	if _, err := m.Issue(context.Background(), IssueRequest{Domain: "example.com"}); err == nil || !strings.Contains(err.Error(), "email") {
		t.Fatalf("expected email required error, got %v", err)
	}
	if _, err := m.Issue(context.Background(), IssueRequest{
		Domain:   "example.com",
		Email:    "a@example.com",
		Provider: "unsupported-dns",
	}); err == nil || !strings.Contains(err.Error(), "unsupported ACME provider") {
		t.Fatalf("expected unsupported provider error, got %v", err)
	}
}
