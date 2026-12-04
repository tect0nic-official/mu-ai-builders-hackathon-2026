#!/usr/bin/env python3
"""Send an advanced scenario's OTLP traces and logs to a Collector (Part II, R7).

    python tools/replay_otlp.py I                       # to http://localhost:4318
    python tools/replay_otlp.py M --endpoint http://collector:4318
    python tools/replay_otlp.py I --shift-to-now        # move timestamps so data lands "now"
    python tools/replay_otlp.py I --split               # R7 fault: spans of one trace go to two
                                                        # Collector replicas (see stack/faults/)
    python tools/replay_otlp.py --variant http2         # a Part II variant file

    python tools/replay_otlp.py A --shift-to-now        # Part I scenarios A..H: request counters + logs
                                                        # (counters are posted as 0, then the totals, one
                                                        # --scrape-wait apart, so Prometheus sees the movement)

Uses only the standard library (OTLP/HTTP with JSON encoding).
"""
from __future__ import annotations

import argparse
import json
import time
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent / "fixtures"
FIXTURES = ROOT / "advanced"
CORRECTED = ROOT / "corrected"


def shift(obj, delta_ns: int):
    if isinstance(obj, dict):
        return {k: (str(int(v) + delta_ns) if k.endswith("UnixNano") and isinstance(v, str) else shift(v, delta_ns)) for k, v in obj.items()}
    if isinstance(obj, list):
        return [shift(x, delta_ns) for x in obj]
    return obj


def post(url: str, body: dict) -> int:
    req = urllib.request.Request(url, data=json.dumps(body).encode(), headers={"Content-Type": "application/json"}, method="POST")
    with urllib.request.urlopen(req, timeout=10) as r:
        return r.status


def split_traces(traces: dict) -> tuple[dict, dict]:
    """Alternate spans between two payloads, as a load balancer without trace-ID routing would."""
    a, b = {"resourceSpans": []}, {"resourceSpans": []}
    n = 0
    for rs in traces["resourceSpans"]:
        ra = {"resource": rs["resource"], "scopeSpans": []}
        rb = {"resource": rs["resource"], "scopeSpans": []}
        for ss in rs["scopeSpans"]:
            sa, sb = [], []
            for sp in ss["spans"]:
                (sa if n % 2 == 0 else sb).append(sp)
                n += 1
            ra["scopeSpans"].append({"scope": ss["scope"], "spans": sa})
            rb["scopeSpans"].append({"scope": ss["scope"], "spans": sb})
        a["resourceSpans"].append(ra)
        b["resourceSpans"].append(rb)
    return a, b


def _attr(k: str, v) -> dict:
    return {"key": k, "value": {"stringValue": str(v)}}


def counters_payload(doc: dict, t_ns: int, totals: bool) -> dict:
    """OTLP cumulative sum http_requests_total grouped by the edge labels (the 3 exclusions stay labels)."""
    cols = doc["request_observations"]["columns"]
    groups: dict[tuple, int] = {}
    for row in doc["request_observations"]["rows"]:
        r = dict(zip(cols, row))
        k = (r["route"], r["service"], r["outcome"], r["attempt_number"], str(r["is_canary"]).lower(), str(r["mesh_rejected"]).lower())
        groups[k] = groups.get(k, 0) + 1
    pts = []
    for (route, svc, outcome, attempt, canary, mesh), n in sorted(groups.items()):
        pts.append({"asInt": str(n if totals else 0), "timeUnixNano": str(t_ns), "startTimeUnixNano": str(t_ns - 60_000_000_000),
                    "attributes": [_attr("route", route), _attr("service", svc), _attr("outcome", outcome), _attr("attempt_number", attempt),
                                   _attr("is_canary", canary), _attr("mesh_rejected", mesh)]})
    metric = {"name": "http_requests_total", "sum": {"aggregationTemporality": 2, "isMonotonic": True, "dataPoints": pts}}
    return {"resourceMetrics": [{"resource": {"attributes": [_attr("service.name", "gateway-edge")]}, "scopeMetrics": [{"scope": {"name": "replay"}, "metrics": [metric]}]}]}


