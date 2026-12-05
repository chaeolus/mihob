package model

import "testing"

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
