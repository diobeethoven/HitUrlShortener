package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Site is the single source of truth, loaded from inventory/site.json.
// Terraform reads the same file directly.
type Site struct {
	Domain string `json:"domain"`
	WAN    struct {
		CIDR       netip.Prefix `json:"cidr"`
		Gateway    netip.Addr   `json:"gateway"`
		Controller netip.Addr   `json:"controller"`
		HQVIP      netip.Addr   `json:"hq_vip"`
	} `json:"wan"`
	Tunnels struct {
		Admin netip.Prefix `json:"admin"`
		S2S   netip.Prefix `json:"s2s"`
	} `json:"tunnels"`
	ASN      map[string]int `json:"asn"`
	Networks []Network      `json:"networks"`
	VIPs     map[string]VIP `json:"vips"`
	Hosts    []Host         `json:"hosts"`
	Flows    []Flow         `json:"flows"`
}

type Network struct {
	Name string       `json:"name"`
	Site string       `json:"site"`
	VLAN int          `json:"vlan"`
	CIDR netip.Prefix `json:"cidr"`
}

// Iface is the interface name facing this network on its gateway.
func (n Network) Iface() string {
	if n.Site == "branch" {
		return "lan0"
	}
	return "vlan" + strconv.Itoa(n.VLAN)
}

// Addr returns the address at the given host offset inside the network.
func (n Network) Addr(offset int) netip.Addr {
	a := n.CIDR.Masked().Addr()
	for range offset {
		a = a.Next()
	}
	return a
}

type VIP struct {
	Network string     `json:"network"`
	IP      netip.Addr `json:"ip"`
}

type Host struct {
	Name     string     `json:"name"`
	Group    string     `json:"group"`
	Site     string     `json:"site,omitempty"`
	Network  string     `json:"network,omitempty"`
	IP       netip.Addr `json:"ip,omitzero"`
	WANIP    netip.Addr `json:"wan_ip,omitzero"`
	Offset   int        `json:"offset,omitempty"`
	Cores    int        `json:"cores"`
	Memory   int        `json:"memory"`
	Disk     int        `json:"disk"`
	Profiles []string   `json:"profiles"`
}

type Flow struct {
	From  string   `json:"from"`
	To    []string `json:"to"`
	Ports []string `json:"ports"`
	Why   string   `json:"why"`
}

var profiles = []string{"lite", "full"}

// Load reads and validates the inventory.
func Load(path string) (*Site, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var s Site
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, s.Validate()
}

func (s *Site) network(name string) (Network, bool) {
	for _, n := range s.Networks {
		if n.Name == name {
			return n, true
		}
	}
	return Network{}, false
}

func (s *Site) host(name string) (Host, bool) {
	for _, h := range s.Hosts {
		if h.Name == name {
			return h, true
		}
	}
	return Host{}, false
}

func (s *Site) hqNetworks() []Network {
	var out []Network
	for _, n := range s.Networks {
		if n.Site == "hq" {
			out = append(out, n)
		}
	}
	return out
}

