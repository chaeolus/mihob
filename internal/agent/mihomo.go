package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/protocol"
)

var (
	semverExtractRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)
	connIDRe        = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
)

func probeBinaryVersion(binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binPath, "-v").CombinedOutput()
	if err != nil {
		return ""
	}
	m := semverExtractRe.FindString(string(out))
	if m == "" {
		return ""
	}
	if !strings.HasPrefix(m, "v") {
		m = "v" + m
	}
	return m
}

type MihomoSupervisor struct {
	binPath    string
	dataDir    string
	socketPath string
	ctrlAddr   string
	secret     string

	mu              sync.RWMutex
	opMu            sync.Mutex // serializes ApplyConfig operations
	versionFetching atomic.Bool
	cmd             *exec.Cmd
	running         bool
	version         string
	configHash      string
	httpClient      *http.Client
	wsDialer        *websocket.Dialer
	restartCh       chan struct{}
	doneCh          chan struct{}
}

func NewMihomoSupervisor(binPath, dataDir string) *MihomoSupervisor {
	if binPath == "" {
		binPath = "mihomo"
	}
	absData, err := filepath.Abs(dataDir)
	if err == nil {
		dataDir = absData
	}
	sockPath := filepath.Join(dataDir, "mihomo.sock")
	ctrlAddr := "127.0.0.1:19090"
	secret := crypto.RandomHex(16)
	initialVer := probeBinaryVersion(binPath)

	s := &MihomoSupervisor{
		binPath:    binPath,
		version:    initialVer,
		dataDir:    dataDir,
		socketPath: sockPath,
		ctrlAddr:   ctrlAddr,
		secret:     secret,
		restartCh:  make(chan struct{}, 1),
		doneCh:     make(chan struct{}),
	}

	if runtime.GOOS != "windows" {
		dialUnix := func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		}
		// No blanket httpClient.Timeout so per-request contexts (e.g. >10s delay probes) govern duration.
		s.httpClient = &http.Client{
			Transport: &http.Transport{
				DialContext: dialUnix,
			},
		}
		s.wsDialer = &websocket.Dialer{
			NetDialContext:   dialUnix,
			HandshakeTimeout: 5 * time.Second,
		}
	} else {
		s.httpClient = &http.Client{}
		s.wsDialer = &websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	}
	return s
}

func (s *MihomoSupervisor) apiBaseURL() string {
	if runtime.GOOS != "windows" {
		return "http://unix"
	}
	return "http://" + s.ctrlAddr
}

func (s *MihomoSupervisor) wsBaseURL() string {
	if runtime.GOOS != "windows" {
		return "ws://unix"
	}
	return "ws://" + s.ctrlAddr
}

func (s *MihomoSupervisor) Start(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Join(s.dataDir, "certs"), 0o755); err != nil {
		return err
	}
	cfgPath := filepath.Join(s.dataDir, "config.yaml")
	if raw, err := os.ReadFile(cfgPath); os.IsNotExist(err) {
		bootstrap := s.injectController(map[string]any{
			"mode":      "direct",
			"log-level": "info",
			"listeners": []any{},
		})
		b, _ := yaml.Marshal(bootstrap)
		if err := writeFileAtomic(cfgPath, b, 0o600); err != nil {
			return err
		}
	} else if err == nil {
		// Re-inject current controller secret & socket path on restart so hot-reload never hits 401.
		var doc map[string]any
		if uErr := yaml.Unmarshal(raw, &doc); uErr != nil || doc == nil {
			doc = map[string]any{
				"mode":      "direct",
				"log-level": "info",
				"listeners": []any{},
			}
		}
		doc = s.injectController(doc)
		if b, mErr := yaml.Marshal(doc); mErr == nil {
			if wErr := writeFileAtomic(cfgPath, b, 0o600); wErr != nil {
				return wErr
			}
		}
	} else {
		return err
	}

	go s.superviseLoop(ctx)
	return nil
}

