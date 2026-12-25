package agent

import "testing"

func TestParseProcStatCPU(t *testing.T) {
	sample := `cpu  10132153 290696 3084719 46828483 16683 0 25195 0 0 0
cpu0 1393280 32966 572056 13343292 6130 0 17875 0 0 0
`
	total, idle, ok := ParseProcStatCPU(sample)
	if !ok {
		t.Fatal("expected ParseProcStatCPU to succeed")
	}
	wantTotal := uint64(10132153 + 290696 + 3084719 + 46828483 + 16683 + 0 + 25195)
	wantIdle := uint64(46828483 + 16683)
	if total != wantTotal || idle != wantIdle {
		t.Fatalf("got total=%d idle=%d, want total=%d idle=%d", total, idle, wantTotal, wantIdle)
	}
	if _, _, ok := ParseProcStatCPU("intr 1234\n"); ok {
		t.Fatal("expected ParseProcStatCPU to fail when cpu line is absent")
	}
}

func TestParseProcMemInfo(t *testing.T) {
	sample := `MemTotal:        4000000 kB
MemFree:          500000 kB
MemAvailable:    2500000 kB
Buffers:          100000 kB
Cached:           900000 kB
`
	used, total, ok := ParseProcMemInfo(sample)
	if !ok {
		t.Fatal("expected ParseProcMemInfo to succeed")
	}
	if total != 4000000*1024 || used != 1500000*1024 {
		t.Fatalf("got used=%d total=%d, want used=%d total=%d", used, total, 1500000*1024, 4000000*1024)
	}

	fallback := `MemTotal:        2000000 kB
MemFree:          400000 kB
Buffers:          100000 kB
Cached:           500000 kB
`
	used, total, ok = ParseProcMemInfo(fallback)
	if !ok {
		t.Fatal("expected fallback ParseProcMemInfo to succeed")
	}
	if total != 2000000*1024 || used != 1000000*1024 {
		t.Fatalf("fallback got used=%d total=%d", used, total)
	}
}