def corrected_logs(doc: dict, t_ns: int) -> dict:
    recs = []
    for i, l in enumerate(doc.get("log_lines", [])):
        rec = {"timeUnixNano": str(t_ns + i), "severityText": str(l.get("level", "info")).upper(), "body": {"stringValue": l["message"]}, "attributes": []}
        tid = l.get("trace_id", "")
        if tid and all(c in "0123456789abcdefABCDEF" for c in tid):  # fixture ids like tr-a01 are not valid OTLP trace ids
            rec["traceId"] = tid
        recs.append((l.get("service", "unknown"), rec))
    by_svc: dict[str, list] = {}
    for svc, rec in recs:
        by_svc.setdefault(svc, []).append(rec)
    return {"resourceLogs": [{"resource": {"attributes": [_attr("service.name", svc)]}, "scopeLogs": [{"scope": {"name": "replay"}, "logRecords": rs}]} for svc, rs in by_svc.items()]}


def replay_corrected(path: Path, a) -> None:
    doc = json.loads(path.read_text(encoding="utf-8"))
    now = time.time_ns()
    print("metrics (zero baseline):", post(a.endpoint + "/v1/metrics", counters_payload(doc, now, False)))
    time.sleep(a.scrape_wait)
    print("metrics (totals):", post(a.endpoint + "/v1/metrics", counters_payload(doc, time.time_ns(), True)))
    logs = corrected_logs(doc, time.time_ns())
    if logs["resourceLogs"]:
        print("logs:", post(a.endpoint + "/v1/logs", logs))
    time.sleep(a.scrape_wait)  # let Prometheus scrape the totals before the caller queries


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("scenario", nargs="?", help="I..Q")
    ap.add_argument("--variant", help="name of a file in fixtures/advanced/variants/ (without .json)")
    ap.add_argument("--split", action="store_true", help="send alternate spans to --endpoint and --endpoint-b")
    ap.add_argument("--endpoint-b", default="http://localhost:14318")
    ap.add_argument("--endpoint", default="http://localhost:4318")
    ap.add_argument("--shift-to-now", action="store_true")
    ap.add_argument("--scrape-wait", type=float, default=20.0, help="seconds between counter posts (>= Prometheus scrape interval), scenarios A..H")
    a = ap.parse_args()
    if not (a.scenario or a.variant):
        ap.error("give a scenario (I..Q) or --variant NAME")
    if a.scenario and (CORRECTED / f"scenario-{a.scenario}.compact.json").exists():
        return replay_corrected(CORRECTED / f"scenario-{a.scenario}.compact.json", a)  # always lands "now"
    path = FIXTURES / "variants" / f"{a.variant}.json" if a.variant else FIXTURES / f"scenario-{a.scenario}.json"
    doc = json.loads(path.read_text(encoding="utf-8"))
    traces, logs = doc["otlp"]["traces"], doc["otlp"]["logs"]
    if a.shift_to_now:
        from datetime import datetime
        end_ns = int(datetime.fromisoformat(doc["window"]["end"]).timestamp() * 1e9)
        delta = time.time_ns() - end_ns
        traces, logs = shift(traces, delta), shift(logs, delta)
    if traces.get("resourceSpans") and a.split:
        ta, tb = split_traces(traces)
        print("traces A:", post(a.endpoint + "/v1/traces", ta), "traces B:", post(a.endpoint_b + "/v1/traces", tb))
    elif traces.get("resourceSpans"):
        print("traces:", post(a.endpoint + "/v1/traces", traces))
    if logs.get("resourceLogs"):
        print("logs:", post(a.endpoint + "/v1/logs", logs))


if __name__ == "__main__":
    main()