// Wait blocks until superviseLoop has reaped mihomo and exited.
func (s *MihomoSupervisor) Wait() {
	<-s.doneCh
}

func (s *MihomoSupervisor) superviseLoop(ctx context.Context) {
	defer close(s.doneCh)
	defer func() {
		if runtime.GOOS != "windows" {
			_ = os.Remove(s.socketPath)
		}
	}()
	cfgPath := filepath.Join(s.dataDir, "config.yaml")
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		if runtime.GOOS != "windows" {
			_ = os.Remove(s.socketPath)
		}

		binPath := s.currentBinPath()
		cmd := exec.CommandContext(ctx, binPath, "-d", s.dataDir, "-f", cfgPath)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.WaitDelay = 5 * time.Second
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return os.ErrProcessDone
			}
			if runtime.GOOS != "windows" {
				if err := cmd.Process.Signal(syscall.SIGTERM); err == nil {
					return nil
				}
			}
			return cmd.Process.Kill()
		}

		if err := cmd.Start(); err != nil {
			log.Printf("[mihomo] failed to start (%s): %v; retrying in 5s", binPath, err)
			s.setRunning(false, nil)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}

		s.setRunning(true, cmd)
		log.Printf("[mihomo] started pid=%d", cmd.Process.Pid)

		runCtx, runCancel := context.WithCancel(ctx)
		go s.pollVersionUntilReady(runCtx)

		waitDone := make(chan struct{})
		var waitErr error
		go func() {
			waitErr = cmd.Wait()
			close(waitDone)
		}()

		select {
		case <-ctx.Done():
			runCancel()
			select {
			case <-waitDone:
			case <-time.After(6 * time.Second):
				_ = cmd.Process.Kill()
				<-waitDone
			}
			s.setRunning(false, nil)
			return
		case <-s.restartCh:
			runCancel()
			log.Printf("[mihomo] restart requested")
			if runtime.GOOS != "windows" {
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					_ = cmd.Process.Kill()
				}
			} else {
				_ = cmd.Process.Kill()
			}
			select {
			case <-waitDone:
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-waitDone
			}
			s.setRunning(false, nil)
		case <-waitDone:
			runCancel()
			s.setRunning(false, nil)
			if ctx.Err() != nil {
				return
			}
			log.Printf("[mihomo] process exited: %v; restarting in 3s", waitErr)
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func (s *MihomoSupervisor) setRunning(running bool, cmd *exec.Cmd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = running
	s.cmd = cmd
}

func (s *MihomoSupervisor) currentBinPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.binPath
}

func (s *MihomoSupervisor) pollVersionUntilReady(ctx context.Context) {
	const maxAttempts = 20
	delay := 600 * time.Millisecond
	for range maxAttempts {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = time.Second
		if ver, err := s.FetchVersion(); err == nil && strings.TrimSpace(ver) != "" {
			s.mu.Lock()
			s.version = strings.TrimSpace(ver)
			s.mu.Unlock()
			return
		}
	}
}

// RefreshVersionAsync fetches the live mihomo version in the background if missing.
func (s *MihomoSupervisor) RefreshVersionAsync() {
	running, ver, _ := s.Status()
	if !running || ver != "" {
		return
	}
	if !s.versionFetching.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.versionFetching.Store(false)
		if fetched, err := s.FetchVersion(); err == nil && strings.TrimSpace(fetched) != "" {
			s.mu.Lock()
			s.version = strings.TrimSpace(fetched)
			s.mu.Unlock()
		}
	}()
}

func (s *MihomoSupervisor) Status() (running bool, version string, configHash string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running, s.version, s.configHash
}

func (s *MihomoSupervisor) Restart() {
	select {
	case s.restartCh <- struct{}{}:
	default:
	}
}

