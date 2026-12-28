package agent

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ParseProcNetDev parses Linux /proc/net/dev content and returns map[iface][rxBytes, txBytes], skipping loopback ("lo").
func ParseProcNetDev(content string) map[string][2]uint64 {
	out := make(map[string][2]uint64)
	for line := range strings.SplitSeq(content, "\n") {
		before, after, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		iface := strings.TrimSpace(before)
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(after)
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out[iface] = [2]uint64{rx, tx}
	}
	return out
}

// DetectDefaultInterface parses Linux /proc/net/route content and returns the interface with default route (Destination == 00000000).
func DetectDefaultInterface(routeContent string) string {
	lines := strings.Split(routeContent, "\n")
	for _, line := range lines[min(1, len(lines)):] {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "00000000" && fields[0] != "" && fields[0] != "lo" {
			return fields[0]
		}
	}
	return ""
}

func isVirtualInterfaceName(name string) bool {
	return name == "lo" ||
		strings.HasPrefix(name, "veth") ||
		strings.HasPrefix(name, "docker") ||
		strings.HasPrefix(name, "br-") ||
		strings.HasPrefix(name, "virbr") ||
		strings.HasPrefix(name, "tun") ||
		strings.HasPrefix(name, "tap")
}

// FilterSelectableInterfaces returns sorted interface names suitable for UI selection.
func FilterSelectableInterfaces(stats map[string][2]uint64) []string {
	if len(stats) == 0 {
		return nil
	}
	primary := make([]string, 0, len(stats))
	fallback := make([]string, 0, len(stats))
	for name := range stats {
		if name == "lo" {
			continue
		}
		fallback = append(fallback, name)
		if !isVirtualInterfaceName(name) {
			primary = append(primary, name)
		}
	}
	if len(primary) > 0 {
		sort.Strings(primary)
		return primary
	}
	sort.Strings(fallback)
	return fallback
}

func selectActiveInterface(configured, defaultRoute string, stats map[string][2]uint64) string {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		if _, ok := stats[configured]; ok {
			return configured
		}
	}
	if defaultRoute != "" {
		if _, ok := stats[defaultRoute]; ok {
			return defaultRoute
		}
	}
	candidates := FilterSelectableInterfaces(stats)
	if len(candidates) == 0 {
		return ""
	}
	best := candidates[0]
	var bestBytes uint64
	for _, name := range candidates {
		st := stats[name]
		total := st[0] + st[1]
		if total > bestBytes {
			bestBytes = total
			best = name
		}
	}
	return best
}

type NICCollector struct {
	mu               sync.Mutex
	targetIface      string
	activeIface      string
	available        []string
	cachedDefault    string
	lastRouteRefresh time.Time
	prevIface        string
	prevRx           uint64
	prevTx           uint64
	prevTime         time.Time
	initialized      bool
	pendingUp        int64
	pendingDown      int64
	upRate           int64
	downRate         int64
	nicAvailable     bool
	started          bool
	doneCh           chan struct{}
}

func NewNICCollector() *NICCollector {
	return &NICCollector{
		doneCh: make(chan struct{}),
	}
}

func (n *NICCollector) Wait() {
	n.mu.Lock()
	started := n.started
	n.mu.Unlock()
	if started {
		<-n.doneCh
	}
}

func (n *NICCollector) SetTargetInterface(name string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.targetIface = strings.TrimSpace(name)
}

func (n *NICCollector) Start(ctx context.Context) {
	if runtime.GOOS != "linux" {
		return
	}
	n.mu.Lock()
	n.started = true
	n.mu.Unlock()
	go n.runLoop(ctx)
}

func (n *NICCollector) runLoop(ctx context.Context) {
	defer close(n.doneCh)
	n.sampleOnce(time.Now())
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			n.sampleOnce(now)
		}
	}
}

func (n *NICCollector) sampleOnce(now time.Time) {
	devBytes, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return
	}
	stats := ParseProcNetDev(string(devBytes))

	n.mu.Lock()
	needRefresh := n.lastRouteRefresh.IsZero() || now.Sub(n.lastRouteRefresh) >= 30*time.Second
	if n.targetIface != "" {
		if _, ok := stats[n.targetIface]; !ok {
			needRefresh = true
		}
	} else if n.activeIface == "" {
		needRefresh = true
	} else if _, ok := stats[n.activeIface]; !ok {
		needRefresh = true
	}
	defaultRoute := n.cachedDefault
	available := n.available
	n.mu.Unlock()

	if needRefresh {
		routeBytes, _ := os.ReadFile("/proc/net/route")
		defaultRoute = DetectDefaultInterface(string(routeBytes))
		available = FilterSelectableInterfaces(stats)
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	if needRefresh {
		n.cachedDefault = defaultRoute
		n.available = available
		n.lastRouteRefresh = now
	}
	iface := selectActiveInterface(n.targetIface, defaultRoute, stats)
	if iface == "" {
		n.activeIface = ""
		n.nicAvailable = false
		n.initialized = false
		n.upRate = 0
		n.downRate = 0
		return
	}
	cur := stats[iface]
	rx, tx := cur[0], cur[1]

	var dUp, dDown int64
	var upRate, downRate int64
	if n.initialized && n.prevIface == iface && rx >= n.prevRx && tx >= n.prevTx {
		dDown = int64(rx - n.prevRx)
		dUp = int64(tx - n.prevTx)
		elapsed := now.Sub(n.prevTime).Seconds()
		if elapsed > 0.05 {
			upRate = int64(float64(dUp) / elapsed)
			downRate = int64(float64(dDown) / elapsed)
		}
		n.pendingUp += dUp
		n.pendingDown += dDown
	}
	n.activeIface = iface
	n.nicAvailable = true
	n.prevIface = iface
	n.prevRx = rx
	n.prevTx = tx
	n.prevTime = now
	n.initialized = true
	n.upRate = upRate
	n.downRate = downRate
}

func (n *NICCollector) SnapshotLive() (nicName string, available []string, upRate, downRate int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.available) > 0 {
		available = make([]string, len(n.available))
		copy(available, n.available)
	}
	return n.activeIface, available, n.upRate, n.downRate
}

func (n *NICCollector) Drain() (up, down int64, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.nicAvailable {
		return 0, 0, false
	}
	up = n.pendingUp
	down = n.pendingDown
	n.pendingUp = 0
	n.pendingDown = 0
	return up, down, true
}

func (n *NICCollector) Restore(up, down int64) {
	if up <= 0 && down <= 0 {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pendingUp += up
	n.pendingDown += down
}
