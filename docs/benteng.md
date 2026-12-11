# Benteng

A small organisation's infrastructure, entirely as code: two sites, a redundant
firewall pair, segmented VLANs, VPN with BGP, a Kubernetes cluster, a
self-healing PostgreSQL cluster, monitoring, IDS/SIEM and signed deployments.
Klyro, the URL shortener in this repository, is the workload it serves.

## Architecture

```
                         WAN 192.168.100.0/24   (HQ virtual IP .10)
                   +--------------+--------------+----------------+
                   |              |                               |
Admin --WireGuard--> gw1 <-VRRP-> gw2                           brgw1
                   |   nftables, Suricata, FRR    <== WireGuard + BGP ==>
                   | 802.1Q trunk                                 |
   +--------+------+--+--------+---------+---------+       branch 10.20.10.0/24
 mgmt 10  app 20    dmz 30   data 40   secops 50  users 60      client1
 infra1   k3s x3    lb1 lb2  db1-db3   mon1 siem1
          worker x2 VIP .100 Patroni
```

Request path: client, gateway (DNAT), HAProxy pair (TLS, rate limit), Traefik,
Klyro (one pod per node), PostgreSQL primary.

Addresses, hosts and every allowed connection: [generated network reference](../generated/docs/network.md).

## One source of truth

[inventory/site.json](../inventory/site.json) describes networks, hosts and
allowed flows. Terraform reads it directly; `bentengctl` renders the rest.

```
inventory/site.json --+--> Terraform (VMs)
                      +--> bentengctl --> generated/firewall   nftables, HQ and branch
                                      --> generated/ansible    inventories
                                      --> generated/dns        Unbound zone
                                      --> generated/prometheus scrape targets
                                      --> generated/docs       network reference
```

After editing it:

```bash
make generate            # CI fails if generated/ is stale
make test                # segmentation invariants and inventory validation
make firewall-test       # real packets through the generated ruleset
go run ./tools/bentengctl flow users 10.10.40.11 5432/tcp   # DENY
```

## Try it on one machine

Needs Docker. Starts a load balancer, two Klyro instances, PostgreSQL,
Prometheus and Grafana, bound to 127.0.0.1.

```bash
make lab-up      # http://localhost:8080 (token: lab-token), :9090, :3000
make lab-test    # smoke test, instance failure, destroy-and-restore
make lab-down
```

## Segmented lab (16 GB laptop)

The VM profiles need a bigger machine. This lab runs the HQ network in
containers instead, using about 600 MB of RAM. The gateway container loads
`generated/firewall/hq.nft` unchanged, with the addresses from `site.json`.

```
browser -> internet (WAN) -> gateway (nftables, DNAT) -> edge HAProxy (DMZ)
        -> klyro1, klyro2 (APP) -> PostgreSQL (DATA)      Prometheus (SECOPS)
```

```bash
make segmented-up      # http://localhost:8090  (token: lab-token)
make segmented-test    # what must be reachable, and what must not
make segmented-down
```

Without `make`: `docker compose -f lab/segmented/compose.yml up -d --build`.

Try to break in from the users VLAN; this times out:

```bash
docker compose -f lab/segmented/compose.yml exec user nc -zv -w 2 10.10.40.11 5432
```

It does not cover VMs, VLAN tagging, VPN, BGP, redundancy or the SIEM.

## Deploy to Proxmox

### Requirements

| Item | Detail |
|---|---|
| Proxmox VE | RAM per profile is listed in the network reference: `lite` 15 GB (use a host with 24 GB or more), `full` 42 GB (64 GB host) |
| Control node | Linux, address 192.168.100.2 on the WAN bridge, with Terraform, Ansible and python3-cryptography |
| Bridges | `vmbr0` is the lab WAN, `vmbr1` is VLAN-aware and has no physical port |

On the Proxmox host (`/etc/network/interfaces`), with `eno1` replaced by your uplink:

```
auto vmbr0
iface vmbr0 inet static
    address 192.168.100.1/24
    bridge-ports none
    bridge-stp off
    post-up   echo 1 > /proc/sys/net/ipv4/ip_forward
    post-up   iptables -t nat -A POSTROUTING -s 192.168.100.0/24 -o eno1 -j MASQUERADE
    post-down iptables -t nat -D POSTROUTING -s 192.168.100.0/24 -o eno1 -j MASQUERADE

auto vmbr1
iface vmbr1 inet manual
    bridge-ports none
    bridge-vlan-aware yes
    bridge-vids 2-4094
```

### Steps

1. Push this repository to GitHub, then tag a release so the signed image exists:
   `git tag v2.0.0 && git push origin main v2.0.0`. Make the GHCR package public.