func (s *MihomoSupervisor) injectController(doc map[string]any) map[string]any {
	if doc == nil {
		doc = map[string]any{}
	}
	doc["secret"] = s.secret
	if runtime.GOOS != "windows" {
		// Use Unix socket exclusively on POSIX so agent never binds an unnecessary TCP port.
		delete(doc, "external-controller")
		doc["external-controller-unix"] = s.socketPath
	} else {
		doc["external-controller"] = s.ctrlAddr
	}
	return doc
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (s *MihomoSupervisor) ApplyConfig(ctx context.Context, payload *protocol.PushConfigPayload) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	// Short-circuit unchanged configs while mihomo is running.
	running, _, currentHash := s.Status()
	if payload.ConfigHash != "" && payload.ConfigHash == currentHash && running {
		return nil
	}

	certsDir := filepath.Join(s.dataDir, "certs")
	if err := os.MkdirAll(certsDir, 0o755); err != nil {
		return err
	}

	// 1. Back up existing certs and write updated certificates atomically.
	type certBackup struct {
		path    string
		existed bool
		data    []byte
		perm    os.FileMode
	}
	backups := make([]certBackup, 0, len(payload.Certs)*2)
	restoreCerts := func() {
		for _, bk := range backups {
			if bk.existed {
				_ = writeFileAtomic(bk.path, bk.data, bk.perm)
			} else {
				_ = os.Remove(bk.path)
			}
		}
	}
	writeCertWithBackup := func(path string, data []byte, perm os.FileMode) error {
		bk := certBackup{path: path, perm: perm}
		if old, rErr := os.ReadFile(path); rErr == nil {
			bk.existed = true
			bk.data = old
		}
		backups = append(backups, bk)
		return writeFileAtomic(path, data, perm)
	}
	keepCertFiles := make(map[string]bool, len(payload.Certs)*2)
	for _, cf := range payload.Certs {
		crtName := fmt.Sprintf("cert-%d.crt", cf.ID)
		keyName := fmt.Sprintf("cert-%d.key", cf.ID)
		keepCertFiles[crtName] = true
		keepCertFiles[keyName] = true
		crtPath := filepath.Join(certsDir, crtName)
		keyPath := filepath.Join(certsDir, keyName)
		if err := writeCertWithBackup(crtPath, []byte(cf.CertPEM), 0o644); err != nil {
			restoreCerts()
			return fmt.Errorf("write cert %d: %w", cf.ID, err)
		}
		if err := writeCertWithBackup(keyPath, []byte(cf.KeyPEM), 0o600); err != nil {
			restoreCerts()
			return fmt.Errorf("write key %d: %w", cf.ID, err)
		}
	}

	// 2. Parse & inject controlled API endpoints
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(payload.ConfigYAML), &doc); err != nil {
		restoreCerts()
		return fmt.Errorf("parse pushed yaml: %w", err)
	}
	doc = s.injectController(doc)
	finalBytes, err := yaml.Marshal(doc)
	if err != nil {
		restoreCerts()
		return fmt.Errorf("marshal final yaml: %w", err)
	}

	// 3. Validate candidate with `mihomo -t` (with timeout)
	candPath := filepath.Join(s.dataDir, "config.candidate.yaml")
	if err := writeFileAtomic(candPath, finalBytes, 0o600); err != nil {
		restoreCerts()
		return err
	}
	defer func() { _ = os.Remove(candPath) }()

	valCtx, valCancel := context.WithTimeout(ctx, 20*time.Second)
	defer valCancel()
	testCmd := exec.CommandContext(valCtx, s.currentBinPath(), "-t", "-d", s.dataDir, "-f", candPath)
	if out, err := testCmd.CombinedOutput(); err != nil {
		restoreCerts()
		if valCtx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("mihomo config validation timed out after 20s")
		}
		return fmt.Errorf("mihomo config validation failed: %s", strings.TrimSpace(string(out)))
	}

	// 4. Backup & atomic replace
	cfgPath := filepath.Join(s.dataDir, "config.yaml")
	bakPath := filepath.Join(s.dataDir, "config.bak.yaml")
	if oldBytes, err := os.ReadFile(cfgPath); err == nil {
		_ = writeFileAtomic(bakPath, oldBytes, 0o600)
	}
	if err := writeFileAtomic(cfgPath, finalBytes, 0o600); err != nil {
		restoreCerts()
		return err
	}

	// 5. Hot reload via mihomo API (with brief startup readiness retry)
	if err := s.reloadConfigAPI(ctx, cfgPath); err != nil {
		// Rollback config and certs on reload failure
		if bakBytes, bErr := os.ReadFile(bakPath); bErr == nil {
			_ = writeFileAtomic(cfgPath, bakBytes, 0o600)
		}
		restoreCerts()
		return fmt.Errorf("hot reload failed (rolled back): %w", err)
	}

	// 6. Prune orphaned cert-*.{crt,key} files no longer referenced by pushed config.
	if entries, rErr := os.ReadDir(certsDir); rErr == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, "cert-") && (strings.HasSuffix(name, ".crt") || strings.HasSuffix(name, ".key")) && !keepCertFiles[name] {
				_ = os.Remove(filepath.Join(certsDir, name))
			}
		}
	}

	s.mu.Lock()
	s.configHash = payload.ConfigHash
	needVer := s.version == ""
	s.mu.Unlock()
	if needVer {
		s.RefreshVersionAsync()
	}
	return nil
}

