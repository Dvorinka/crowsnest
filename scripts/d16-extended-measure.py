#!/usr/bin/env python3
"""D16 extended local measurements.

Seeds a 31-host / 5-domain / 31-monitor fixture via the HTTP API against a
fresh scratch PostgreSQL database, times the Hosts, host detail, home health
and Overview API call set, then writes simulated 7-day telemetry backdated
one day at a time (PostgreSQL rows through SQL; metric samples through the
real OTLP metrics endpoint) and records per-day database and TSDB disk growth.

Usage:
  DATABASE_URL=postgres://user:pass@127.0.0.1:5432/postgres?sslmode=disable \
  CROWSNEST_BIN=/path/to/crowsnest PSQL=psql \
  scripts/d16-extended-measure.py [out.json]

Note: PostgreSQL rows are inserted with SQL to backdate them; metric samples
are sent through POST /otlp/v1/metrics. Both are simulated fixtures, not live
scrapes. The host fixture is created through the API.
"""
import http.cookiejar
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone

DATABASE_URL = os.environ.get("DATABASE_URL", "").strip()
BINARY = os.environ.get("CROWSNEST_BIN", "crowsnest")
PSQL = os.environ.get("PSQL", "psql")
if not DATABASE_URL:
    print("DATABASE_URL must point at a scratch PostgreSQL server", file=sys.stderr)
    sys.exit(2)

out_path = sys.argv[1] if len(sys.argv) > 1 else ""
db_name = f"crowsnest_d16_ext_{os.getpid()}"


def split_url(url):
    parts = urllib.parse.urlsplit(url)
    base = f"{parts.scheme}://{parts.netloc}"
    query = f"?{parts.query}" if parts.query else ""
    return base, query


base_url, query = split_url(DATABASE_URL)
admin_url = f"{base_url}/postgres{query}"
db_url = f"{base_url}/{db_name}{query}"


def psql(sql, url=None, quiet=False):
    cmd = [PSQL, url or db_url, "-v", "ON_ERROR_STOP=1", "-At", "-c", sql]
    res = subprocess.run(cmd, text=True, capture_output=True)
    if res.returncode != 0:
        raise RuntimeError(f"psql failed: {res.stderr.strip()}\nSQL: {sql[:300]}")
    if not quiet:
        return res.stdout.strip()
    return ""


def free_port():
    s = socket.socket()
    s.bind(("0.0.0.0", 0))
    port = s.getsockname()[1]
    s.close()
    return port


class Client:
    def __init__(self, api_base):
        self.api_base = api_base.rstrip("/")
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        self.csrf = ""

    def call(self, method, path, body=None, headers=None, raw=False):
        url = self.api_base + path
        data = None
        hdrs = dict(headers or {})
        if body is not None:
            if isinstance(body, (bytes, bytearray)):
                data = bytes(body)
            else:
                data = json.dumps(body).encode()
            hdrs.setdefault("Content-Type", "application/json")
        if self.csrf and method not in ("GET", "HEAD"):
            hdrs.setdefault("X-Crowsnest-CSRF", self.csrf)
        req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
        try:
            with self.opener.open(req, timeout=30) as resp:
                payload = resp.read()
                if raw:
                    return resp.status, payload, dict(resp.headers)
                if not payload:
                    return resp.status, None
                return resp.status, json.loads(payload.decode())
        except urllib.error.HTTPError as e:
            payload = e.read().decode(errors="replace")
            raise RuntimeError(f"{method} {path} -> {e.code}: {payload[:500]}") from None

    def csrf_from_jar(self):
        for c in self.jar:
            if c.name == "crowsnest_csrf":
                self.csrf = c.value
                return c.value
        return ""


def wait_ready(port, proc, log_path):
    for _ in range(120):
        if proc.poll() is not None:
            raise RuntimeError("server exited early:\n" + open(log_path).read()[-2000:])
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/readyz", timeout=2) as r:
                if r.status == 200:
                    return
        except Exception:
            time.sleep(0.25)
    raise RuntimeError("server not ready:\n" + open(log_path).read()[-2000:])


def dir_size(path):
    total = 0
    for root, _, files in os.walk(path):
        for name in files:
            try:
                total += os.path.getsize(os.path.join(root, name))
            except OSError:
                pass
    return total


def pct(values, p):
    if not values:
        return 0.0
    ordered = sorted(values)
    idx = int((len(ordered) - 1) * p)
    return ordered[idx]


def summarize(nums_ms):
    return {
        "n": len(nums_ms),
        "p50_ms": round(pct(nums_ms, 0.50), 3),
        "p95_ms": round(pct(nums_ms, 0.95), 3),
        "p99_ms": round(pct(nums_ms, 0.99), 3),
        "avg_ms": round(sum(nums_ms) / len(nums_ms), 3),
        "max_ms": round(max(nums_ms), 3),
    }


