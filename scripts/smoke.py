#!/usr/bin/env python3
"""Exercise a disposable development deployment. Never follow a redirect off the test host."""

import http.client
import json
import os
import secrets
import time
import urllib.parse

DEMO = "00000000-0000-0000-0000-000000000001"
AUTH = {"X-User-ID": DEMO, "X-Tenant-ID": DEMO, "X-Role": "owner"}
PORTS = {"CONTROL": 8080, "REDIRECT": 8081, "PROCESSOR": 8082, "ANALYTICS": 8083,
         "DASHBOARD": 3000, "PROMETHEUS": 9090, "JAEGER": 16686, "GRAFANA": 3001}
PORTS = {key: int(os.getenv(f"UZIP_{key}_PORT", port)) for key, port in PORTS.items()}
ORIGIN = os.getenv("UZIP_DASHBOARD_ORIGIN", "http://localhost:3000")


def request(service, path, method="GET", payload=None, headers=None, status=200):
    conn = http.client.HTTPConnection("127.0.0.1", PORTS[service], timeout=8)
    try:
        body = None if payload is None else json.dumps(payload)
        conn.request(method, path, body, {"Content-Type": "application/json", **(headers or {})})
        response = conn.getresponse()
        content = response.read()
        if response.status != status:
            raise RuntimeError(f"{service} {method} {path} returned {response.status}, expected {status}")
        if content and "json" in response.getheader("Content-Type", ""):
            content = json.loads(content)
        return content, response.headers
    finally:
        conn.close()


def wait_for(name, check, seconds=90):
    deadline = time.monotonic() + seconds
    last = None
    while time.monotonic() < deadline:
        try:
            if check():
                print("PASS", name, flush=True)
                return
        except (OSError, RuntimeError, KeyError, http.client.HTTPException) as exc:
            last = exc
        time.sleep(1)
    raise RuntimeError(f"Timeout waiting for {name}: {last or 'condition not met'}")


def require(value, message):
    if not value:
        raise RuntimeError(message)


def check_link():
    alias = "smoke-" + secrets.token_hex(6)
    root = "/api/v1/links"
    payload = {"alias": alias, "destination": "https://example.org/first", "redirect_type": 302}
    request("CONTROL", root, status=401)
    link = request("CONTROL", root, "POST", payload, AUTH, 201)[0]["data"]
    request("CONTROL", root, "POST", payload, AUTH, 409)
    resource = root + "/" + link["id"]
    request("CONTROL", resource, headers={**AUTH, "X-Tenant-ID": "00000000-0000-0000-0000-000000000002"}, status=404)
    request("CONTROL", resource, "DELETE", headers={**AUTH, "X-Role": "member"}, status=403)
    head = request("REDIRECT", "/" + alias, "HEAD", status=302)[1]
    require(head["Location"] == payload["destination"], "initial redirect destination")
    change = {"destination": "https://example.org/edited", "redirect_type": 301, "updated_at": link["updated_at"]}
    request("CONTROL", resource, "PUT", change, AUTH)
    request("CONTROL", resource, "PUT", change, AUTH, 409)
    headers = {"User-Agent": "Mozilla/5.0 Chrome/125.0", "Referer": "https://news.example.org/story?secret=test"}
    redirect = request("REDIRECT", "/" + alias, headers=headers, status=301)[1]
    require(redirect["Location"] == change["destination"], "stale cache after edit")
    trace = redirect["X-Trace-ID"]
    request("REDIRECT", "/" + alias, headers={"User-Agent": "Googlebot/2.1"}, status=301)
    print("PASS create, conflict, isolation, roles, cached edit, HEAD and redirect", flush=True)

    query = "?link_id=" + link["id"]
    def analytics(path):
        return request("ANALYTICS", "/api/v1/analytics/" + path + query, headers=AUTH)[0]["data"]

    wait_for("Kafka to ClickHouse ingestion", lambda: analytics("summary")["total_clicks"] == 1)
    require(analytics("timeseries")[0]["clicks"] == 1, "incorrect bucket")
    require(analytics("breakdown/referrer") == [{"name": "news.example.org", "clicks": 1}], "referrer not sanitized")
    require(analytics("breakdown/browser")[0]["name"] == "Chrome", "browser enrichment")
    key_path = "/api/v1/api-keys"
    issued = request("CONTROL", key_path, "POST", {"name": alias}, AUTH, 201)[0]
    token = {"Authorization": "Bearer " + issued["secret"]}
    request("CONTROL", resource, headers=token)
    request("ANALYTICS", "/api/v1/analytics/summary" + query, headers=token)
    request("CONTROL", key_path, headers=token, status=403)
    request("CONTROL", key_path + "/" + issued["data"]["id"], "DELETE", headers=AUTH, status=204)
    request("CONTROL", resource, headers=token, status=401)
    request("CONTROL", resource, "DELETE", headers=AUTH, status=204)
    request("REDIRECT", "/" + alias, status=410)
    request("ANALYTICS", "/api/v1/analytics/summary?from=bad", headers=AUTH, status=422)
    print("PASS enrichment, key issuance, restricted access, revocation and archive", flush=True)
    return trace, alias


