package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/safenet"
)

const (
	maxProviderProxies      = 2000
	maxSubscriptionBytes    = 10 << 20 // 10 MiB
	defaultProviderUA       = "clash.meta"
	subscriptionHTTPTimeout = 20 * time.Second
)

// ParseMihomoProxies parses Mihomo proxy entries from either a full Mihomo YAML config (`proxies: [...]`),
// a YAML sequence of proxies, or a single proxy mapping. Non-Mihomo payloads fail with an explicit error.
func ParseMihomoProxies(raw string) ([]map[string]any, []model.RelayProxySummary, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, fmt.Errorf("mihomo YAML content is empty")
	}

	var doc any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, nil, fmt.Errorf("invalid Mihomo YAML: %w", err)
	}

	var rawItems []any
	switch v := doc.(type) {
	case map[string]any:
		if proxiesVal, hasProxies := v["proxies"]; hasProxies {
			list, ok := proxiesVal.([]any)
			if !ok {
				return nil, nil, fmt.Errorf("invalid Mihomo YAML: \"proxies\" must be a list")
			}
			rawItems = list
		} else if _, hasType := v["type"]; hasType {
			rawItems = []any{v}
		} else {
			return nil, nil, fmt.Errorf("invalid Mihomo YAML: missing \"proxies\" list")
		}
	case []any:
		rawItems = v
	default:
		return nil, nil, fmt.Errorf("invalid Mihomo YAML: expected mapping or list")
	}

	if len(rawItems) == 0 {
		return nil, nil, fmt.Errorf("no proxies found in Mihomo YAML")
	}
	if len(rawItems) > maxProviderProxies {
		return nil, nil, fmt.Errorf("proxy count (%d) exceeds limit (%d)", len(rawItems), maxProviderProxies)
	}

	proxies := make([]map[string]any, 0, len(rawItems))
	summaries := make([]model.RelayProxySummary, 0, len(rawItems))
	seenNames := make(map[string]bool, len(rawItems))

	for i, item := range rawItems {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("proxies[%d]: expected proxy mapping", i)
		}
		name := strings.TrimSpace(asScalarString(m["name"]))
		if name == "" {
			return nil, nil, fmt.Errorf("proxies[%d]: proxy \"name\" is required", i)
		}
		tp := strings.TrimSpace(asScalarString(m["type"]))
		if tp == "" {
			return nil, nil, fmt.Errorf("proxies[%d] (%s): proxy \"type\" is required", i, name)
		}
		if strings.EqualFold(tp, "mihob-node") {
			return nil, nil, fmt.Errorf("proxies[%d] (%s): mihob-node type is not allowed in upstream providers", i, name)
		}
		if seenNames[name] {
			continue
		}
		seenNames[name] = true

		cloned := deepCopyProxyMap(m)
		cloned["name"] = name
		cloned["type"] = tp

		server := strings.TrimSpace(asScalarString(cloned["server"]))
		port := asInt(cloned["port"])
		udp, _ := cloned["udp"].(bool)

		proxies = append(proxies, cloned)
		summaries = append(summaries, model.RelayProxySummary{
			Name:   name,
			Type:   tp,
			Server: server,
			Port:   port,
			UDP:    udp,
		})
	}

	if len(proxies) == 0 {
		return nil, nil, fmt.Errorf("no valid proxies found in Mihomo YAML")
	}
	return proxies, summaries, nil
}

// ParseSubscriptionUserinfo parses a Clash/Mihomo Subscription-Userinfo header.
func ParseSubscriptionUserinfo(header string) (upload, download, total int64, expireAt *time.Time, ok bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, 0, 0, nil, false
	}
	parts := strings.FieldsFunc(header, func(r rune) bool {
		return r == ';' || r == ',' || r == ' ' || r == '\t'
	})
	var matched bool
	for _, part := range parts {
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		valStr := strings.TrimSpace(v)
		if valStr == "" {
			continue
		}
		num, err := parseUserinfoInt64(valStr)
		if err != nil {
			continue
		}
		switch key {
		case "upload":
			upload = max(num, 0)
			matched = true
		case "download":
			download = max(num, 0)
			matched = true
		case "total":
			total = max(num, 0)
			matched = true
		case "expire":
			if num > 0 {
				t := time.Unix(num, 0).UTC()
				expireAt = &t
			}
			matched = true
		}
	}
	return upload, download, total, expireAt, matched
}

