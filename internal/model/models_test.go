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
	expiredNode := &Node{Enabled: true, TrafficQuota: TrafficQuota{ExpireAt: &exp}}
	if expiredNode.IsActive(now) || expiredNode.IsNormal(now) {
		t.Fatalf("expired node must not be active or normal")
	}
	future := now.Add(48 * time.Hour)
	validNode := &Node{Enabled: true, TrafficQuota: TrafficQuota{ExpireAt: &future}}
	if !validNode.IsActive(now) || !validNode.IsNormal(now) {
		t.Fatalf("valid node should be active and normal")
	}
}
