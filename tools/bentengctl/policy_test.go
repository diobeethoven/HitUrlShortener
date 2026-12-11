package main

import (
	"net/netip"
	"strings"
	"testing"
)

func load(t *testing.T) *Site {
	t.Helper()
	s, err := Load("../../inventory/site.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// These invariants are written by hand on purpose: they must keep holding
// whatever is later added to the flows in site.json.
func TestSegmentationInvariants(t *testing.T) {
	s := load(t)
	ports := []Port{{22, "tcp"}, {80, "tcp"}, {443, "tcp"}, {5432, "tcp"}, {6443, "tcp"}, {8008, "tcp"}}

	for _, h := range s.Hosts {
		if !h.IP.IsValid() {
			continue
		}
		for _, p := range ports {
			for _, zone := range []string{"users", "branch", "wan", "dmz"} {
				if h.Group == "postgres" && s.Allowed(zone, h.IP, p) {
					t.Errorf("%s must never reach database %s:%d", zone, h.Name, p.Number)
				}
			}
			if p.Number == 22 {
				for _, zone := range []string{"users", "wan", "dmz", "app", "data", "branch"} {
					if zone != h.Network && s.Allowed(zone, h.IP, p) {
						t.Errorf("%s must not SSH to %s", zone, h.Name)
					}
				}
			}
			// The internet reaches nothing but the edge VIP.
			if s.Allowed("wan", h.IP, p) {
				t.Errorf("wan reaches %s:%d", h.Name, p.Number)
			}
		}
	}
	if !s.Allowed("app", netip.MustParseAddr("10.10.40.11"), Port{5432, "tcp"}) {
		t.Error("app must reach the database")
	}
	if !s.Allowed("wan", s.WAN.HQVIP, Port{443, "tcp"}) {
		t.Error("public service must be reachable")
	}
}

func TestValidateRejectsMistakes(t *testing.T) {
	for name, mutate := range map[string]func(*Site){
		"duplicate address": func(s *Site) { s.Hosts[4].IP = s.VIPs["edge"].IP },
		"outside subnet":    func(s *Site) { s.Hosts[3].IP = netip.MustParseAddr("10.9.9.9") },
		"overlap":           func(s *Site) { s.Networks[1].CIDR = netip.MustParsePrefix("10.10.0.0/16") },
		"unknown dest":      func(s *Site) { s.Flows[0].To = []string{"nowhere"} },
		"bad port":          func(s *Site) { s.Flows[0].Ports = []string{"ssh"} },
	} {
		s := load(t)
		mutate(s)
		if s.Validate() == nil {
			t.Errorf("%s: not detected", name)
		}
	}
}

func TestGeneratedFilesAreCurrent(t *testing.T) {
	t.Chdir("../..")
	if err := run([]string{"check"}); err != nil {
		t.Fatal(err)
	}
}

func TestFirewallHasDefaultDeny(t *testing.T) {
	for name, content := range load(t).Render() {
		if strings.HasSuffix(name, ".nft") && strings.Count(content, "policy drop;") != 2 {
			t.Errorf("%s: input and forward must default to drop", name)
		}
	}
}
