#!/usr/bin/env python3
"""Standard-library runner: readiness, measured baseline, and failure drill."""
import argparse
import datetime
import json
import pathlib
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
APPS = {"gateway": 18080, "orders": 18081, "inventory": 18082}
BACKENDS = ["prometheus", "victoriametrics", "otel-collector", "grafana"]
HEALTH = [*(f"http://127.0.0.1:{p}/healthz" for p in APPS.values()),
          "http://127.0.0.1:19090/-/ready", "http://127.0.0.1:18428/health",
          "http://127.0.0.1:13133/", "http://127.0.0.1:13000/api/health"]


def compose(*args):
    return subprocess.check_output(
        ["docker", "compose", "-f", str(HERE / "compose.yaml"), *args], text=True)


def get(url, headers=None):
    request = urllib.request.Request(url, headers=headers or {})
    try:
        response = urllib.request.urlopen(request, timeout=5)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read(), dict(response.headers)


def ready():
    deadline = time.monotonic() + 90
    pending = list(HEALTH)
    while pending and time.monotonic() < deadline:
        for url in pending[:]:
            try:
                if get(url)[0] == 200:
                    pending.remove(url)
            except (OSError, urllib.error.URLError):
                pass
        if pending:
            time.sleep(1)
    if pending:
        raise RuntimeError(f"not ready: {pending}")


def metrics(port):
    status, body, _ = get(f"http://127.0.0.1:{port}/metrics")
    if status != 200:
        raise RuntimeError(f"metrics on {port}: HTTP {status}")
    values = {}
    for line in body.decode().splitlines():
        if line and not line.startswith("#"):
            key, value = line.rsplit(" ", 1)
            values[key] = float(value)
    return values, len(body)


def metric_sum(values, prefix):
    return sum(v for k, v in values.items() if k.split("{")[0] in (prefix, prefix + "_total"))


def query(port, expression):
    url = f"http://127.0.0.1:{port}/api/v1/query?" + urllib.parse.urlencode({"query": expression})
    status, body, _ = get(url)
    result = json.loads(body)
    if status != 200 or result["status"] != "success":
        raise RuntimeError(result)
    return result["data"]["result"]


def utc():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def baseline(args):
    ready()
    time.sleep(6)
    before, _ = metrics(18888)
    prom_before, _ = metrics(19090)
    app_before = {name: metrics(port)[0]["lab_requests_total"] for name, port in APPS.items()}
    start = time.monotonic()
    statuses = {}
    count = round(args.seconds * args.rps)
    for i in range(count):
        time.sleep(max(0, start + i / args.rps - time.monotonic()))
        status, _, _ = get("http://127.0.0.1:18080/work")
        statuses[str(status)] = statuses.get(str(status), 0) + 1
    time.sleep(max(0, start + args.seconds - time.monotonic()))
    elapsed = time.monotonic() - start
    time.sleep(8)
    after, _ = metrics(18888)
    prom_after, _ = metrics(19090)
    application = {}
    for name, port in APPS.items():
        values, size = metrics(port)
        application[name] = {"series": len(values), "exposition_bytes": size,
                             "completed_requests_delta": values["lab_requests_total"] - app_before[name]}
    accepted = metric_sum(after, "otelcol_receiver_accepted_spans") - metric_sum(before, "otelcol_receiver_accepted_spans")
    result = {
        "recorded_at": utc(), "duration_seconds": elapsed, "target_rps": args.rps,
        "completed_requests": count, "achieved_rps": count / elapsed, "statuses": statuses,
        "application": application, "scrape_interval_seconds": 5,
        "application_samples_per_second": sum(v["series"] for v in application.values()) / 5,
        "application_exposition_bytes_per_second_estimate": sum(v["exposition_bytes"] for v in application.values()) / 5,
        "collector_accepted_spans_delta": accepted, "expected_spans": count * 5,
        "spans_per_workload_second": accepted / elapsed,
        "prometheus_scrape_samples": query(19090, "scrape_samples_scraped"),
        "vm_application_series": query(18428, 'count(lab_requests_total{job="application"})'),
        "remote_write_bytes_delta_including_drain": metric_sum(prom_after, "prometheus_remote_storage_bytes_total") - metric_sum(prom_before, "prometheus_remote_storage_bytes_total"),
        "containers": json.loads(subprocess.check_output(["docker", "inspect", *compose("ps", "-q").split()], text=True)),
    }
    result["containers"] = [{"name": c["Name"], "image": c["Config"]["Image"], "image_id": c["Image"],
                              "memory_limit_bytes": c["HostConfig"]["Memory"], "nano_cpus": c["HostConfig"]["NanoCpus"]} for c in result["containers"]]
    result["passed"] = (statuses == {"200": count} and accepted == count * 5
                        and all(v["completed_requests_delta"] == count for v in application.values())
                        and bool(result["vm_application_series"])
                        and float(result["vm_application_series"][0]["value"][1]) == 3)
    return result