func parseUserinfoInt64(raw string) (int64, error) {
	if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, err
	}
	return int64(f), nil
}

func allowPrivateSubscription() bool {
	v := strings.TrimSpace(os.Getenv("MIHOB_ALLOW_PRIVATE_SUBSCRIPTION"))
	return strings.EqualFold(v, "true") || v == "1"
}

// ValidateSubscriptionURL checks that rawURL is a valid http/https URL with a safe host.
func ValidateSubscriptionURL(rawURL string) (*url.URL, error) {
	return safenet.ValidateHTTPURL(rawURL, allowPrivateSubscription())
}

// FetchMihomoSubscription downloads a Mihomo YAML subscription and returns the body and Subscription-Userinfo header.
func FetchMihomoSubscription(ctx context.Context, rawURL, userAgent string) (body string, userinfo string, err error) {
	allowPrivate := allowPrivateSubscription()
	u, err := safenet.ValidateHTTPURL(rawURL, allowPrivate)
	if err != nil {
		return "", "", err
	}
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		ua = defaultProviderUA
	}

	var client *http.Client
	if allowPrivate {
		client = &http.Client{
			Timeout: subscriptionHTTPTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
					return errors.New("unsupported redirect scheme")
				}
				return nil
			},
		}
	} else {
		client = safenet.NewHTTPClient(subscriptionHTTPTimeout, 5)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/yaml, text/yaml, text/plain, */*")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("fetch subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("subscription server returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("read subscription response: %w", err)
	}
	if len(data) > maxSubscriptionBytes {
		return "", "", fmt.Errorf("subscription payload exceeds 10 MiB limit")
	}

	return string(data), resp.Header.Get("Subscription-Userinfo"), nil
}

// MatchChainProxies selects upstream proxies from provider by explicit names and/or regex filter.
func MatchChainProxies(provider *model.RelayProvider, selectedNames []string, filterPattern string) ([]map[string]any, error) {
	if provider == nil {
		return nil, nil
	}
	return matchChainProxiesFromSlice(provider.ParsedProxyMaps(), selectedNames, filterPattern)
}

func matchChainProxiesFromSlice(all []map[string]any, selectedNames []string, filterPattern string) ([]map[string]any, error) {
	if len(all) == 0 {
		return nil, nil
	}

	byName := make(map[string]map[string]any, len(all))
	for _, p := range all {
		if name := strings.TrimSpace(asScalarString(p["name"])); name != "" {
			byName[name] = p
		}
	}

	cleanSelected := make([]string, 0, len(selectedNames))
	seenSel := make(map[string]bool, len(selectedNames))
	for _, n := range selectedNames {
		n = strings.TrimSpace(n)
		if n != "" && !seenSel[n] {
			seenSel[n] = true
			cleanSelected = append(cleanSelected, n)
		}
	}

	pattern := strings.TrimSpace(filterPattern)
	var re *regexp.Regexp
	if pattern != "" {
		compiled, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid chain filter regex: %w", err)
		}
		re = compiled
	}

	if len(cleanSelected) == 0 && re == nil {
		out := make([]map[string]any, 0, len(all))
		for _, p := range all {
			out = append(out, deepCopyProxyMap(p))
		}
		return out, nil
	}

	var matched []map[string]any
	added := make(map[string]bool)

	for _, name := range cleanSelected {
		if p, ok := byName[name]; ok && !added[name] {
			added[name] = true
			matched = append(matched, deepCopyProxyMap(p))
		}
	}

	if re != nil {
		for _, p := range all {
			name := strings.TrimSpace(asScalarString(p["name"]))
			if name == "" || added[name] {
				continue
			}
			if re.MatchString(name) {
				added[name] = true
				matched = append(matched, deepCopyProxyMap(p))
			}
		}
	}

	return matched, nil
}

func encodeProxyMapsJSON(proxies []map[string]any) (string, error) {
	b, err := json.Marshal(proxies)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func deepCopyProxyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCopyAny(v)
	}
	return out
}

func deepCopyAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return deepCopyProxyMap(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepCopyAny(item)
		}
		return out
	default:
		return x
	}
}

func asScalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func asInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}
