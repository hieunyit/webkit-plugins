#!/usr/bin/env python3
"""LAB: print the distro x proof matrix from docs/lab/results/*/proofs.jsonl (last record per id wins)."""
import json, os, sys
root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "docs", "lab", "results")
order = ["ubuntu-20.04", "ubuntu-22.04", "ubuntu-24.04", "debian-11", "debian-12", "rockylinux-8", "rockylinux-9"]
data = {}
for d in order:
    f = os.path.join(root, d, "proofs.jsonl")
    if not os.path.exists(f):
        continue
    recs = {}
    for l in open(f):
        r = json.loads(l)
        recs[r["id"]] = r
    data[d] = recs
ids = sorted({i for r in data.values() for i in r}, key=lambda x: (x != "E0", x))
print("| Proof | " + " | ".join(data) + " |")
print("|---|" + "---|" * len(data))
for i in ids:
    print("| %s | " % i + " | ".join(data[d].get(i, {}).get("status", "-") for d in data) + " |")
print()
for d in data:
    print("%s: %s" % (d, data[d]["E0"]["evidence"].split(";")[0]))
