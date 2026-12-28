package hub

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mihob/mihob/internal/safenet"
)

const (
	loginWindowDuration        = 60 * time.Second
	loginMaxAttemptsPerWin     = 10
	loginFailureLockoutCount   = 5
	loginLockoutDuration       = 60 * time.Second
	maxLoginRateLimiterEntries = 4096
	loginRateLimiterGCInterval = 30 * time.Second
	maxAPIRequestBodyBytes     = 2 << 20 // 2 MiB
)

func isDisallowedRemoteIP(ip net.IP) bool {
	return safenet.IsDisallowedIP(ip)
}

func isTrustedProxyIPWithFlag(remoteAddr string, forceTrust bool) bool {
	if forceTrust {
		return true
	}
	if v := strings.TrimSpace(os.Getenv("MIHOB_TRUST_PROXY")); strings.EqualFold(v, "true") || v == "1" {
		return true
	}
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate()
}

// extractClientIPFromXFF walks all X-Forwarded-For values from right to left,
// stripping trusted local/private reverse-proxy hops so a client-spoofed leftmost IP
// cannot bypass rate limiting while standard reverse-proxy setups work out of the box.
func extractClientIPFromXFF(headers []string) string {
	var ips []string
	for _, h := range headers {
		for part := range strings.SplitSeq(h, ",") {
			cand := strings.TrimSpace(part)
			if cand == "" {
				continue
			}
			if ip := net.ParseIP(cand); ip != nil {
				ips = append(ips, ip.String())
			}
		}
	}
	if len(ips) == 0 {
		return ""
	}
	for _, ip := range slices.Backward(ips) {
		if !isLocalOrPrivateIP(ip) {
			return ip
		}
	}
	// Purely LAN/private deployment: all hops are private, use the outermost hop.
	return ips[0]
}

func isLocalOrPrivateIP(raw string) bool {
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate()
}

// trustedRealIPMiddleware replaces unconditional middleware.RealIP so public direct clients
// cannot spoof X-Forwarded-For / X-Real-IP, while reverse-proxied deployments keep working.
func trustedRealIPMiddlewareWithFlag(forceTrust bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isTrustedProxyIPWithFlag(r.RemoteAddr, forceTrust) {
				if clientIP := extractClientIPFromXFF(r.Header.Values("X-Forwarded-For")); clientIP != "" {
					r.RemoteAddr = clientIP
				} else if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
					if ip := net.ParseIP(xri); ip != nil {
						r.RemoteAddr = ip.String()
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIPKey(r *http.Request) string {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil && host != "" {
		return host
	}
	if raw == "" {
		return "unknown"
	}
	return raw
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self' 'unsafe-inline'; " +
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
		"font-src 'self' data: https://fonts.gstatic.com; " +
		"img-src 'self' data: blob:; " +
		"connect-src 'self'; " +
		"frame-ancestors 'none'; " +
		"object-src 'none'; " +
		"base-uri 'self'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", csp)
		next.ServeHTTP(w, r)
	})
}

func maxBodyBytesMiddleware(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}

type loginAttemptState struct {
	attempts    []time.Time
	consecutive int
	lockedUntil time.Time
	lastSeen    time.Time
}

type loginRateLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginAttemptState
	lastGC  time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		entries: make(map[string]*loginAttemptState),
	}
}

// Allow checks whether an IP is allowed to attempt login now.
// Returns (allowed, retryAfterSeconds).
func (l *loginRateLimiter) Allow(ip string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.gcLocked(now)

	st := l.entries[ip]
	if st == nil {
		if len(l.entries) >= maxLoginRateLimiterEntries {
			if !l.evictOldestUnlockedLocked(now) {
				return false, int(loginLockoutDuration.Seconds())
			}
		}
		st = &loginAttemptState{}
		l.entries[ip] = st
	}
	st.lastSeen = now

	if !st.lockedUntil.IsZero() && now.Before(st.lockedUntil) {
		sec := int(st.lockedUntil.Sub(now).Seconds()) + 1
		return false, sec
	}

	cutoff := now.Add(-loginWindowDuration)
	kept := st.attempts[:0]
	for _, ts := range st.attempts {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	st.attempts = kept

	if len(st.attempts) >= loginMaxAttemptsPerWin {
		oldest := st.attempts[0]
		sec := max(int(oldest.Add(loginWindowDuration).Sub(now).Seconds())+1, 1)
		return false, sec
	}

	st.attempts = append(st.attempts, now)
	return true, 0
}

func (l *loginRateLimiter) RecordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	st := l.entries[ip]
	if st == nil {
		if len(l.entries) >= maxLoginRateLimiterEntries && !l.evictOldestUnlockedLocked(now) {
			return
		}
		st = &loginAttemptState{}
		l.entries[ip] = st
	}
	st.lastSeen = now
	st.consecutive++
	if st.consecutive >= loginFailureLockoutCount {
		st.lockedUntil = now.Add(loginLockoutDuration)
		st.consecutive = 0
	}
}