func (s *MihomoSupervisor) doRequest(ctx context.Context, method, path string, body any) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		resp, err := s.doRequestNoDefaultTimeout(ctx, method, path, body)
		if err != nil {
			cancel()
			return nil, err
		}
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
		return resp, nil
	}
	return s.doRequestNoDefaultTimeout(ctx, method, path, body)
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnCloseBody) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (s *MihomoSupervisor) doRequestNoDefaultTimeout(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.apiBaseURL()+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.httpClient.Do(req)
}

func isTransientReloadError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such file") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connectex") ||
		strings.Contains(msg, "eof")
}

func (s *MihomoSupervisor) reloadConfigAPI(ctx context.Context, cfgPath string) error {
	deadline := time.Now().Add(8 * time.Second)
	delay := 200 * time.Millisecond
	for {
		resp, err := s.doRequest(ctx, http.MethodPut, "/configs?force=true", map[string]string{
			"path": cfgPath,
		})
		if err != nil {
			if ctx.Err() != nil || !isTransientReloadError(err) || time.Now().After(deadline) {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
			if delay < 500*time.Millisecond {
				delay += 100 * time.Millisecond
			}
			continue
		}
		status := resp.StatusCode
		var bodyStr string
		if status >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			bodyStr = strings.TrimSpace(string(b))
		}
		_ = resp.Body.Close()
		if status >= 300 {
			return fmt.Errorf("status %d: %s", status, bodyStr)
		}
		return nil
	}
}

func (s *MihomoSupervisor) FetchVersion() (string, error) {
	resp, err := s.doRequest(context.Background(), http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", err
	}
	return v.Version, nil
}

type connSnapshot struct {
	DownloadTotal int64         `json:"downloadTotal"`
	UploadTotal   int64         `json:"uploadTotal"`
	Memory        uint64        `json:"memory"`
	Connections   []connTracker `json:"connections"`
}

type connTracker struct {
	ID          string   `json:"id"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Start       string   `json:"start"`
	Chains      []string `json:"chains"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	Metadata    struct {
		Network         string `json:"network"`
		Type            string `json:"type"`
		SourceIP        string `json:"sourceIP"`
		SourcePort      string `json:"sourcePort"`
		InboundName     string `json:"inboundName"`
		InboundUser     string `json:"inboundUser"`
		Host            string `json:"host"`
		SniffHost       string `json:"sniffHost"`
		DestinationIP   string `json:"destinationIP"`
		DestinationPort string `json:"destinationPort"`
	} `json:"metadata"`
}

