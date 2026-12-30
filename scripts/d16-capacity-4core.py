#!/usr/bin/env python3
"""D16 4-core dedicated capacity run.

Builds/starts a fresh crowsnest server pinned to CPU cores 0-3 with
GOMAXPROCS=4, pins tools/loadtest to cores 4-7 with GOMAXPROCS=4, and runs
each ingest protocol for a fixed duration while sampling server VmRSS and CPU.
Scratch PostgreSQL must be reachable via DATABASE_URL and its role must be able
to create databases. PostgreSQL itself is not CPU-pinned (caveat recorded).

Usage:
  DATABASE_URL=postgres://... CROWSNEST_BIN=/path/to/crowsnest \
  scripts/d16-capacity-4core.py [out.json]
"""
import http.cookiejar
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone

DATABASE_URL = os.environ.get("DATABASE_URL", "").strip()
BINARY = os.environ.get("CROWSNEST_BIN", "crowsnest")
if not DATABASE_URL:
    print("DATABASE_URL is required", file=sys.stderr)
    sys.exit(2)
out_path = sys.argv[1] if len(sys.argv) > 1 else ""
db_name = f"crowsnest_d16_4c_{os.getpid()}"
parts = urllib.parse.urlsplit(DATABASE_URL)
base = f"{parts.scheme}://{parts.netloc}"
query = f"?{parts.query}" if parts.query else ""
admin_url = f"{base}/postgres{query}"
db_url = f"{base}/{db_name}{query}"


def free_port():
    s = socket.socket()
    s.bind(("0.0.0.0", 0))
    p = s.getsockname()[1]
    s.close()
    return p


class Client:
    def __init__(self, api_base):
        self.api_base = api_base.rstrip("/")
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        self.csrf = ""

    def call(self, method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        headers = {"Content-Type": "application/json"} if body is not None else {}
        if self.csrf and method not in ("GET", "HEAD"):
            headers["X-Crowsnest-CSRF"] = self.csrf
        req = urllib.request.Request(self.api_base + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(req, timeout=30) as resp:
                raw = resp.read()
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raise RuntimeError(f"{method} {path} -> {e.code}: {e.read().decode()[:400]}") from None


def rss_kib(pid):
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1])
    except OSError:
        pass
    return 0


def cpu_ticks(pid):
    try:
        with open(f"/proc/{pid}/stat") as f:
            fields = f.read().split()
            return int(fields[13]) + int(fields[14])
    except (OSError, IndexError, ValueError):
        return 0


