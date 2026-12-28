package model

import (
	"testing"
)

func TestNodeOutboundConfigValidation(t *testing.T) {
	cfg := NodeOutboundConfig{
		Outbounds: []NodeOutbound{
			{
				Name:    "  warp-wg  ",
				Type:    "WIREGUARD",
				Enabled: true,
			},
			{
				Name:    "bad-socks",
				Type:    OutboundTypeSocks5,
				Enabled: true,
				Server:  "",
				Port:    1080,
			},
		},
		Routing: NodeOutboundRouting{Mode: OutboundRouteNone},
	}
	cfg.Normalize()
	if cfg.Outbounds[0].Name != "warp-wg" || cfg.Outbounds[0].Type != OutboundTypeWireGuard {
		t.Fatalf("expected trimmed name & lowercased type, got %+v", cfg.Outbounds[0])
	}
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected validation error for missing required outbound fields")
	}
}
