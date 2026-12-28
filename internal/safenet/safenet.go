package safenet

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

var extraDisallowedPrefixes = func() []netip.Prefix {
	cidrs := []string{
		"0.0.0.0/8",       // "This host on this network"
		"100.64.0.0/10",   // CGNAT / Tailscale / Alibaba Cloud metadata (100.100.100.200)
		"192.0.0.0/24",    // IETF Protocol Assignments
		"192.0.2.0/24",    // TEST-NET-1
		"198.18.0.0/15",   // Benchmarking
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"240.0.0.0/4",     // Reserved / Broadcast
		"64:ff9b::/96",    // IPv4/IPv6 NAT64 translation
		"2001:db8::/32",   // Documentation IPv6
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p)
		}
	}
	return out
}()

// IsDisallowedIP reports whether ip belongs to loopback, private, link-local,
// multicast, metadata, or other non-public ranges.
func IsDisallowedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range extraDisallowedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidateHTTPURL validates that rawURL is an http/https URL and, unless allowPrivate
// is true, rejects localhost, .local/.internal hostnames, and disallowed literal IPs.
func ValidateHTTPURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New("invalid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("only http and https URLs are allowed")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" {
		return nil, errors.New("URL host is required")
	}
	if allowPrivate {
		return u, nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("local or internal hostnames are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && IsDisallowedIP(ip) {
		return nil, errors.New("private or loopback IP addresses are not allowed")
	}
	return u, nil
}

// DialContext resolves host, verifies every returned IP is public (when allowPrivate is false),
// and dials resolved IPs in order with fallback across dual-stack addresses.
func NewDialContext(allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if allowPrivate {
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("failed to resolve host")
		}
		for _, ipAddr := range ips {
			if IsDisallowedIP(ipAddr.IP) {
				return nil, errors.New("resolved IP address is not allowed")
			}
		}
		var lastErr error
		for _, ipAddr := range ips {
			conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if dErr == nil {
				return conn, nil
			}
			lastErr = dErr
		}
		return nil, lastErr
	}
}

var (
	sharedSafeTransportOnce sync.Once
	sharedSafeTransport     *http.Transport
)

// SafeTransport returns a shared *http.Transport configured with SSRF-safe DNS/IP
// validation, dual-stack dial fallback, and connection pooling.
func SafeTransport() *http.Transport {
	sharedSafeTransportOnce.Do(func() {
		sharedSafeTransport = &http.Transport{
			Proxy:                 nil,
			DialContext:           NewDialContext(false),
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}
	})
	return sharedSafeTransport
}

// NewHTTPClient returns an *http.Client backed by SafeTransport with redirect validation.
func NewHTTPClient(timeout time.Duration, maxRedirects int) *http.Client {
	if maxRedirects <= 0 {
		maxRedirects = 5
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: SafeTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if _, err := ValidateHTTPURL(req.URL.String(), false); err != nil {
				return err
			}
			return nil
		},
	}
}