def check_dashboard(alias):
    login = "/api/session/login"
    request("DASHBOARD", login, "POST", headers={"Origin": "https://invalid.example"}, status=403)
    _, headers = request("DASHBOARD", login, "POST", headers={"Origin": ORIGIN})
    cookie = headers["Set-Cookie"]
    require("httponly" in cookie.lower(), "insecure session cookie")
    browser = {"Origin": ORIGIN, "Cookie": cookie.split(";")[0]}
    request("DASHBOARD", "/api/session", headers=browser)
    query = """query Verify($q:String!){
        links(query:$q){alias archived_at} linkStats{active archived} analyticsSummary{total_clicks}
        activity{label} notifications{alias} apiKeys{prefix}
    }"""
    result, _ = request("DASHBOARD", "/api/graphql", "POST", {"query": query, "variables": {"q": alias}}, browser)
    require(not result.get("errors"), "GraphQL gateway reported an error")
    data = result["data"]
    require(data["links"][0]["archived_at"] and data["linkStats"]["archived"] >= 1, "archived link absent")
    require(any(item["label"] == alias for item in data["activity"]), "activity missing")
    require(any(item["alias"] == alias for item in data["notifications"]), "notification missing")
    request("DASHBOARD", "/api/session/logout", "POST", headers=browser)
    request("DASHBOARD", "/api/session", headers=browser, status=401)
    print("PASS browser origin, session, GraphQL, audit, notifications and logout", flush=True)


def check_telemetry(trace):
    def targets_ready():
        targets = request("PROMETHEUS", "/api/v1/targets")[0]["data"]["activeTargets"]
        return {t["labels"]["service"] for t in targets if t["labels"]["job"] == "uzip" and t["health"] == "up"} == {
            "redirect", "control-api", "event-processor", "analytics-api"}

    def trace_ready():
        result = request("JAEGER", "/api/traces/" + trace)[0]["data"][0]
        return {"redirect", "event-processor"}.issubset(p["serviceName"] for p in result["processes"].values())

    wait_for("four Prometheus scrape targets", targets_ready)
    wait_for("redirect and event processor in the same Jaeger trace", trace_ready)
    for uid in ("uzip-prometheus", "uzip-jaeger"):
        wait_for("Grafana " + uid, lambda: request("GRAFANA", f"/api/datasources/uid/{uid}/health")[0]["status"] == "OK")
    panels = request("GRAFANA", "/api/dashboards/uid/uzip-services")[0]["dashboard"]["panels"]
    require(len(panels) >= 10, "missing panels")
    for panel in panels:
        for target in panel["targets"]:
            query = urllib.parse.urlencode({"query": target["expr"].replace("$__range", "30m")})
            require(request("PROMETHEUS", "/api/v1/query?" + query)[0]["status"] == "success", panel["title"])
    print(f"PASS {len(panels)} Grafana panels, trace {trace}", flush=True)


if __name__ == "__main__":
    for app in ("CONTROL", "REDIRECT", "ANALYTICS", "PROCESSOR"):
        wait_for(app, lambda: request(app, "/ready")[0]["status"] == "ready")
    wait_for("DASHBOARD", lambda: request("DASHBOARD", "/")[0])
    trace_id, short_alias = check_link()
    check_dashboard(short_alias)
    if os.getenv("UZIP_CHECK_TELEMETRY", "true") == "true":
        check_telemetry(trace_id)
