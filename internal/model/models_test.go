package model

import (
	"testing"
	"time"
)

func TestNormalizeTrafficBillingMode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", TrafficBillingBidirectional},
		{"bidirectional", TrafficBillingBidirectional},
		{"unidirectional", TrafficBillingOutbound},
		{"outbound", TrafficBillingOutbound},
		{"INBOUND", TrafficBillingInbound},
		{"max", TrafficBillingMax},
		{"unknown", TrafficBillingBidirectional},
	}
	for _, tc := range cases {
		if got := NormalizeTrafficBillingMode(tc.in); got != tc.want {
			t.Fatalf("NormalizeTrafficBillingMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestComputeNICAndMihomoDelta(t *testing.T) {
	nicCases := []struct {
		mode     string
		up, down int64
		wantUsed int64
	}{
		{TrafficBillingBidirectional, 300, 700, 1000},
		{TrafficBillingOutbound, 300, 700, 300},
		{TrafficBillingUnidirectional, 300, 700, 300},
		{TrafficBillingInbound, 300, 700, 700},
		{TrafficBillingMax, 300, 700, 700},
		{TrafficBillingMax, 900, 200, 900},
	}
	for _, tc := range nicCases {
		q := &TrafficQuota{TrafficBillingMode: tc.mode}
		outUp, outDown, used := q.ComputeNICDelta(tc.up, tc.down)
		if outUp != tc.up || outDown != tc.down || used != tc.wantUsed {
			t.Fatalf("NIC mode=%s: got (%d,%d,%d), want (%d,%d,%d)", tc.mode, outUp, outDown, used, tc.up, tc.down, tc.wantUsed)
		}
	}

	bi := &TrafficQuota{TrafficBillingMode: TrafficBillingBidirectional}
	if u, d, used := bi.ComputeMihomoDelta(100, 400); u != 500 || d != 500 || used != 1000 {
		t.Fatalf("Mihomo bidirectional got (%d,%d,%d)", u, d, used)
	}
	uni := &TrafficQuota{TrafficBillingMode: TrafficBillingOutbound}
	if u, d, used := uni.ComputeMihomoDelta(100, 400); u != 100 || d != 400 || used != 500 {
		t.Fatalf("Mihomo outbound got (%d,%d,%d)", u, d, used)
	}
}

func TestAdvanceExpireAtAndNodeActive(t *testing.T) {
	// Month-end clamp: Jan 31 + 1 month -> Feb 28 (non-leap year 2025)
	exp := time.Date(2025, 1, 31, 23, 59, 59, 0, time.UTC)
	now := time.Date(2025, 2, 1, 0, 0, 10, 0, time.UTC)
	q := &TrafficQuota{
		ExpireAt:     &exp,
		BillingCycle: "monthly",
		AutoRenew:    true,
	}
	next, ok := q.AdvanceExpireAt(now, time.UTC)
	if !ok {
		t.Fatalf("expected AdvanceExpireAt to succeed")
	}
	if next.Year() != 2025 || next.Month() != time.February || next.Day() != 28 {
		t.Fatalf("unexpected clamped date: %s", next.Format(time.RFC3339))
	}

	// Non-recurring cycle cannot auto-renew
	qOne := &TrafficQuota{ExpireAt: &exp, BillingCycle: "onetime", AutoRenew: true}
	if _, ok := qOne.AdvanceExpireAt(now, time.UTC); ok {
		t.Fatalf("onetime cycle should not auto-renew")
	}

	// Node IsActive / IsNormal checks expiration
	expiredNode := &Node{Enabled: true, ExpireAt: &exp}
	if expiredNode.IsActive(now) || expiredNode.IsNormal(now) {
		t.Fatalf("expired node must not be active or normal")
	}
	future := now.Add(48 * time.Hour)
	validNode := &Node{Enabled: true, ExpireAt: &future}
	if !validNode.IsActive(now) || !validNode.IsNormal(now) {
		t.Fatalf("valid node should be active and normal")
	}
}

func TestUserShouldResetTrafficAndDisplayName(t *testing.T) {
	u := &User{Username: "u_1234abcd", Remark: "  张三  "}
	if got := u.DisplayName(); got != "张三" {
		t.Fatalf("DisplayName() = %q, want 张三", got)
	}
	uNoRemark := &User{Username: "u_1234abcd"}
	if got := uNoRemark.DisplayName(); got != "u_1234abcd" {
		t.Fatalf("DisplayName() fallback = %q, want u_1234abcd", got)
	}

	// Monthly with day 31 clamped to Feb 28 (2025)
	monthly := &User{TrafficResetCycle: UserResetCycleMonthly, TrafficResetDay: 31}
	feb28 := time.Date(2025, 2, 28, 10, 0, 0, 0, time.UTC)
	if !monthly.ShouldResetTraffic(feb28, time.UTC) {
		t.Fatalf("expected monthly reset on Feb 28 for reset_day=31")
	}
	// Same-day dedupe via LastResetAt
	lastSameDay := time.Date(2025, 2, 28, 0, 5, 0, 0, time.UTC)
	monthly.LastResetAt = &lastSameDay
	if monthly.ShouldResetTraffic(feb28, time.UTC) {
		t.Fatalf("should not reset twice on the same day")
	}

	// Quarterly: Jan, Apr, Jul, Oct
	quarterly := &User{TrafficResetCycle: UserResetCycleQuarterly, TrafficResetDay: 1}
	if !quarterly.ShouldResetTraffic(time.Date(2025, 4, 1, 8, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected quarterly reset on Apr 1")
	}
	if quarterly.ShouldResetTraffic(time.Date(2025, 5, 1, 8, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("quarterly must not reset in May")
	}

	// Semiannual: Jan, Jul
	semi := &User{TrafficResetCycle: UserResetCycleSemiannual, TrafficResetDay: 15}
	if !semi.ShouldResetTraffic(time.Date(2025, 7, 15, 8, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected semiannual reset on Jul 15")
	}
	if semi.ShouldResetTraffic(time.Date(2025, 4, 15, 8, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("semiannual must not reset in Apr")
	}

	// Yearly: Jan only
	yearly := &User{TrafficResetCycle: UserResetCycleYearly, TrafficResetDay: 1}
	if !yearly.ShouldResetTraffic(time.Date(2025, 1, 1, 0, 1, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected yearly reset on Jan 1")
	}
	if yearly.ShouldResetTraffic(time.Date(2025, 7, 1, 0, 1, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("yearly must not reset in Jul")
	}
}