func (l *loginRateLimiter) RecordSuccess(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

func (l *loginRateLimiter) gcLocked(now time.Time) {
	if len(l.entries) < 256 {
		return
	}
	if len(l.entries) < maxLoginRateLimiterEntries && !l.lastGC.IsZero() && now.Sub(l.lastGC) < loginRateLimiterGCInterval {
		return
	}
	l.lastGC = now
	staleCutoff := now.Add(-10 * time.Minute)
	for k, v := range l.entries {
		if v.lastSeen.Before(staleCutoff) && !now.Before(v.lockedUntil) {
			delete(l.entries, k)
		}
	}
}

func (l *loginRateLimiter) evictOldestUnlockedLocked(now time.Time) bool {
	var oldestKey string
	var oldestSeen time.Time
	found := false
	for k, v := range l.entries {
		if !v.lockedUntil.IsZero() && now.Before(v.lockedUntil) {
			continue
		}
		if !found || v.lastSeen.Before(oldestSeen) {
			oldestKey = k
			oldestSeen = v.lastSeen
			found = true
		}
	}
	if !found {
		return false
	}
	delete(l.entries, oldestKey)
	return true
}

func writeRateLimited(w http.ResponseWriter, retryAfterSec int) {
	if retryAfterSec < 1 {
		retryAfterSec = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	writeError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
}

// ipRateLimiter is a bounded per-IP sliding-window rate limiter for public endpoints
// and invalid WebSocket handshakes.
type ipRateLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	maxHits int
	maxSize int
	entries map[string][]time.Time
	lastGC  time.Time
}

func newIPRateLimiter(window time.Duration, maxHits int) *ipRateLimiter {
	return &ipRateLimiter{
		window:  window,
		maxHits: maxHits,
		maxSize: maxLoginRateLimiterEntries,
		entries: make(map[string][]time.Time),
	}
}

func (l *ipRateLimiter) Allow(ip string, now time.Time) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gcLocked(now)
	cutoff := now.Add(-l.window)
	hits := l.entries[ip]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.maxHits {
		l.entries[ip] = kept
		return false
	}
	if len(kept) == 0 && len(l.entries) >= l.maxSize {
		return false
	}
	l.entries[ip] = append(kept, now)
	return true
}

func (l *ipRateLimiter) Record(ip string, now time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gcLocked(now)
	if _, ok := l.entries[ip]; !ok && len(l.entries) >= l.maxSize {
		return
	}
	cutoff := now.Add(-l.window)
	hits := l.entries[ip]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) < l.maxHits {
		kept = append(kept, now)
	}
	l.entries[ip] = kept
}

func (l *ipRateLimiter) IsLimited(ip string, now time.Time) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	hits := l.entries[ip]
	count := 0
	for _, ts := range hits {
		if ts.After(cutoff) {
			count++
		}
	}
	return count >= l.maxHits
}

func (l *ipRateLimiter) gcLocked(now time.Time) {
	if len(l.entries) < 256 {
		return
	}
	if len(l.entries) < l.maxSize && !l.lastGC.IsZero() && now.Sub(l.lastGC) < 30*time.Second {
		return
	}
	l.lastGC = now
	cutoff := now.Add(-l.window)
	for ip, hits := range l.entries {
		kept := hits[:0]
		for _, ts := range hits {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(l.entries, ip)
		} else {
			l.entries[ip] = kept
		}
	}
}
