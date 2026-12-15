package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mihob/mihob/internal/db"
)

func TestMihomoReleaseManagerAndGitHubToken(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := db.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	// Persist github_token in settings
	st, _ := store.GetSystemSettings()
	st.GitHubToken = "ghp_test_token_123"
	if err := store.SaveSystemSettings(st); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	loaded, _ := store.GetSystemSettings()
	if loaded.GitHubToken != "ghp_test_token_123" {
		t.Fatalf("expected github_token persisted, got %q", loaded.GitHubToken)
	}

	var seenAuthHeader string
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			seenAuthHeader = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName:     "v1.20.0",
				HTMLURL:     "https://github.com/MetaCubeX/mihomo/releases/tag/v1.20.0",
				PublishedAt: "2026-01-01T00:00:00Z",
				Assets: []githubReleaseAsset{
					{
						Name:               "mihomo-linux-amd64-v1.20.0.gz",
						BrowserDownloadURL: ghSrv.URL + "/download/mihomo-linux-amd64-v1.20.0.gz",
					},
					{
						Name:               "mihomo-linux-arm64-v1.20.0.gz",
						BrowserDownloadURL: ghSrv.URL + "/download/mihomo-linux-arm64-v1.20.0.gz",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	mgr := NewMihomoReleaseManager(store, tmpDir)
	mgr.apiBaseURL = ghSrv.URL + "/releases"
	mgr.allowLoopbackForTest = true

	info, err := mgr.GetLatestRelease(context.Background(), true)
	if err != nil {
		t.Fatalf("GetLatestRelease failed: %v", err)
	}
	if info.Version != "v1.20.0" || len(info.Assets) != 2 {
		t.Fatalf("unexpected release info: %+v", info)
	}
	if seenAuthHeader != "Bearer ghp_test_token_123" {
		t.Fatalf("expected Bearer github token header, got %q", seenAuthHeader)
	}

	// Subsequent call returns cached metadata
	cachedInfo, err := mgr.GetLatestRelease(context.Background(), false)
	if err != nil || !cachedInfo.Cached || cachedInfo.Version != "v1.20.0" {
		t.Fatalf("expected cached release info, got %+v (err=%v)", cachedInfo, err)
	}

	// Verify verifyFileSHA256Digest checks sha256: digest strictly
	samplePath := filepath.Join(tmpDir, "sample.bin")
	sampleBytes := []byte("hello-mihomo")
	if err := os.WriteFile(samplePath, sampleBytes, 0o644); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	sum := sha256.Sum256(sampleBytes)
	if err := verifyFileSHA256Digest(samplePath, "sha256:"+hex.EncodeToString(sum[:])); err != nil {
		t.Fatalf("expected matching sha256 digest to pass, got %v", err)
	}
	if err := verifyFileSHA256Digest(samplePath, "sha256:"+hex.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatalf("expected mismatched sha256 digest to fail")
	}
}
