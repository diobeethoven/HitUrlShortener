package main

import (
	"net/netip"
	"slices"
)

// Lab describes the namespaces and probes used by tests/network to check the
// generated firewall with real packets.
type Lab struct {
	Zones []LabZone `json:"zones"`
	Ports []Port    `json:"ports"`
	Cases []Case    `json:"cases"`
}

type LabZone struct {
	Name   string   `json:"name"`
	Iface  string   `json:"iface"`
	Router string   `json:"router"` // address/prefix on the router side
	Source string   `json:"source"` // address probes originate from
	Addrs  []string `json:"addrs"`  // addresses served inside the zone
}

type Case struct {
	Zone  string `json:"zone"`
	Dst   string `json:"dst"`
	Port  int    `json:"port"`
	Proto string `json:"proto"`
	Allow bool   `json:"allow"`
}

// Lab builds one probe for every (zone, destination, port) combination.
func (s *Site) Lab() Lab {
	var lab Lab
	ports := []Port{{22, "tcp"}, {3306, "tcp"}, {5432, "tcp"}}
	for _, f := range s.Flows {
		for _, x := range f.Ports {
			p, _ := parsePort(x)
			if !slices.Contains(ports, p) {
				ports = append(ports, p)
			}
		}
	}
	lab.Ports = ports

	served := map[string][]netip.Addr{}
	for _, h := range s.Hosts {
		if h.Network != "" {
			served[h.Network] = append(served[h.Network], h.IP)
		}
	}
	for _, v := range s.VIPs {
		served[v.Network] = append(served[v.Network], v.IP)
	}

	zone := func(name, iface string, router netip.Addr, bits int, source netip.Addr, addrs []netip.Addr) {
		slices.SortFunc(addrs, netip.Addr.Compare)
		z := LabZone{Name: name, Iface: iface, Router: netip.PrefixFrom(router, bits).String(), Source: source.String()}
		for _, a := range addrs {
			z.Addrs = append(z.Addrs, a.String())
		}
		lab.Zones = append(lab.Zones, z)
	}
	for _, n := range s.Networks {
		iface := n.Iface()
		if n.Site == "branch" {
			iface = "wg-s2s"
		}
		src := n.Addr(250)
		zone(n.Name, iface, n.Addr(1), n.CIDR.Bits(), src, append([]netip.Addr{src}, served[n.Name]...))
	}
	admin := Network{CIDR: s.Tunnels.Admin}
	zone("admin", "wg-admin", admin.Addr(1), s.Tunnels.Admin.Bits(), admin.Addr(2), []netip.Addr{admin.Addr(2)})
	zone("wan", "wan0", s.WAN.HQVIP, s.WAN.CIDR.Bits(), s.WAN.Gateway, []netip.Addr{s.WAN.Gateway})

	var dsts []netip.Addr
	owner := map[netip.Addr]string{s.WAN.HQVIP: "gateway"}
	for _, z := range lab.Zones {
		for _, x := range z.Addrs {
			if x == z.Source && z.Name != "wan" {
				continue
			}
			ip := netip.MustParseAddr(x)
			dsts = append(dsts, ip)
			owner[ip] = z.Name
		}
	}
	dsts = append(dsts, s.WAN.HQVIP)

	for _, z := range lab.Zones {
		for _, d := range dsts {
			// Same-network traffic is switched and never reaches the gateway.
			if owner[d] == z.Name {
				continue
			}
			for _, p := range ports {
				// Only 80/443 on the public VIP are forwarded; other ports hit
				// the gateway's own input chain, not the forwarding policy.
				if d == s.WAN.HQVIP && !(p.Proto == "tcp" && (p.Number == 80 || p.Number == 443)) {
					continue
				}
				lab.Cases = append(lab.Cases, Case{z.Name, d.String(), p.Number, p.Proto, s.Allowed(z.Name, d, p)})
			}
		}
	}
	return lab
}
