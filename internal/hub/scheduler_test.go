package hub

import (
	"testing"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func TestTrafficQuotaShouldReset(t *testing.T) {
	ts := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 12, 0, 0, 0, time.UTC)
	}
	ptr := func(v time.Time) *time.Time { return &v }

	cases := []struct {
		name        string
		resetDay    int
		lastResetAt *time.Time
		now         time.Time
		want        bool
	}{
		{
			name:     "standard day matches",
			resetDay: 15,
			now:      ts(2026, time.March, 15),
			want:     true,
		},
		{
			name:     "standard day does not match",
			resetDay: 15,
			now:      ts(2026, time.March, 14),
			want:     false,
		},
		{
			name:     "day 31 matches 31-day month",
			resetDay: 31,
			now:      ts(2026, time.January, 31),
			want:     true,
		},
		{
			name:     "day 31 clamps to 30 in April",
			resetDay: 31,
			now:      ts(2026, time.April, 30),
			want:     true,
		},
		{
			name:     "day 31 clamps to 28 in non-leap Feb",
			resetDay: 31,
			now:      ts(2026, time.February, 28),
			want:     true,
		},
		{
			name:     "day 31 clamps to 29 in leap Feb",
			resetDay: 31,
			now:      ts(2028, time.February, 29),
			want:     true,
		},
		{
			name:     "day 31 does not trigger on Feb 28 in leap year",
			resetDay: 31,
			now:      ts(2028, time.February, 28),
			want:     false,
		},
		{
			name:        "already reset today skips",
			resetDay:    31,
			lastResetAt: ptr(ts(2026, time.April, 30)),
			now:         ts(2026, time.April, 30),
			want:        false,
		},
		{
			name:        "reset last month triggers this month",
			resetDay:    31,
			lastResetAt: ptr(ts(2026, time.March, 31)),
			now:         ts(2026, time.April, 30),
			want:        true,
		},
		{
			name:     "out of range resetDay ignored",
			resetDay: 32,
			now:      ts(2026, time.March, 31),
			want:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := &model.TrafficQuota{ResetDay: tc.resetDay, LastResetAt: tc.lastResetAt}
			if got := q.ShouldReset(tc.now, time.UTC); got != tc.want {
				t.Fatalf("ShouldReset(%d, %v, %v) = %v, want %v", tc.resetDay, tc.lastResetAt, tc.now, got, tc.want)
			}
		})
	}

	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	utcLate := time.Date(2026, time.March, 14, 16, 30, 0, 0, time.UTC) // 2026-03-15 00:30 +0800
	if !(&model.TrafficQuota{ResetDay: 15}).ShouldReset(utcLate, shanghai) {
		t.Fatalf("expected reset to trigger on local 2026-03-15 00:30 +0800")
	}
	if (&model.TrafficQuota{ResetDay: 15}).ShouldReset(utcLate, time.UTC) {
		t.Fatalf("expected reset NOT to trigger in UTC at 2026-03-14 16:30")
	}
}
