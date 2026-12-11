#!/usr/bin/env python3
"""Check the generated HQ firewall with real packets.

Each zone is a network namespace connected to this (router) namespace by a veth
pair named like the real interface. Every case from `bentengctl cases` is then
probed and compared with what the policy model expects.
Needs root in a disposable container: it changes interfaces and nftables.
"""
import json
import selectors
import socket
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor

TIMEOUT = 0.7


def sh(cmd):
    subprocess.run(cmd, shell=True, check=True)


def serve(addrs, ports):
    sel = selectors.DefaultSelector()
    for addr in addrs:
        for p in ports:
            kind = socket.SOCK_STREAM if p["proto"] == "tcp" else socket.SOCK_DGRAM
            s = socket.socket(socket.AF_INET, kind)
            s.bind((addr, p["port"]))
            if p["proto"] == "tcp":
                s.listen(1024)
            s.setblocking(False)
            sel.register(s, selectors.EVENT_READ, p["proto"])
    print("ready", flush=True)
    while True:
        for key, _ in sel.select():
            if key.data == "tcp":
                key.fileobj.accept()[0].close()
            else:
                data, peer = key.fileobj.recvfrom(64)
                key.fileobj.sendto(data, peer)


def probe(source, case):
    kind = socket.SOCK_STREAM if case["proto"] == "tcp" else socket.SOCK_DGRAM
    with socket.socket(socket.AF_INET, kind) as s:
        s.settimeout(TIMEOUT)
        try:
            s.bind((source, 0))
            s.connect((case["dst"], case["port"]))
            if case["proto"] == "udp":
                s.send(b"x")
                s.recv(64)
            return True
        except OSError:
            return False


def probe_all(source):
    cases = json.load(sys.stdin)
    with ThreadPoolExecutor(64) as pool:
        got = list(pool.map(lambda c: probe(source, c), cases))
    json.dump(got, sys.stdout)


def main(lab_file, ruleset):
    with open(lab_file) as f:
        lab = json.load(f)
    with open("/proc/sys/net/ipv4/ip_forward") as f:
        if f.read().strip() != "1":
            sys.exit("run with: docker run --sysctl net.ipv4.ip_forward=1")
    servers = []
    for z in lab["zones"]:
        ns, iface = z["name"], z["iface"]
        router, bits = z["router"].split("/")
        sh(f"ip netns add {ns}")
        sh(f"ip link add {iface} type veth peer name eth0 netns {ns}")
        sh(f"ip addr add {router}/{bits} dev {iface} && ip link set {iface} up")
        sh(f"ip -n {ns} link set lo up && ip -n {ns} link set eth0 up")
        for a in z["addrs"]:
            sh(f"ip -n {ns} addr add {a}/{bits} dev eth0")
        sh(f"ip -n {ns} route add default via {router}")
        p = subprocess.Popen(
            ["ip", "netns", "exec", ns, "python3", __file__, "serve",
             json.dumps(z["addrs"]), json.dumps(lab["ports"])],
            stdout=subprocess.PIPE, text=True)
        assert p.stdout.readline().strip() == "ready", f"listener in {ns} failed"
        servers.append(p)

    sh(f"nft -f {ruleset}")
    time.sleep(0.5)

    failures = total = allowed = 0
    for z in lab["zones"]:
        cases = [c for c in lab["cases"] if c["zone"] == z["name"]]
        out = subprocess.run(
            ["ip", "netns", "exec", z["name"], "python3", __file__, "probe", z["source"]],
            input=json.dumps(cases), capture_output=True, text=True, check=True).stdout
        for case, got in zip(cases, json.loads(out), strict=True):
            total += 1
            allowed += got
            if got != case["allow"]:
                failures += 1
                print(f"FAIL {case['zone']} -> {case['dst']}:{case['port']}/{case['proto']} "
                      f"expected {'ALLOW' if case['allow'] else 'DENY'}")

    for p in servers:
        p.kill()
    print(f"{total} probes, {allowed} allowed, {total - allowed} blocked, {failures} mismatches")
    return 1 if failures or not allowed else 0


if __name__ == "__main__":
    if sys.argv[1] == "serve":
        serve(json.loads(sys.argv[2]), json.loads(sys.argv[3]))
    elif sys.argv[1] == "probe":
        probe_all(sys.argv[2])
    else:
        sys.exit(main(sys.argv[1], sys.argv[2]))
