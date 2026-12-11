#!/bin/sh
# Make this container look like the HQ gateway, then load the generated firewall.
set -eu
# Docker names interfaces eth0..N in no fixed order: rename them by address.
rename() { # rename ADDRESS NAME
  dev=$(ip -o -4 addr show | awk -v a="$1" 'index($4, a "/") == 1 { print $2 }')
  [ -n "$dev" ] || { echo "no interface has $1" >&2; exit 1; }
  ip link set "$dev" down
  ip link set "$dev" name "$2"
  ip link set "$2" up
}
rename 192.168.100.10 wan0
rename 10.10.30.1 vlan30
rename 10.10.20.1 vlan20
rename 10.10.40.1 vlan40
rename 10.10.50.1 vlan50
rename 10.10.60.1 vlan60
ip route replace default via 192.168.100.1 dev wan0
nft -f /etc/benteng/hq.nft
touch /tmp/ready
echo "gateway ready"
exec sleep infinity