func (s *MihomoSupervisor) CloseConnection(ctx context.Context, connID string, all bool) error {
	if all {
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.apiBaseURL()+"/connections", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+s.secret)
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
		return nil
	}
	id := strings.TrimSpace(connID)
	if !connIDRe.MatchString(id) {
		return fmt.Errorf("invalid connection id")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.apiBaseURL()+"/connections/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.secret)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (s *MihomoSupervisor) FetchKernelInfo(ctx context.Context, ruleLimit int) (*protocol.KernelInfoPayload, error) {
	if ruleLimit <= 0 {
		ruleLimit = 500
	}
	if ruleLimit > 2000 {
		ruleLimit = 2000
	}
	info := &protocol.KernelInfoPayload{
		Success:       true,
		Proxies:       []protocol.KernelProxyInfo{},
		Rules:         []protocol.KernelRuleInfo{},
		RuleProviders: []protocol.KernelRuleProviderInfo{},
	}

	var fetchErrs []string
	successCount := 0

	// 1. Proxies
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiBaseURL()+"/proxies", nil); err != nil {
		fetchErrs = append(fetchErrs, "proxies: "+err.Error())
	} else {
		req.Header.Set("Authorization", "Bearer "+s.secret)
		if resp, err := s.httpClient.Do(req); err != nil {
			fetchErrs = append(fetchErrs, "proxies: "+err.Error())
		} else {
			func() {
				defer resp.Body.Close()
				if resp.StatusCode >= 300 {
					fetchErrs = append(fetchErrs, fmt.Sprintf("proxies: HTTP %d", resp.StatusCode))
					return
				}
				var body struct {
					Proxies map[string]struct {
						Name    string   `json:"name"`
						Type    string   `json:"type"`
						Alive   bool     `json:"alive"`
						UDP     bool     `json:"udp"`
						Now     string   `json:"now"`
						All     []string `json:"all"`
						History []struct {
							Delay int `json:"delay"`
						} `json:"history"`
					} `json:"proxies"`
				}
				if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&body); err != nil {
					fetchErrs = append(fetchErrs, "proxies decode: "+err.Error())
					return
				}
				successCount++
				for mapName, p := range body.Proxies {
					name := p.Name
					if name == "" {
						name = mapName
					}
					lastDelay := 0
					if len(p.History) > 0 {
						lastDelay = p.History[len(p.History)-1].Delay
					}
					info.Proxies = append(info.Proxies, protocol.KernelProxyInfo{
						Name:      name,
						Type:      p.Type,
						Alive:     p.Alive,
						UDP:       p.UDP,
						Now:       p.Now,
						All:       p.All,
						LastDelay: lastDelay,
					})
				}
				sort.Slice(info.Proxies, func(i, j int) bool {
					iGroup := len(info.Proxies[i].All) > 0
					jGroup := len(info.Proxies[j].All) > 0
					if iGroup != jGroup {
						return iGroup
					}
					return info.Proxies[i].Name < info.Proxies[j].Name
				})
			}()
		}
	}

	// 2. Rules
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiBaseURL()+"/rules", nil); err != nil {
		fetchErrs = append(fetchErrs, "rules: "+err.Error())
	} else {
		req.Header.Set("Authorization", "Bearer "+s.secret)
		if resp, err := s.httpClient.Do(req); err != nil {
			fetchErrs = append(fetchErrs, "rules: "+err.Error())
		} else {
			func() {
				defer resp.Body.Close()
				if resp.StatusCode >= 300 {
					fetchErrs = append(fetchErrs, fmt.Sprintf("rules: HTTP %d", resp.StatusCode))
					return
				}
				var body struct {
					Rules []struct {
						Type    string `json:"type"`
						Payload string `json:"payload"`
						Proxy   string `json:"proxy"`
					} `json:"rules"`
				}
				if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&body); err != nil {
					fetchErrs = append(fetchErrs, "rules decode: "+err.Error())
					return
				}
				successCount++
				info.RulesTotal = len(body.Rules)
				n := min(len(body.Rules), ruleLimit)
				info.Rules = make([]protocol.KernelRuleInfo, n)
				for i := range n {
					info.Rules[i] = protocol.KernelRuleInfo{
						Type:    body.Rules[i].Type,
						Payload: body.Rules[i].Payload,
						Proxy:   body.Rules[i].Proxy,
					}
				}
			}()
		}
	}

	// 3. Rule Providers
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiBaseURL()+"/providers/rules", nil); err != nil {
		fetchErrs = append(fetchErrs, "providers: "+err.Error())
	} else {
		req.Header.Set("Authorization", "Bearer "+s.secret)
		if resp, err := s.httpClient.Do(req); err != nil {
			fetchErrs = append(fetchErrs, "providers: "+err.Error())
		} else {
			func() {
				defer resp.Body.Close()
				if resp.StatusCode >= 300 {
					fetchErrs = append(fetchErrs, fmt.Sprintf("providers: HTTP %d", resp.StatusCode))
					return
				}
				var body struct {
					Providers map[string]struct {
						Name        string `json:"name"`
						Behavior    string `json:"behavior"`
						Format      string `json:"format"`
						VehicleType string `json:"vehicleType"`
						RuleCount   int    `json:"ruleCount"`
						UpdatedAt   string `json:"updatedAt"`
					} `json:"providers"`
				}
				if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&body); err != nil {
					fetchErrs = append(fetchErrs, "providers decode: "+err.Error())
					return
				}
				successCount++
				for mapName, p := range body.Providers {
					name := p.Name
					if name == "" {
						name = mapName
					}
					info.RuleProviders = append(info.RuleProviders, protocol.KernelRuleProviderInfo{
						Name:        name,
						Behavior:    p.Behavior,
						Format:      p.Format,
						VehicleType: p.VehicleType,
						RuleCount:   p.RuleCount,
						UpdatedAt:   p.UpdatedAt,
					})
				}
				sort.Slice(info.RuleProviders, func(i, j int) bool {
					return info.RuleProviders[i].Name < info.RuleProviders[j].Name
				})
			}()
		}
	}

	if successCount == 0 && len(fetchErrs) > 0 {
		info.Success = false
		info.Error = strings.Join(fetchErrs, "; ")
		return info, nil
	}
	if len(fetchErrs) > 0 {
		info.Error = strings.Join(fetchErrs, "; ")
	}

	// Keep serialized payload well under Hub's WebSocket read limit.
	const maxPayload = protocol.MaxHubWSReadBytes - 64*1024
	if encoded, err := json.Marshal(info); err == nil && len(encoded) > maxPayload {
		for len(info.Rules) > 0 {
			info.Rules = info.Rules[:len(info.Rules)/2]
			if b, mErr := json.Marshal(info); mErr == nil && len(b) <= maxPayload {
				break
			}
		}
	}

	return info, nil
}

