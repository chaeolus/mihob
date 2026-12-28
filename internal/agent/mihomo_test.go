package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/protocol"
)

func TestSupervisorStartReinjectsControllerSecret(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	oldYAML := "mode: direct\nsecret: old-stale-secret\nexternal-controller: 127.0.0.1:9090\nlisteners: []\n"
	if err := os.WriteFile(cfgPath, []byte(oldYAML), 0o600); err != nil {
		t.Fatalf("write old config: %v", err)
	}

	sup := NewMihomoSupervisor("nonexistent-mihomo-for-test", dir)
	ctx, cancel := context.WithCancel(context.Background())
	if err := sup.Start(ctx); err != nil {
		cancel()
		t.Fatalf("Start failed: %v", err)
	}
	cancel()
	sup.Wait()

	updatedRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(updatedRaw, &doc); err != nil {
		t.Fatalf("unmarshal updated config: %v", err)
	}
	if got, _ := doc["secret"].(string); got != sup.secret {
		t.Fatalf("expected secret %q re-injected into existing config.yaml, got %q", sup.secret, got)
	}
}

func TestSupervisorApplyConfigShortCircuitUnchangedHash(t *testing.T) {
	sup := NewMihomoSupervisor("nonexistent-mihomo-for-test", t.TempDir())
	sup.mu.Lock()
	sup.running = true
	sup.configHash = "abc123"
	sup.mu.Unlock()

	err := sup.ApplyConfig(context.Background(), &protocol.PushConfigPayload{
		ConfigHash: "abc123",
		ConfigYAML: "invalid: [yaml",
	})
	if err != nil {
		t.Fatalf("expected unchanged hash short-circuit to succeed, got %v", err)
	}
}

func TestSupervisorFetchKernelInfoPropagatesControllerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	sup := NewMihomoSupervisor("nonexistent-mihomo-for-test", t.TempDir())
	sup.ctrlAddr = strings.TrimPrefix(srv.URL, "http://")
	if _, err := sup.FetchKernelInfo(context.Background(), 100); err != nil {
		t.Fatalf("unexpected hard error: %v", err)
	}
	info, err := sup.FetchKernelInfo(context.Background(), 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.Success {
		t.Fatalf("expected Success=false when all controller endpoints return 500")
	}
	if info.Error == "" {
		t.Fatalf("expected non-empty Error when all controller endpoints fail")
	}
}

func TestTrafficCollectorLoadPendingPreservesDomainsAndNIC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pending-traffic.json")
	sup := NewMihomoSupervisor("nonexistent-mihomo-for-test", dir)
	c := NewTrafficCollector(sup)

	// Save pending report with domain + NIC counters
	payload := protocol.TrafficReportPayload{
		NodeUpload:   100,
		NodeDownload: 200,
		NicUpload:    300,
		NicDownload:  400,
		NicAvailable: true,
		Domains: []protocol.DomainTrafficDelta{
			{InboundName: "vless-443", InboundUser: "alice", Domain: "example.com", Upload: 50, Download: 60},
		},
	}
	raw, _ := json.Marshal(payload)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write pending file: %v", err)
	}

	// Note: domainStatsEnabled is still false at startup
	nicUp, nicDown := c.LoadPending(path)
	if nicUp != 300 || nicDown != 400 {
		t.Fatalf("expected NIC pending (300,400), got (%d,%d)", nicUp, nicDown)
	}
	rep := c.DrainReport()
	if rep == nil || len(rep.Domains) != 1 || rep.Domains[0].Domain != "example.com" {
		t.Fatalf("expected persisted domain stats to survive LoadPending, got %+v", rep)
	}
}