def main():
    work = tempfile.mkdtemp(prefix="cn-d16-ext-")
    proc = None
    db_created = False
    result = {
        "measured_at_utc": datetime.now(timezone.utc).isoformat(),
        "host": os.uname().nodename,
        "fixture": {"hosts": 31, "domains": 5, "monitors": 31, "containers": 62},
        "timings": {},
        "growth": {},
        "caveats": [
            "Simulated fixture and backdated rows, not production traffic or live scrapes.",
            "PostgreSQL rows inserted via SQL; metric samples sent through /otlp/v1/metrics.",
            "Single local host; shared CPU/disk; no concurrency during timing loop.",
        ],
    }
    try:
        psql(f'CREATE DATABASE "{db_name}"', url=admin_url, quiet=True)
        db_created = True
        data_dir = os.path.join(work, "data")
        os.makedirs(data_dir, exist_ok=True)
        port = free_port()
        env = os.environ.copy()
        env.update({
            "DATABASE_URL": db_url,
            "CROWSNEST_SECRET_KEY": "d16-extended-measure-secret-0123456789abcdef",
            "CROWSNEST_DATA_DIR": data_dir,
            "CROWSNEST_ADDR": f"127.0.0.1:{port}",
            "CROWSNEST_ENV_FILE": os.path.join(work, "crowsnest.env"),
            "CROWSNEST_PUBLIC_URL": f"http://127.0.0.1:{port}",
        })
        subprocess.run([BINARY, "migrate", "up"], env=env, check=True, capture_output=True, text=True)
        log_path = os.path.join(work, "serve.log")
        log_file = open(log_path, "w")
        proc = subprocess.Popen([BINARY, "serve", "--no-worker"], env=env, stdout=log_file, stderr=subprocess.STDOUT)
        wait_ready(port, proc, log_path)
        client = Client(f"http://127.0.0.1:{port}/api/v1")
        client.call("POST", "/auth/setup", {"name": "Owner", "email": "owner@example.com", "password": "correct horse battery"})
        client.csrf_from_jar()

        # Enable the modules the fixture and measurement touch.
        for mod in ["domains", "uptime", "status_pages", "hosts", "metrics", "logs", "traces", "analytics", "sessions"]:
            client.call("PATCH", f"/project-modules/{mod}", {"enabled": True})

        # Seed 31 hosts through the API.
        host_ids = []
        for i in range(31):
            _, body = client.call("POST", "/hosts", {"name": f"host-{i+1:02d}", "role": "app" if i % 2 == 0 else "db"})
            host_ids.append(body["host"]["id"])
        # Seed 2 containers per host via SQL (no container-create API).
        values = []
        for hi, hid in enumerate(host_ids):
            for ci in range(2):
                values.append(f"('ctr_d16_{hi}_{ci}', 'proj_default', '{hid}', 'cid_{hi}_{ci}', 'svc-{hi+1:02d}-{ci}', 'ghcr.io/example/svc:1.0', 3.5, 134217728, now())")
        psql(
            "INSERT INTO host_containers (id, project_id, host_id, container_id, name, image, cpu_percent, memory_bytes, last_seen_at) VALUES "
            + ",".join(values)
        )
        psql(
            "UPDATE hosts SET status='up', hostname=name, last_seen_at=now(), "
            "latest_metrics='{\"cpuPct\":42,\"memPct\":61,\"diskPct\":55}'::jsonb WHERE project_id='proj_default'"
        )
        # Seed 5 domains and 31 monitors through the API.
        domain_input = "\n".join(f"site-{i+1:02d}.example.com" for i in range(5))
        client.call("POST", "/domains", {"input": domain_input})
        domain_names = [f"site-{i+1:02d}.example.com" for i in range(5)]
        for i in range(31):
            dname = domain_names[i % 5] if i < 5 else ""
            payload = {
                "name": f"check-{i+1:02d}", "type": "http",
                "target": f"https://{domain_names[i % 5]}/health",
                "intervalSeconds": 60, "timeoutSeconds": 10, "retries": 1,
            }
            if dname:
                payload["domainName"] = dname
            client.call("POST", "/monitors", payload)

        seed_db_bytes = int(psql("SELECT pg_database_size(current_database())"))
        result["seed_db_bytes"] = seed_db_bytes

        counts = json.loads(psql(
            "SELECT json_build_object('hosts', (SELECT count(*) FROM hosts WHERE project_id='proj_default'), "
            "'containers', (SELECT count(*) FROM host_containers WHERE project_id='proj_default'), "
            "'domains', (SELECT count(*) FROM domains WHERE project_id='proj_default'), "
            "'monitors', (SELECT count(*) FROM monitors WHERE project_id='proj_default'))::text"
        ))
        result["fixture_counts"] = counts

        # Warm up then measure 100 iterations per task.
        endpoints = {
            "hosts_list": "/hosts",
            "host_detail": f"/hosts/{host_ids[0]}",
            "home_health": "/health",
        }
        overview_paths = [
            "/workspaces", "/project-modules", "/monitors", "/domains", "/hosts",
            "/change-events", "/changes", "/health", "/incidents", "/oncall/current",
        ]
        timings = {}
        for name, path in endpoints.items():
            for _ in range(5):
                client.call("GET", path)
            samples = []
            for _ in range(100):
                t0 = time.perf_counter_ns()
                client.call("GET", path)
                samples.append((time.perf_counter_ns() - t0) / 1e6)
            timings[name] = summarize(samples)
        for p in overview_paths:
            for _ in range(3):
                client.call("GET", p)
        per_endpoint = {p: [] for p in overview_paths}
        overview_totals = []
        for _ in range(100):
            total = 0.0
            for p in overview_paths:
                t0 = time.perf_counter_ns()
                client.call("GET", p)
                ms = (time.perf_counter_ns() - t0) / 1e6
                per_endpoint[p].append(ms)
                total += ms
            overview_totals.append(total)
        timings["overview_page_total"] = summarize(overview_totals)
        timings["overview_endpoints"] = {p: summarize(v) for p, v in per_endpoint.items()}
        result["timings"] = timings

        # 7-day simulated growth: oldest day first so timestamps increase.
        _, ingest_body = client.call("POST", "/ingest-keys", {"name": "d16-growth", "protocols": ["metrics"]})
        metrics_key = ingest_body["secret"]
        now = datetime.now(timezone.utc).replace(minute=0, second=0, microsecond=0)
        growth_days = []
        prev_db = int(psql("SELECT pg_database_size(current_database())"))
        prev_tsdb = dir_size(os.path.join(data_dir, "metrics"))
        counts_per_day = {"logs": 5000, "traces": 1000, "events": 500, "sessions": 20}
        for day_offset in range(6, -1, -1):
            day_start = now - timedelta(days=day_offset)
            iso = day_start.isoformat()
            psql(f"""
            INSERT INTO telemetry_logs (project_id, workspace_id, ts, trace_id, span_id, severity_text, severity_number, service_name, body, resource_attributes, log_attributes)
            SELECT 'proj_default', 'ws_default', timestamptz '{iso}' + (g || ' milliseconds')::interval,
                   lpad(to_hex(g % 65536), 16, '0'), lpad(to_hex((g % 65536) + 1), 16, '0'),
                   CASE WHEN g % 20 = 0 THEN 'ERROR' ELSE 'INFO' END,
                   CASE WHEN g % 20 = 0 THEN 17 ELSE 9 END,
                   'svc-' || (g % 4),
                   'd16 simulated log line ' || g || ' request completed in ' || (g % 250) || ' ms',
                   jsonb_build_object('host.name', 'host-0' || (g % 9 + 1), 'deployment.environment', 'prod'),
                   jsonb_build_object('seq', g, 'route', '/api/orders')
            FROM generate_series(1, {counts_per_day['logs']}) AS g;

            INSERT INTO telemetry_traces (project_id, trace_id, span_id, workspace_id, ts, span_name, span_kind, effective_kind, service_name, resource_attributes, span_attributes, duration_ns, status_code, status_message)
            SELECT 'proj_default', lpad(to_hex({day_offset}::bigint), 8, '0') || lpad(to_hex(g), 24, '0'),
                   lpad(to_hex(g), 16, '0'), 'ws_default', timestamptz '{iso}' + (g || ' milliseconds')::interval,
                   'GET /api/orders', 'server', 'server', 'svc-' || (g % 4),
                   jsonb_build_object('service.name', 'svc-' || (g % 4)),
                   jsonb_build_object('http.route', '/api/orders'),
                   (5000000 + (g % 500) * 1000000), CASE WHEN g % 25 = 0 THEN 'error' ELSE 'ok' END, ''
            FROM generate_series(1, {counts_per_day['traces']}) AS g;

            INSERT INTO telemetry_product_events (project_id, event_id, workspace_id, ts, event, distinct_id, person_id, properties, source)
            SELECT 'proj_default', 'd16ev-' || {day_offset} || '-' || g, 'ws_default',
                   timestamptz '{iso}' + (g || ' milliseconds')::interval,
                   CASE WHEN g % 3 = 0 THEN '$click' ELSE '$pageview' END,
                   'user-' || (g % 80), 'person-' || (g % 80),
                   jsonb_build_object('$pathname', '/pricing', 'country', 'CZ'), 'd16-sim'
            FROM generate_series(1, {counts_per_day['events']}) AS g;

            INSERT INTO telemetry_sessions (project_id, workspace_id, session_id, distinct_id, person_id, started_at, ended_at, duration_ms, page_count, click_count, chunk_count)
            SELECT 'proj_default', 'ws_default', 'd16sess-' || {day_offset} || '-' || g, 'user-' || g, 'person-' || g,
                   timestamptz '{iso}' + (g || ' minutes')::interval,
                   timestamptz '{iso}' + (g || ' minutes')::interval + interval '3 minutes',
                   180000, 5, 2, 1
            FROM generate_series(1, {counts_per_day['sessions']}) AS g;
            """, quiet=True)

            # 31 hosts x 4 gauges x 24 hourly points via the real OTLP endpoint.
            spans_points = []
            for h in range(31):
                for hour in range(24):
                    ts_ns = str(int((day_start + timedelta(hours=hour)).timestamp() * 1e9))
                    for metric_name, val in [
                        ("crowsnest_host_cpu_percent", 20 + (h % 40)),
                        ("crowsnest_host_memory_percent", 40 + (h % 30)),
                        ("crowsnest_host_disk_percent", 50 + (h % 20)),
                        ("crowsnest_host_up", 1),
                    ]:
                        spans_points.append((metric_name, val, ts_ns, h))
            metrics_by_name = {}
            for metric_name, val, ts_ns, h in spans_points:
                metrics_by_name.setdefault(metric_name, []).append({
                    "timeUnixNano": ts_ns,
                    "asDouble": float(val),
                    "attributes": [
                        {"key": "host", "value": {"stringValue": f"host-{h+1:02d}"}},
                        {"key": "node", "value": {"stringValue": f"host-{h+1:02d}"}},
                    ],
                })
            payload = {
                "resourceMetrics": [{
                    "resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "d16-fixture"}}]},
                    "scopeMetrics": [{
                        "scope": {"name": "d16-extended"},
                        "metrics": [
                            {"name": name, "unit": "%" if "percent" in name else "1",
                             "gauge": {"dataPoints": points}}
                            for name, points in metrics_by_name.items()
                        ],
                    }],
                }]
            }
            mreq = urllib.request.Request(
                f"http://127.0.0.1:{port}/otlp/v1/metrics",
                data=json.dumps(payload).encode(),
                headers={"Authorization": f"Bearer {metrics_key}", "Content-Type": "application/json"},
                method="POST",
            )
            with urllib.request.urlopen(mreq, timeout=60) as mresp:
                status = mresp.status
                body = mresp.read()
            if status not in (200, 202):
                raise RuntimeError(f"otlp metrics ingest status {status}: {body[:300]}")
            time.sleep(0.2)
            db_bytes = int(psql("SELECT pg_database_size(current_database())"))
            tsdb_bytes = dir_size(os.path.join(data_dir, "metrics"))
            growth_days.append({
                "day": day_start.date().isoformat(),
                "inserted": counts_per_day,
                "db_bytes": db_bytes,
                "db_delta_bytes": db_bytes - prev_db,
                "tsdb_bytes": tsdb_bytes,
                "tsdb_delta_bytes": tsdb_bytes - prev_tsdb,
            })
            prev_db, prev_tsdb = db_bytes, tsdb_bytes
        result["growth"] = {
            "days": growth_days,
            "total_db_delta_bytes": sum(d["db_delta_bytes"] for d in growth_days),
            "total_tsdb_delta_bytes": sum(d["tsdb_delta_bytes"] for d in growth_days),
            "method": "SQL INSERT for PostgreSQL telemetry rows; OTLP metrics gauges through /otlp/v1/metrics",
        }
        # Final table sizes for the telemetry tables.
        table_sizes = psql(
            "SELECT string_agg(t || '=' || s, ',') FROM ("
            "SELECT 'telemetry_logs' AS t, pg_total_relation_size('telemetry_logs') AS s UNION ALL "
            "SELECT 'telemetry_traces', pg_total_relation_size('telemetry_traces') UNION ALL "
            "SELECT 'telemetry_product_events', pg_total_relation_size('telemetry_product_events') UNION ALL "
            "SELECT 'telemetry_sessions', pg_total_relation_size('telemetry_sessions')) q"
        )
        result["final_table_sizes_bytes"] = dict(item.split("=") for item in table_sizes.split(","))
        result["final_db_bytes"] = int(psql("SELECT pg_database_size(current_database())"))
        result["final_tsdb_bytes"] = dir_size(os.path.join(data_dir, "metrics"))
    finally:
        if proc is not None:
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except Exception:
                proc.kill()
        if db_created:
            try:
                psql(f'DROP DATABASE IF EXISTS "{db_name}" WITH (FORCE)', url=admin_url, quiet=True)
            except Exception:
                pass
        shutil.rmtree(work, ignore_errors=True)
    text = json.dumps(result, indent=2, sort_keys=True)
    if out_path:
        with open(out_path, "w") as f:
            f.write(text + "\n")
    print(text)


if __name__ == "__main__":
    main()