func (s *MihomoSupervisor) DialLogsWS(ctx context.Context, level string) (*websocket.Conn, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "info", "warning", "error":
		level = strings.ToLower(strings.TrimSpace(level))
	default:
		level = "info"
	}
	wsURL := fmt.Sprintf("%s/logs?level=%s", s.wsBaseURL(), url.QueryEscape(level))
	header := http.Header{}
	header.Set("Authorization", "Bearer "+s.secret)
	conn, resp, err := s.wsDialer.DialContext(ctx, wsURL, header)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return conn, err
}

func (s *MihomoSupervisor) KickUsers(ctx context.Context, identifiers []string) int {
	if len(identifiers) == 0 {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	targets := make(map[string]struct{}, len(identifiers))
	for _, id := range identifiers {
		if id != "" {
			targets[id] = struct{}{}
		}
	}
	resp, err := s.doRequest(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()

	var snap connSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return 0
	}

	var matchedIDs []string
	for _, c := range snap.Connections {
		if _, match := targets[c.Metadata.InboundUser]; match && c.ID != "" {
			matchedIDs = append(matchedIDs, c.ID)
		}
	}
	if len(matchedIDs) == 0 {
		return 0
	}

	var (
		wg     sync.WaitGroup
		kicked atomic.Int64
	)
	sem := make(chan struct{}, 6)
	for _, id := range matchedIDs {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			goto waitDone
		}
		wg.Add(1)
		go func(connID string) {
			defer wg.Done()
			defer func() { <-sem }()
			dResp, err := s.doRequest(ctx, http.MethodDelete, "/connections/"+url.PathEscape(connID), nil)
			if err == nil {
				_ = dResp.Body.Close()
				kicked.Add(1)
			}
		}(id)
	}
waitDone:
	wg.Wait()
	return int(kicked.Load())
}

