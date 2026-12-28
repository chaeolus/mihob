package model

import (
	"testing"
	"time"
)

func TestCompiledAccessPolicyParity(t *testing.T) {
	policy := AccessPolicy{
		NodeMode:         AccessModeRule,
		NodeMatch:        MatchModeAll,
		NodeTags:         []string{"hk", "vip"},
		NodeNameRegex:    "^HK-",
		ExcludeNodeIDs:   []int64{99},
		InboundMode:      AccessModeRule,
		InboundMatch:     MatchModeAny,
		InboundProtocols: []string{ProtoVLESS},
		InboundTags:      []string{"edge"},
		InboundNameRegex: "reality$",
	}
	policy.Normalize()
	compiled := policy.Compile()

	nodes := []*Node{
		{ID: 1, Name: "HK-01", Tags: []string{"HK"}},
		{ID: 2, Name: "JP-01", Tags: []string{"HK"}},
		{ID: 99, Name: "HK-99", Tags: []string{"HK"}},
	}
	inbounds := []*Inbound{
		{ID: 10, Name: "main", Protocol: ProtoVLESS, Tags: []string{}},
		{ID: 11, Name: "other", Protocol: ProtoTrojan, Tags: []string{"EDGE"}},
		{ID: 12, Name: "my-reality", Protocol: ProtoTrojan, Tags: []string{}},
		{ID: 13, Name: "blocked", Protocol: ProtoShadowsocks, Tags: []string{"direct"}},
	}

	for _, n := range nodes {
		if policy.MatchNode(n) != compiled.MatchNode(n) {
			t.Fatalf("MatchNode parity mismatch for node %+v", n)
		}
		for _, in := range inbounds {
			if policy.Allows(n, in) != compiled.Allows(n, in) {
				t.Fatalf("Allows parity mismatch for node=%d inbound=%d", n.ID, in.ID)
			}
		}
	}
	if !compiled.Allows(nodes[0], inbounds[0]) {
		t.Fatalf("expected HK-01 + vless allowed")
	}
	if compiled.Allows(nodes[2], inbounds[0]) {
		t.Fatalf("expected excluded node 99 denied")
	}
	if compiled.Allows(nodes[0], inbounds[3]) {
		t.Fatalf("expected unmatched shadowsocks inbound denied")
	}
}

func TestShouldResetMissedDayCatchUp(t *testing.T) {
	// Reset day 10; last reset was May 10; Hub missed June 10 and wakes up June 12 -> should reset!
	last := time.Date(2026, time.May, 10, 0, 1, 0, 0, time.UTC)
	q := &TrafficQuota{ResetDay: 10, LastResetAt: &last}
	if !q.ShouldReset(time.Date(2026, time.June, 12, 9, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected TrafficQuota.ShouldReset to catch up missed June 10 reset")
	}
	// Already reset on June 10 -> June 12 must not reset again.
	lastJune := time.Date(2026, time.June, 10, 0, 1, 0, 0, time.UTC)
	q.LastResetAt = &lastJune
	if q.ShouldReset(time.Date(2026, time.June, 12, 9, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected no duplicate reset on June 12")
	}

	u := &User{
		TrafficResetCycle: UserResetCycleMonthly,
		TrafficResetDay:   10,
		LastResetAt:       &last,
	}
	if !u.ShouldResetTraffic(time.Date(2026, time.June, 12, 9, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected User.ShouldResetTraffic to catch up missed June 10 reset")
	}
	u.LastResetAt = &lastJune
	if u.ShouldResetTraffic(time.Date(2026, time.June, 12, 9, 0, 0, 0, time.UTC), time.UTC) {
		t.Fatalf("expected no duplicate user reset on June 12")
	}
}