// Validate reports every problem at once.
func (s *Site) Validate() error {
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	prefixes := map[string]netip.Prefix{"wan": s.WAN.CIDR, "tunnel admin": s.Tunnels.Admin, "tunnel s2s": s.Tunnels.S2S}
	vlans := map[int]bool{}
	for _, n := range s.Networks {
		prefixes[n.Name] = n.CIDR
		if vlans[n.VLAN] {
			fail("network %s: VLAN %d used twice", n.Name, n.VLAN)
		}
		vlans[n.VLAN] = true
	}
	for a, p := range prefixes {
		for b, q := range prefixes {
			if a < b && p.Overlaps(q) {
				fail("%s (%s) overlaps %s (%s)", a, p, b, q)
			}
		}
	}

	used := map[netip.Addr]string{}
	claim := func(a netip.Addr, who string) {
		if prev, ok := used[a]; ok {
			fail("%s and %s both use %s", prev, who, a)
		}
		used[a] = who
	}
	claim(s.WAN.Gateway, "wan gateway")
	claim(s.WAN.Controller, "controller")
	claim(s.WAN.HQVIP, "wan vip")
	for name, v := range s.VIPs {
		n, ok := s.network(v.Network)
		if !ok || !n.CIDR.Contains(v.IP) {
			fail("vip %s: %s is not inside network %q", name, v.IP, v.Network)
		}
		claim(v.IP, "vip "+name)
	}
	names := map[string]bool{}
	for _, h := range s.Hosts {
		if names[h.Name] {
			fail("host %s defined twice", h.Name)
		}
		names[h.Name] = true
		for _, p := range h.Profiles {
			if !slices.Contains(profiles, p) {
				fail("host %s: unknown profile %q", h.Name, p)
			}
		}
		if h.Group == "gateway" {
			if !s.WAN.CIDR.Contains(h.WANIP) {
				fail("gateway %s: wan_ip %s outside %s", h.Name, h.WANIP, s.WAN.CIDR)
			}
			claim(h.WANIP, h.Name)
			continue
		}
		n, ok := s.network(h.Network)
		if !ok || !n.CIDR.Contains(h.IP) {
			fail("host %s: %s is not inside network %q", h.Name, h.IP, h.Network)
		}
		// .1 to .3 belong to the gateways.
		for o := 1; ok && o <= 3 && n.Site == "hq"; o++ {
			if h.IP == n.Addr(o) {
				fail("host %s: %s is reserved for gateways", h.Name, h.IP)
			}
		}
		claim(h.IP, h.Name)
	}
	for i, f := range s.Flows {
		if _, err := s.sources(f.From); err != nil {
			fail("flow %d: %w", i, err)
		}
		for _, to := range f.To {
			if _, err := s.destination(to); err != nil {
				fail("flow %d: %w", i, err)
			}
		}
		for _, p := range f.Ports {
			if _, err := parsePort(p); err != nil {
				fail("flow %d: %w", i, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Port is a destination port and protocol.
type Port struct {
	Number int    `json:"port"`
	Proto  string `json:"proto"`
}

func parsePort(s string) (Port, error) {
	num, proto, _ := strings.Cut(s, "/")
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || n > 65535 || (proto != "tcp" && proto != "udp") {
		return Port{}, fmt.Errorf("bad port %q, want e.g. 443/tcp", s)
	}
	return Port{n, proto}, nil
}

// source is where traffic enters the HQ gateway.
type source struct {
	zone  string
	iface string
	cidr  netip.Prefix // invalid for wan: any address
}

// sources expands a flow's "from" into ingress interfaces.
func (s *Site) sources(from string) ([]source, error) {
	switch from {
	case "wan":
		return []source{{zone: "wan", iface: "wan0"}}, nil
	case "admin":
		return []source{{"admin", "wg-admin", s.Tunnels.Admin}}, nil
	case "internal":
		var out []source
		for _, n := range s.hqNetworks() {
			out = append(out, source{n.Name, n.Iface(), n.CIDR})
		}
		return out, nil
	}
	n, ok := s.network(from)
	if !ok {
		return nil, fmt.Errorf("unknown source %q", from)
	}
	if n.Site == "branch" {
		return []source{{n.Name, "wg-s2s", n.CIDR}}, nil
	}
	return []source{{n.Name, n.Iface(), n.CIDR}}, nil
}

// destination is a set of prefixes, or the internet.
type destination struct {
	internet bool
	prefixes []netip.Prefix
}

func (s *Site) destination(to string) (destination, error) {
	if to == "wan" {
		return destination{internet: true}, nil
	}
	if to == "internal" {
		var d destination
		for _, n := range s.hqNetworks() {
			d.prefixes = append(d.prefixes, n.CIDR)
		}
		return d, nil
	}
	if n, ok := s.network(to); ok {
		return destination{prefixes: []netip.Prefix{n.CIDR}}, nil
	}
	if v, ok := s.VIPs[to]; ok {
		return destination{prefixes: []netip.Prefix{netip.PrefixFrom(v.IP, 32)}}, nil
	}
	if h, ok := s.host(to); ok && h.IP.IsValid() {
		return destination{prefixes: []netip.Prefix{netip.PrefixFrom(h.IP, 32)}}, nil
	}
	return destination{}, fmt.Errorf("unknown destination %q", to)
}

func (s *Site) isInternal(a netip.Addr) bool {
	if s.Tunnels.Admin.Contains(a) || s.Tunnels.S2S.Contains(a) {
		return true
	}
	for _, n := range s.Networks {
		if n.CIDR.Contains(a) {
			return true
		}
	}
	return false
}

// Allowed answers whether the HQ gateway forwards a new connection from a
// zone to an address. Traffic to the public VIP is judged after DNAT, as the
// kernel does. Anything not listed in flows is denied.
func (s *Site) Allowed(zone string, dst netip.Addr, p Port) bool {
	if dst == s.WAN.HQVIP {
		if zone != "wan" || p.Proto != "tcp" || (p.Number != 80 && p.Number != 443) {
			return false
		}
		dst = s.VIPs["edge"].IP
	}
	for _, f := range s.Flows {
		srcs, _ := s.sources(f.From)
		if !slices.ContainsFunc(srcs, func(x source) bool { return x.zone == zone }) {
			continue
		}
		if !slices.ContainsFunc(f.Ports, func(x string) bool { q, _ := parsePort(x); return q == p }) {
			continue
		}
		for _, to := range f.To {
			d, _ := s.destination(to)
			if d.internet && !s.isInternal(dst) {
				return true
			}
			if slices.ContainsFunc(d.prefixes, func(x netip.Prefix) bool { return x.Contains(dst) }) {
				return true
			}
		}
	}
	return false
}
