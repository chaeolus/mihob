package agent

import (
	"context"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ParseProcStatCPU parses the aggregate "cpu " line of Linux /proc/stat
// and returns (totalJiffies, idleJiffies, ok).
func ParseProcStatCPU(content string) (total, idle uint64, ok bool) {
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		var vals []uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return 0, 0, false
			}
			vals = append(vals, v)
			total += v
		}
		idle = vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait
		}
		return total, idle, total > 0
	}
	return 0, 0, false
}

// ParseProcMemInfo parses Linux /proc/meminfo and returns (usedBytes, totalBytes, ok).
func ParseProcMemInfo(content string) (used, total uint64, ok bool) {
	var memTotalKB, memAvailKB, memFreeKB, buffersKB, cachedKB uint64
	var hasAvail bool
	for line := range strings.SplitSeq(content, "\n") {
		key, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		val, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(key) {
		case "MemTotal":
			memTotalKB = val
		case "MemAvailable":
			memAvailKB = val
			hasAvail = true
		case "MemFree":
			memFreeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}
	if memTotalKB == 0 {
		return 0, 0, false
	}
	availKB := memAvailKB
	if !hasAvail {
		availKB = memFreeKB + buffersKB + cachedKB
	}
	if availKB > memTotalKB {
		availKB = memTotalKB
	}
	return (memTotalKB - availKB) * 1024, memTotalKB * 1024, true
}

// SysMetricsCollector samples host CPU utilization and memory usage on Linux.
type SysMetricsCollector struct {
	mu         sync.Mutex
	hasPrevCPU bool
	prevTotal  uint64
	prevIdle   uint64
	cpuPercent float64
	memUsed    uint64
	memTotal   uint64
}

func NewSysMetricsCollector() *SysMetricsCollector {
	return &SysMetricsCollector{}
}

func (c *SysMetricsCollector) Start(ctx context.Context) {
	if runtime.GOOS != "linux" {
		return
	}
	go c.runLoop(ctx)
}

func (c *SysMetricsCollector) runLoop(ctx context.Context) {
	c.sampleOnce()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.sampleOnce()
		}
	}
}

func (c *SysMetricsCollector) sampleOnce() {
	var (
		cpuPct    float64
		hasCPU    bool
		memUsed   uint64
		memTotal  uint64
		hasMem    bool
		prevTot   uint64
		prevIdle  uint64
		hasPrev   bool
		nextTot   uint64
		nextIdle  uint64
		validStat bool
	)

	if statBytes, err := os.ReadFile("/proc/stat"); err == nil {
		nextTot, nextIdle, validStat = ParseProcStatCPU(string(statBytes))
	}
	if memBytes, err := os.ReadFile("/proc/meminfo"); err == nil {
		memUsed, memTotal, hasMem = ParseProcMemInfo(string(memBytes))
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	prevTot = c.prevTotal
	prevIdle = c.prevIdle
	hasPrev = c.hasPrevCPU
	if validStat {
		if hasPrev && nextTot > prevTot {
			dTot := nextTot - prevTot
			dIdle := uint64(0)
			if nextIdle > prevIdle {
				dIdle = nextIdle - prevIdle
			}
			if dIdle > dTot {
				dIdle = dTot
			}
			pct := float64(dTot-dIdle) * 100.0 / float64(dTot)
			cpuPct = math.Round(pct*10) / 10
			hasCPU = true
		}
		c.prevTotal = nextTot
		c.prevIdle = nextIdle
		c.hasPrevCPU = true
	}
	if hasCPU {
		c.cpuPercent = cpuPct
	}
	if hasMem {
		c.memUsed = memUsed
		c.memTotal = memTotal
	}
}

func (c *SysMetricsCollector) Snapshot() (cpuPercent float64, memUsed, memTotal uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cpuPercent, c.memUsed, c.memTotal
}