2. Secrets:
   ```bash
   cd infra/ansible
   ansible-galaxy collection install -r requirements.yml
   cp group_vars/all/vault.example.yml group_vars/all/vault.yml
   # replace every value, then:
   ansible-vault encrypt group_vars/all/vault.yml
   ```
3. VMs:
   ```bash
   export PROXMOX_VE_ENDPOINT=https://192.168.100.1:8006/
   export PROXMOX_VE_API_TOKEN='user@pve!name=secret'
   export TF_VAR_ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"
   make vms PROFILE=lite
   ```
4. Configuration: `make up PROFILE=lite`
5. Admin VPN on your laptop: address 10.99.0.2, peer `192.168.100.10:51820`,
   allowed IPs `10.10.0.0/16, 10.20.10.0/24`, DNS `10.10.10.10`.
6. Trust `infra/ansible/pki/ca.crt`, then open `https://go.benteng.internal`.

## Failure drills

| Drill | How | Expected |
|---|---|---|
| Gateway loss | stop `gw1` | `gw2` takes the virtual IPs and starts the tunnels in seconds; open connections drop |
| Load balancer loss | stop `lb1` | VIP moves to `lb2` |
| Node loss | stop `worker1` | HAProxy removes it, other pods serve |
| Primary database loss | stop `db1` | Patroni promotes a replica in about 30 s; the app reconnects by itself |
| Segmentation | from `client1`: `nc -zv 10.10.40.11 5432` | refused, `BENTENG-FWD-DROP` in the gateway log |
| Intrusion | `nmap -sS 192.168.100.10` from the control node | Suricata alert in Wazuh |
| Configuration drift | edit a file on a host, run `ansible-playbook ... --check --diff` | change is reported |
| Bad release | set a broken tag in `deploy/klyro` | rollout stops, old pods keep serving; `git revert` |

Redundancy drills need the `full` profile.

## Runbooks

**Restore the database.** Find the primary (`patronictl -c /etc/patroni/config.yml list`),
then on it run `benteng-restore` (latest) or `benteng-restore <snapshot-id>`.
List snapshots with `restic snapshots` using the settings in `/usr/local/bin/benteng-backup`.
Backups run every 15 minutes, so that is the worst-case data loss.

**Planned switchover.** `patronictl -c /etc/patroni/config.yml switchover`.

**Alert `BackupStale`.** `journalctl -u benteng-backup` on the primary, then check
that the `rest-server` container runs on `infra1`.

**Alert `PostgresPrimaryCount`.** Check etcd first:
`etcdctl --endpoints=http://10.10.40.11:2379 endpoint health --cluster`.

**Blocked traffic that should pass.** `journalctl -k | grep BENTENG`, then add a
flow to `site.json`, `make generate`, and rerun the gateway play.

## Decisions

| Decision | Why | Cost |
|---|---|---|
| Plain Debian routers (nftables, FRR) | Everything is text and testable | No web UI |
| Own generator, one JSON file | Firewall, DNS and monitoring cannot disagree; no dependencies | A little Go to maintain |
| Multi-host connection string instead of a database VIP | The driver finds the primary; one component less | Clients must support it |
| Klyro as a DaemonSet | Accurate per-node metrics without in-cluster discovery | Scales with nodes, not load |
| External HAProxy, Traefik on a NodePort | Edge stays in the DMZ, separate from the cluster | One extra hop |
| Pull-based GitOps | CI needs no access into the lab | Image tag is bumped by a commit |
| Ansible Vault | Built in | One shared password |

## Verification status

| Checked automatically | How |
|---|---|
| Application, PostgreSQL store | `go test` (CI runs it against a real database) |
| HQ firewall | 2738 probes across network namespaces |
| Local service tier, failover, restore | `tests/lab_test.sh` |
| Real services behind the generated firewall | `tests/segmented_test.sh` |
| Terraform, playbook syntax, rendered templates, alert rules, manifests | `scripts/validate.sh` |

**Not yet verified on real VMs:** Terraform apply, the playbooks, VRRP, WireGuard,
BGP, Patroni, the Wazuh install, Argo CD, Kyverno and the release workflow.
Expect to fix things on the first deployment. The branch firewall is syntax-reviewed
only, not packet-tested.

## Known limitations

- `infra1` (DNS and backups) and `mon1` are single points of failure, and backups
  live on the same hypervisor. Copy them off site.
- Traffic between hosts in one VLAN is not filtered.
- etcd, the Patroni API, Loki and the backup server use plain HTTP inside the lab.
  Restic encrypts the data, but credentials cross the network unencrypted.
- Gateway failover does not synchronise connection state (no conntrackd).
- Alertmanager has no receiver configured.
- The edge certificate lasts 90 days; rerun the load balancer play to renew.
- Pinned versions in `group_vars` and Compose files should be reviewed before use.
