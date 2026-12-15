package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
)

const (
	mihomoGitHubAPIBase   = "https://api.github.com/repos/MetaCubeX/mihomo/releases"
	mihomoReleaseCacheTTL = 15 * time.Minute
	maxMihomoArchiveBytes = 100 * 1024 * 1024 // 100 MB compressed
	maxMihomoBinaryBytes  = 200 * 1024 * 1024 // 200 MB decompressed
)

var (
	mihomoVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9._-]+)?$`)
	allowedMihomoHosts   = map[string]bool{
		"github.com":                           true,
		"objects.githubusercontent.com":        true,
		"release-assets.githubusercontent.com": true,
	}
)

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
}

func verifyFileSHA256Digest(filePath, digest string) error {
	trimmed := strings.TrimSpace(digest)
	if trimmed == "" {
		return nil
	}
	expected, ok := strings.CutPrefix(strings.ToLower(trimmed), "sha256:")
	if !ok || len(expected) != 64 {
		return nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != expected {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", expected, actual)
	}
	return nil
}

type githubRelease struct {
	TagName     string               `json:"tag_name"`
	HTMLURL     string               `json:"html_url"`
	PublishedAt string               `json:"published_at"`
	Assets      []githubReleaseAsset `json:"assets"`
}

type MihomoReleaseManager struct {
	store                *db.Store
	apiBaseURL           string
	httpClient           *http.Client
	allowLoopbackForTest bool

	metaMu     sync.RWMutex
	latestInfo *model.MihomoReleaseInfo
	latestRaw  *githubRelease
	checkedAt  time.Time

	sf singleflight.Group
}

func NewMihomoReleaseManager(store *db.Store, _ string) *MihomoReleaseManager {
	m := &MihomoReleaseManager{
		store:      store,
		apiBaseURL: mihomoGitHubAPIBase,
	}
	m.httpClient = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !m.isAllowedDownloadURL(req.URL) {
				return fmt.Errorf("redirect to untrusted host %q blocked", req.URL.Hostname())
			}
			return nil
		},
	}
	return m
}

func isValidMihomoVersion(v string) bool {
	return mihomoVersionPattern.MatchString(strings.TrimSpace(v))
}

func isAllowedMihomoDownloadURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return allowedMihomoHosts[host]
}

func (m *MihomoReleaseManager) isAllowedDownloadURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if m != nil && m.allowLoopbackForTest {
		host := strings.ToLower(u.Hostname())
		if host == "127.0.0.1" || host == "localhost" {
			return u.Scheme == "http" || u.Scheme == "https"
		}
	}
	return isAllowedMihomoDownloadURL(u)
}

func (m *MihomoReleaseManager) githubToken() string {
	if m.store == nil {
		return ""
	}
	if st, err := m.store.GetSystemSettings(); err == nil {
		return strings.TrimSpace(st.GitHubToken)
	}
	return ""
}

func (m *MihomoReleaseManager) fetchRelease(ctx context.Context, endpoint string) (*githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mihob-hub")
	if tok := m.githubToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request github release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, errors.New("GitHub API rate limit exceeded; configure a GitHub Token in Settings")
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github api returned HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode github release: %w", err)
	}
	if !isValidMihomoVersion(rel.TagName) {
		return nil, fmt.Errorf("unexpected release tag %q", rel.TagName)
	}
	return &rel, nil
}

func releaseSupportedArches(rel *githubRelease) []string {
	arches := make([]string, 0, 2)
	for _, arch := range []string{"amd64", "arm64"} {
		expected := fmt.Sprintf("mihomo-linux-%s-%s.gz", arch, rel.TagName)
		for _, a := range rel.Assets {
			if a.Name == expected {
				arches = append(arches, arch)
				break
			}
		}
	}
	return arches
}

func (m *MihomoReleaseManager) GetLatestRelease(ctx context.Context, forceRefresh bool) (*model.MihomoReleaseInfo, error) {
	if !forceRefresh {
		m.metaMu.RLock()
		if m.latestInfo != nil && time.Since(m.checkedAt) < mihomoReleaseCacheTTL {
			cp := *m.latestInfo
			cp.Cached = true
			m.metaMu.RUnlock()
			return &cp, nil
		}
		m.metaMu.RUnlock()
	}

	ch := m.sf.DoChan("latest", func() (any, error) {
		reqCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rel, err := m.fetchRelease(reqCtx, strings.TrimRight(m.apiBaseURL, "/")+"/latest")
		if err != nil {
			return nil, err
		}

		now := time.Now().UTC()
		info := &model.MihomoReleaseInfo{
			Version:     rel.TagName,
			PublishedAt: rel.PublishedAt,
			ReleaseURL:  rel.HTMLURL,
			Assets:      releaseSupportedArches(rel),
			CheckedAt:   now,
			Cached:      false,
		}

		m.metaMu.Lock()
		m.latestInfo = info
		m.latestRaw = rel
		m.checkedAt = now
		m.metaMu.Unlock()

		cp := *info
		return &cp, nil
	})
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		info, _ := res.Val.(*model.MihomoReleaseInfo)
		cp := *info
		return &cp, nil
	}
}

func (s *Server) handleLatestMihomo(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	info, err := s.mihomo.GetLatestRelease(r.Context(), refresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}
