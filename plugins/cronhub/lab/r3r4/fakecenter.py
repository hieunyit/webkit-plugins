#!/usr/bin/env python3
# LAB ONLY. A scripted stand-in for the CronHub machine routes, so the REAL webkit-runner binary can be driven end to
# end inside a systemd container (R3/R4 lab, docs/lab/r3r4-lab-2026-12-24.md). Python 3.6 compatible (Rocky 8).
#
# Control directory (CTL, default /run/lab-center):
#   queue/<n>.json      claim offers, popped in name order (fields beyond the envelope are copied into the reply)
#   cancel/<attempt>    the next check/renew of that attempt answers canceled / (renew) lease_lost
#   scripts/<version>   {"content": ..., "interpreter": ..., "sha256": optional override}
#   grants.json         Local sync grants (list), answered on every sync
# Output (OUT, default /results/center):
#   heartbeats.jsonl, results.jsonl, reports.jsonl, fetches.jsonl, requests.log
import base64, hashlib, json, os, ssl, subprocess, sys, tempfile, threading, time
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, HTTPServer
from socketserver import ThreadingMixIn

CTL = os.environ.get("CTL", "/run/lab-center")
OUT = os.environ.get("OUT", "/results/center")
LOCK = threading.RLock()
RENEWALS = {}
CA_PEM = sys.argv[3] if len(sys.argv) > 3 else ""

def now():
    return datetime.now(timezone.utc)

def iso(t):
    return t.strftime("%Y-%m-%dT%H:%M:%S.%fZ")

def append(name, obj):
    with LOCK:
        with open(os.path.join(OUT, name), "a") as f:
            f.write(json.dumps(obj, sort_keys=True) + "\n")