func (s *MihomoSupervisor) DialConnectionsWS(ctx context.Context, intervalMs int) (*websocket.Conn, error) {
	url := fmt.Sprintf("%s/connections?interval=%d", s.wsBaseURL(), intervalMs)
	header := http.Header{}
	header.Set("Authorization", "Bearer "+s.secret)
	conn, resp, err := s.wsDialer.DialContext(ctx, url, header)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return conn, err
}

// ProbeProxyDelays tests latency for each named outbound proxy via Mihomo's controller API.
func (s *MihomoSupervisor) ProbeProxyDelays(ctx context.Context, proxyNames []string, testURL string, timeoutMs int) map[string]protocol.ProxyDelayResult {
	results := make(map[string]protocol.ProxyDelayResult, len(proxyNames))
	if len(proxyNames) == 0 {
		return results
	}
	testURL = strings.TrimSpace(testURL)
	if testURL == "" {
		testURL = "https://www.gstatic.com/generate_204"
	}
	if timeoutMs <= 0 || timeoutMs > 15000 {
		timeoutMs = 5000
	}

	var (
		wg sync.WaitGroup
		mu sync.Mutex
	)
	sem := make(chan struct{}, 6)
	for _, rawName := range proxyNames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			mu.Lock()
			results[name] = protocol.ProxyDelayResult{Error: ctx.Err().Error()}
			mu.Unlock()
			continue
		}
		wg.Add(1)
		go func(proxyName string) {
			defer wg.Done()
			defer func() { <-sem }()

			path := fmt.Sprintf("/proxies/%s/delay?url=%s&timeout=%d",
				url.PathEscape(proxyName),
				url.QueryEscape(testURL),
				timeoutMs,
			)
			reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs+2000)*time.Millisecond)
			defer cancel()

			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.apiBaseURL()+path, nil)
			if err != nil {
				mu.Lock()
				results[proxyName] = protocol.ProxyDelayResult{Error: err.Error()}
				mu.Unlock()
				return
			}
			req.Header.Set("Authorization", "Bearer "+s.secret)
			resp, err := s.httpClient.Do(req)
			if err != nil {
				mu.Lock()
				results[proxyName] = protocol.ProxyDelayResult{Error: err.Error()}
				mu.Unlock()
				return
			}
			defer resp.Body.Close()

			var body struct {
				Delay   int    `json:"delay"`
				Message string `json:"message"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body)
			res := protocol.ProxyDelayResult{Delay: body.Delay}
			if resp.StatusCode >= 300 || body.Delay <= 0 {
				if strings.TrimSpace(body.Message) != "" {
					res.Error = strings.TrimSpace(body.Message)
				} else {
					res.Error = fmt.Sprintf("probe failed (HTTP %d)", resp.StatusCode)
				}
				res.Delay = 0
			}
			mu.Lock()
			results[proxyName] = res
			mu.Unlock()
		}(name)
	}
	wg.Wait()
	return results
}
