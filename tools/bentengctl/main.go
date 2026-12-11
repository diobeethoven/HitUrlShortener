// Command bentengctl validates the network inventory and renders every
// configuration that is derived from it.
//
//	bentengctl generate             write generated/
//	bentengctl check                fail if generated/ is out of date
//	bentengctl flow ZONE IP PORT    ask the policy, e.g. flow users 10.10.40.11 5432/tcp
//	bentengctl cases                print firewall test cases as JSON
package main

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const (
	inventoryPath = "inventory/site.json"
	outDir        = "generated"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bentengctl:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: bentengctl generate|check|flow|cases")
	}
	site, err := Load(inventoryPath)
	if err != nil {
		return err
	}
	switch args[0] {
	case "generate":
		for name, content := range site.Render() {
			path := filepath.Join(outDir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return err
			}
		}
		return nil
	case "check":
		var stale []string
		for name, content := range site.Render() {
			got, err := os.ReadFile(filepath.Join(outDir, name))
			if err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != content {
				stale = append(stale, name)
			}
		}
		if len(stale) > 0 {
			sort.Strings(stale)
			return fmt.Errorf("out of date, run `make generate`: %s", strings.Join(stale, ", "))
		}
		return nil
	case "flow":
		if len(args) != 4 {
			return errors.New("usage: bentengctl flow ZONE IP PORT/PROTO")
		}
		var zones []string
		for _, z := range site.Lab().Zones {
			zones = append(zones, z.Name)
		}
		if !slices.Contains(zones, args[1]) {
			return fmt.Errorf("unknown zone %q, one of %s", args[1], strings.Join(zones, ", "))
		}
		ip, err := netip.ParseAddr(args[2])
		if err != nil {
			return err
		}
		port, err := parsePort(args[3])
		if err != nil {
			return err
		}
		if site.Allowed(args[1], ip, port) {
			fmt.Println("ALLOW")
		} else {
			fmt.Println("DENY")
		}
		return nil
	case "cases":
		fmt.Print(marshal(site.Lab()))
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}