class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    timeout = 60

    def log_message(self, fmt, *args):
        with LOCK:
            with open(os.path.join(OUT, "requests.log"), "a") as f:
                f.write("%s %s\n" % (iso(now()), fmt % args))

    def send(self, code, body=None):
        data = b"" if body is None else json.dumps(body).encode()
        self.send_response(code)
        if body is not None:
            self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def renewal(self, body):
        # LAB (Phase 3 VM lab, credential renewal): sign the CSR with the lab CA (ca.key next to ca.pem), advance the generation.
        # The CN is the runner id of the CSR, as the real server issues it; the old pair stays valid (lab: no retirement).
        d = os.path.dirname(CA_PEM)
        with LOCK:
            RENEWALS["gen"] = RENEWALS.get("gen", 1) + 1
            gen = RENEWALS["gen"]
        with tempfile.TemporaryDirectory() as t:
            open(t + "/c.csr", "w").write(body["csr_pem"])
            open(t + "/c.ext", "w").write("extendedKeyUsage=clientAuth\n")
            r = subprocess.run(["openssl", "x509", "-req", "-in", t + "/c.csr", "-CA", CA_PEM, "-CAkey", d + "/ca.key", "-CAcreateserial",
                                "-CAserial", t + "/ca.srl", "-days", "2", "-extfile", t + "/c.ext", "-out", t + "/c.pem"],
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            if r.returncode != 0:
                return self.send(500, {"code": "sign_failed"})
            cert = open(t + "/c.pem").read()
        life = int(open(CTL + "/renew-life").read().strip()) if os.path.exists(CTL + "/renew-life") else 86400
        token = "wkmt_" + base64.urlsafe_b64encode(os.urandom(32)).decode().rstrip("=")
        append("renewals.jsonl", {"at": iso(now()), "generation": gen, "runner_id": body.get("runner_id"), "lifetime_seconds": life})
        return self.send(200, {"certificate_pem": cert, "token": token, "expires_at": iso(now() + timedelta(seconds=life)), "generation": gen,
                               "scope_id": os.environ.get("LAB_SCOPE", "22222222-2222-4222-8222-222222222222"), "env": os.environ.get("LAB_ENV", "lab")})

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(n) or b"{}")
        if self.path == "/api/v1/auth/machine-renewals":
            return self.renewal(body)
        parts = self.path.split("/")  # /api/v1/cronhub/runners/<id>/...
        if len(parts) < 7 or parts[1:5] != ["api", "v1", "cronhub", "runners"]:
            return self.send(404, {"code": "not_found"})
        rest = parts[6:]
        env = {k: body.get(k) for k in ("protocol_version", "runner_id", "scope_id", "environment")}
        if rest == ["heartbeat"]:
            append("heartbeats.jsonl", {"at": iso(now()), "ts": time.time(), "capabilities": body.get("capabilities"), "profile": body.get("profile"),
                                        "tasks": [t.get("task_id") for t in (body.get("tasks") or [])]})
            return self.send(204)
        if rest == ["claim"]:
            qdir = os.path.join(CTL, "queue")
            with LOCK:
                names = sorted(os.listdir(qdir)) if os.path.isdir(qdir) else []
                if not names:
                    return self.send(204)
                path = os.path.join(qdir, names[0])
                offer = json.load(open(path))
                os.remove(path)
            reply = dict(env)
            reply.update(offer)
            # Like the server: job_id and scheduled_for only for a runner advertising managed_script/1 or task_launcher/1.
            hbs = []
            hp = os.path.join(OUT, "heartbeats.jsonl")
            if os.path.exists(hp):
                with open(hp) as f:
                    hbs = [json.loads(l) for l in f if l.strip()]
            caps = (hbs[-1].get("capabilities") or []) if hbs else []
            if not ({"managed_script/1", "task_launcher/1"} & set(caps)):
                reply.pop("job_id", None)
                reply.pop("scheduled_for", None)
            reply["expires_at"] = iso(now() + timedelta(seconds=120))
            append("claims.jsonl", {"at": iso(now()), "ts": time.time(), "attempt_id": reply.get("attempt_id")})
            return self.send(200, reply)
        if rest == ["attempts", "check"]:
            out = []
            for a in body.get("attempts", []):
                cancel = os.path.exists(os.path.join(CTL, "cancel", a["attempt_id"]))
                out.append({"attempt_id": a["attempt_id"], "canceled": cancel, "expires_at": iso(now() + timedelta(seconds=120)), "ceiling_remaining_seconds": 21000})
            return self.send(200, {"protocol_version": 1, "attempts": out})
        if len(rest) == 3 and rest[0] == "attempts":
            attempt, op = rest[1], rest[2]
            cancel = os.path.exists(os.path.join(CTL, "cancel", attempt))
            if op in ("start", "check"):
                if op == "start":
                    append("starts.jsonl", {"at": iso(now()), "ts": time.time(), "attempt_id": attempt})
                return self.send(200, {"canceled": cancel, "expires_at": iso(now() + timedelta(seconds=120)), "ceiling_remaining_seconds": 21000})
            if op == "renew":
                if cancel:
                    # production answers an explicit cancel's renewal 409 lease_lost (check says canceled)
                    append("renews.jsonl", {"at": iso(now()), "attempt_id": attempt, "answer": "409 lease_lost"})
                    return self.send(409, {"code": "lease_lost"})
                return self.send(200, {"expires_at": iso(now() + timedelta(seconds=120)), "remaining_seconds": 120, "renewal_no": body.get("renewal_no")})
            if op == "result":
                body["at"] = iso(now())
                body["ts"] = time.time()  # lab/catalog latency marker (epoch seconds)
                append("results.jsonl", body)
                return self.send(204)
            if op == "log":
                return self.send(204)
        if len(rest) == 2 and rest[0] == "scripts":
            path = os.path.join(CTL, "scripts", rest[1])
            append("fetches.jsonl", {"at": iso(now()), "version": rest[1]})
            if not os.path.exists(path):
                return self.send(404, {"code": "not_found"})
            s = json.load(open(path))
            content = s["content"]
            digest = s.get("sha256") or hashlib.sha256(content.encode()).hexdigest()
            return self.send(200, {"protocol_version": 1, "script_version_id": rest[1], "sha256": digest, "interpreter": s["interpreter"],
                                   "size": len(content.encode()), "parameters": [], "content": content})
        if rest == ["local", "sync"]:
            append("syncs.jsonl", {"at": iso(now()), "holdings": body.get("holdings")})
            grants = []
            gpath = os.path.join(CTL, "grants.json")
            if os.path.exists(gpath):
                grants = json.load(open(gpath))
                for g in grants:
                    if g.get("state") in ("run", "pause", "hold"):
                        g.setdefault("effective_from", iso(now() - timedelta(minutes=10)))
                        g.setdefault("valid_for_seconds", 3600)
            return self.send(200, {"protocol_version": 1, "server_time": iso(now()), "grants": grants})
        if rest == ["local", "report"]:
            body["at"] = iso(now())
            body["ts"] = time.time()
            append("reports.jsonl", body)
            return self.send(200, {"status": "recorded"})
        return self.send(404, {"code": "not_found"})

class Server(ThreadingMixIn, HTTPServer):
    daemon_threads = True
    tls = None

    # The TLS handshake runs in the request thread (not in accept), so one slow client never blocks the others.
    def finish_request(self, request, client_address):
        request.settimeout(30)
        try:
            conn = self.tls.wrap_socket(request, server_side=True)
        except (ssl.SSLError, OSError):
            return
        self.RequestHandlerClass(conn, client_address, self)

def main():
    os.makedirs(OUT, exist_ok=True)
    for d in ("queue", "cancel", "scripts"):
        os.makedirs(os.path.join(CTL, d), exist_ok=True)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain(sys.argv[1], sys.argv[2])
    ctx.load_verify_locations(sys.argv[3])
    ctx.verify_mode = ssl.CERT_REQUIRED
    srv = Server(("127.0.0.1", 8443), Handler)
    srv.tls = ctx
    srv.serve_forever()

if __name__ == "__main__":
    main()
