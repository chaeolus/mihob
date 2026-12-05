package agent

import (
	"slices"
	"testing"
)

func TestParseProcNetDevAndDetectDefault(t *testing.T) {
	procNetDev := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 123456    1000    0    0    0     0          0         0   123456    1000    0    0    0     0       0          0
  eth0: 10485760  5000    0    0    0     0          0         0  5242880    3000    0    0    0     0       0          0
docker0: 2048      10     0    0    0     0          0         0     1024      10    0    0    0     0       0          0
veth1a2: 1024       5     0    0    0     0          0         0      512       5    0    0    0     0       0          0
`
	stats := ParseProcNetDev(procNetDev)
	if _, hasLo := stats["lo"]; hasLo {
		t.Fatalf("expected lo to be skipped")
	}
	if got := stats["eth0"]; got != [2]uint64{10485760, 5242880} {
		t.Fatalf("unexpected eth0 stats: %+v", got)
	}

	selectable := FilterSelectableInterfaces(stats)
	if !slices.Equal(selectable, []string{"eth0"}) {
		t.Fatalf("expected selectable [eth0], got %v", selectable)
	}

	procRoute := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	010010AC	0003	0	0	100	00000000	0	0	0
eth0	000010AC	00000000	0001	0	0	100	0000FFFF	0	0	0
`
	if def := DetectDefaultInterface(procRoute); def != "eth0" {
		t.Fatalf("expected default interface eth0, got %q", def)
	}

	if picked := selectActiveInterface("", "eth0", stats); picked != "eth0" {
		t.Fatalf("expected eth0 selected, got %q", picked)
	}
	if picked := selectActiveInterface("docker0", "eth0", stats); picked != "docker0" {
		t.Fatalf("expected explicit docker0 selected, got %q", picked)
	}
}