def failure(args):
    ready()
    result = {"started_at": utc()}
    status, _, headers = get("http://127.0.0.1:18080/work")
    control_trace = headers.get("X-Trace-Id", "")
    time.sleep(4)
    result["control_trace_id"] = control_trace
    result["control_trace_found"] = bool(control_trace) and control_trace.lower() in compose("logs", "--no-color", "otel-collector").lower()
    if status != 200 or not result["control_trace_found"]:
        raise RuntimeError("control request or trace delivery failed before outage")
    trace_ids = []
    try:
        compose("stop", *BACKENDS)
        for url in HEALTH[3:]:
            try:
                status, _, _ = get(url)
                if status == 200:
                    raise RuntimeError(f"backend still available: {url}")
            except (OSError, urllib.error.URLError):
                pass
        incident_start = time.time()
        result["incident_start"] = utc()
        result["statuses"] = []
        for _ in range(50):
            status, _, headers = get("http://127.0.0.1:18080/work", {"X-Lab-Fault": "inventory"})
            result["statuses"].append(status)
            trace_ids.append(headers.get("X-Trace-Id", ""))
            time.sleep(0.2)
        time.sleep(4)
        result["volatile_counters_before_restart"] = {name: metrics(port)[0] for name, port in APPS.items()}
        result["application_logs"] = compose("logs", "--no-color", *APPS)
        compose("restart", *APPS)
        incident_end = time.time()
        result["incident_end"] = utc()
    finally:
        compose("start", *BACKENDS)
    ready()
    time.sleep(10)
    result["counters_after_restart"] = {name: metrics(port)[0] for name, port in APPS.items()}
    collector_logs = compose("logs", "--no-color", "otel-collector").lower()
    result["client_trace_ids"] = trace_ids
    result["incident_traces_found_in_collector"] = sum(bool(tid) and tid.lower() in collector_logs for tid in trace_ids)
    export_url = "http://127.0.0.1:18428/api/v1/export?" + urllib.parse.urlencode({
        "match[]": 'lab_errors_total{job="application"}', "start": incident_start, "end": incident_end})
    status, body, _ = get(export_url)
    if status != 200:
        raise RuntimeError(f"VM export failed: {body!r}")
    result["vm_error_samples_during_outage"] = body.decode().strip()
    result["passed"] = (result["statuses"] == [503] * 50
                        and all(trace_ids) and result["incident_traces_found_in_collector"] == 0
                        and not result["vm_error_samples_during_outage"]
                        and not result["application_logs"].strip()
                        and all(v["lab_errors_total"] == 0 for v in result["counters_after_restart"].values()))
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=["ready", "baseline", "failure"])
    parser.add_argument("--seconds", type=int, default=60)
    parser.add_argument("--rps", type=int, default=20)
    parser.add_argument("--output", type=pathlib.Path)
    args = parser.parse_args()
    if args.seconds < 1 or args.rps < 1:
        parser.error("seconds and rps must be positive")
    if args.mode == "ready":
        ready()
        print("All seven services are ready")
        return
    result = baseline(args) if args.mode == "baseline" else failure(args)
    output = args.output or HERE / "results" / f"{args.mode}.json"
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(json.dumps(result, indent=2) + "\n")
    print(f"{args.mode}: passed={result['passed']}; report={output}")
    if not result["passed"]:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