def main():
    work = tempfile.mkdtemp(prefix="cn-d16-4c-")
    proc = None
    db_created = False
    result = {
        "measured_at_utc": datetime.now(timezone.utc).isoformat(),
        "host": os.uname().nodename,
        "cpu_allocation": {
            "server": "taskset -c 0-3, GOMAXPROCS=4",
            "loadtest": "taskset -c 4-7, GOMAXPROCS=4",
            "postgres": "shared scratch PostgreSQL server, not CPU-pinned",
        },
        "protocols": [],
    }
    try:
        env_pg = os.environ.copy()
        env_pg["PGPASSWORD"] = urllib.parse.unquote(urllib.parse.urlsplit(DATABASE_URL).password or "")
        admin_cmd = [os.environ.get("PSQL", "psql"), admin_url, "-v", "ON_ERROR_STOP=1", "-c", f'CREATE DATABASE "{db_name}"']
        res = subprocess.run(admin_cmd, text=True, capture_output=True, env=env_pg)
        if res.returncode != 0:
            raise RuntimeError(res.stderr)
        db_created = True

        port = free_port()
        env = os.environ.copy()
        env.update({
            "DATABASE_URL": db_url,
            "CROWSNEST_SECRET_KEY": "d16-4core-secret-key-0123456789abcdef",
            "CROWSNEST_DATA_DIR": os.path.join(work, "data"),
            "CROWSNEST_ADDR": f"127.0.0.1:{port}",
            "CROWSNEST_ENV_FILE": os.path.join(work, "crowsnest.env"),
            "CROWSNEST_PUBLIC_URL": f"http://127.0.0.1:{port}",
            "GOMAXPROCS": "4",
        })
        os.makedirs(os.path.join(work, "data"), exist_ok=True)
        subprocess.run([BINARY, "migrate", "up"], env=env, check=True, capture_output=True, text=True)
        log_path = os.path.join(work, "serve.log")
        logf = open(log_path, "w")
        proc = subprocess.Popen(["taskset", "-c", "0-3", BINARY, "serve"], env=env, stdout=logf, stderr=subprocess.STDOUT)
        for _ in range(120):
            if proc.poll() is not None:
                raise RuntimeError("server exited: " + open(log_path).read()[-1500:])
            try:
                with urllib.request.urlopen(f"http://127.0.0.1:{port}/readyz", timeout=2) as r:
                    if r.status == 200:
                        break
            except Exception:
                time.sleep(0.25)
        else:
            raise RuntimeError("server not ready")

        client = Client(f"http://127.0.0.1:{port}/api/v1")
        client.call("POST", "/auth/setup", {"name": "Owner", "email": "owner@example.com", "password": "correct horse battery"})
        for c in client.jar:
            if c.name == "crowsnest_csrf":
                client.csrf = c.value
        for mod in ["traces", "logs", "issues", "analytics"]:
            client.call("PATCH", f"/project-modules/{mod}", {"enabled": True})
        keys = client.call("POST", "/ingest-keys", {"name": "d16-4c", "protocols": ["events", "webhook", "traces", "logs"], "rateLimitPerMin": 10000000})
        key = keys["secret"]
        errkey = client.call("POST", "/error-keys", {"rateLimitPerMin": 1000000})["key"]

        loadtest = os.path.join(work, "loadtest")
        subprocess.run(["go", "build", "-o", loadtest, "./tools/loadtest"], check=True)
        base_url = f"http://127.0.0.1:{port}"
        # Let the initial worker/scheduler startup work settle before timing.
        time.sleep(3)
        duration = "5s"
        cases = [
            ("errors", ["-protocol", "errors", "-key", errkey["publicKey"], "-dsn-project", str(errkey["dsnProjectId"])]),
            ("traces", ["-protocol", "traces", "-key", key]),
            ("logs", ["-protocol", "logs", "-key", key]),
            ("loki", ["-protocol", "loki", "-key", key]),
            ("events", ["-protocol", "http", "-key", key]),
        ]
        idle_rss = rss_kib(proc.pid)
        for role, extra in cases:
            # 1 s warm-up per protocol so connection pools and caches are warm.
            subprocess.run(
                ["taskset", "-c", "4-7", loadtest, "-url", base_url, "-concurrency", "4", "-duration", "1s", "-batch", "25", "-gzip"] + extra,
                text=True, capture_output=True, env=dict(os.environ, GOMAXPROCS="4"), check=False,
            )
            time.sleep(0.5)
            withstand = {"max_rss_kib": 0, "samples": 0}
            stop = threading.Event()

            def sampler():
                while not stop.is_set():
                    withstand["max_rss_kib"] = max(withstand["max_rss_kib"], rss_kib(proc.pid))
                    withstand["samples"] += 1
                    time.sleep(0.1)

            th = threading.Thread(target=sampler, daemon=True)
            th.start()
            t0_ticks = cpu_ticks(proc.pid)
            t0 = time.time()
            lcmd = ["taskset", "-c", "4-7", loadtest, "-url", base_url, "-concurrency", "4", "-duration", duration, "-batch", "25", "-gzip"] + extra
            lenv = os.environ.copy()
            lenv["GOMAXPROCS"] = "4"
            lres = subprocess.run(lcmd, text=True, capture_output=True, env=lenv)
            wall = time.time() - t0
            t1_ticks = cpu_ticks(proc.pid)
            stop.set()
            th.join(timeout=1)
            if lres.returncode != 0:
                raise RuntimeError(f"loadtest {role} failed: {lres.stderr}")
            line = lres.stdout.strip()
            fields = {}
            for m in re.finditer(r"(\w+)=([^\s]+)", line):
                fields[m.group(1)] = m.group(2)
            clk = os.sysconf("SC_CLK_TCK")
            cpu_pct = (t1_ticks - t0_ticks) / clk / wall * 100.0
            result["protocols"].append({
                "role": role,
                "command": "tools/loadtest " + " ".join(extra),
                "raw": line,
                "requests": int(fields.get("requests", 0)),
                "events": int(fields.get("events", 0)),
                "accepted": int(fields.get("accepted", 0)),
                "errors": int(fields.get("errors", 0)),
                "events_per_sec": float(fields.get("events_per_sec", 0)),
                "p50": fields.get("p50"),
                "p95": fields.get("p95"),
                "p99": fields.get("p99"),
                "server_cpu_percent_avg": round(cpu_pct, 1),
                "server_max_rss_kib": withstand["max_rss_kib"],
            })
        result["idle_rss_kib"] = idle_rss
        result["final_rss_kib"] = rss_kib(proc.pid)
        # After 5s settle, record spool/status counters.
        time.sleep(5)
        status_req = urllib.request.Request(f"{base_url}/api/v1/telemetry/status", headers={"Cookie": "; ".join(f"{c.name}={c.value}" for c in client.jar)})
        with urllib.request.urlopen(status_req, timeout=10) as r:
            status = json.loads(r.read())
        result["telemetry_status"] = {
            "store_backend": status.get("store", {}).get("backend"),
            "spool": status.get("spool"),
        }
    finally:
        if proc is not None:
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except Exception:
                proc.kill()
        if db_created:
            env_pg = os.environ.copy()
            env_pg["PGPASSWORD"] = urllib.parse.unquote(urllib.parse.urlsplit(DATABASE_URL).password or "")
            subprocess.run([os.environ.get("PSQL", "psql"), admin_url, "-c", f'DROP DATABASE IF EXISTS "{db_name}" WITH (FORCE)'], capture_output=True, env=env_pg)
        shutil.rmtree(work, ignore_errors=True)
    text = json.dumps(result, indent=2, sort_keys=True)
    if out_path:
        with open(out_path, "w") as f:
            f.write(text + "\n")
    print(text)


if __name__ == "__main__":
    main()
