#!/usr/bin/env python3
"""Populate an empty, local Uzip demo with reproducible traffic and lifecycle history."""

import csv
import datetime as dt
import gzip
import json
import math
import random
import subprocess
import sys
import time
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TENANT = "00000000-0000-0000-0000-000000000001"
NOW = dt.datetime.now(dt.timezone.utc).replace(microsecond=0)
DAY = dt.timedelta(days=1)
RNG = random.Random(1497)

# Alias, destination, age in days, approximate weekday traffic, end of campaign.
# Historical traffic stops immediately at the archive or expiry timestamp.
CAMPAIGNS = [
    ("kube-workshop", "https://kubernetes.io/docs/tutorials/kubernetes-basics/", 1, 68, None),
    ("gitops-lab", "https://argo-cd.readthedocs.io/en/stable/getting_started/", 3, 55, None),
    ("on-call", "https://sre.google/sre-book/being-on-call/", 5, 35, None),
    ("tracing-clinic", "https://opentelemetry.io/docs/concepts/signals/traces/", 8, 28, 0.75),
    ("release-notes", "https://github.com/ADIBAINS/Uzip/releases", 10, 39, None),
    ("infra-cohort", "https://developer.hashicorp.com/terraform/tutorials", 13, 29, 7),
    ("devops-roadmap", "https://roadmap.sh/devops", 16, 72, None),
    ("open-source", "https://github.com/ADIBAINS/Uzip", 20, 52, None),
    ("cloud-native", "https://www.cncf.io/projects/", 23, 21, -3),
    ("monitoring-101", "https://prometheus.io/docs/introduction/overview/", 27, 30, None),
    ("docker-start", "https://docs.docker.com/get-started/", 32, 47, None),
    ("dashboards", "https://grafana.com/grafana/dashboards/", 35, 29, None),
    ("go-tour", "https://go.dev/tour/", 39, 21, None),
    ("incident-review", "https://sre.google/sre-book/postmortem-culture/", 42, 19, "archive"),
    ("postgres-guide", "https://www.postgresql.org/docs/current/tutorial.html", 45, 17, None),
    ("redis-caching", "https://redis.io/docs/latest/develop/", 50, 21, None),
    ("actions-ci", "https://docs.github.com/en/actions", 53, 31, None),
    ("linux-lab", "https://training.linuxfoundation.org/", 58, 16, -16),
    ("kafka-streams", "https://kafka.apache.org/documentation/", 61, 22, None),
    ("helm-charts", "https://helm.sh/docs/", 68, 29, None),
    ("analytics-demo", "https://clickhouse.com/docs", 70, 21, None),
    ("sre-book", "https://sre.google/books/", 74, 48, None),
    ("build-night", "https://www.docker.com/community/", 79, 18, "archive"),
    ("dev-community", "https://dev.to/", 83, 29, None),
    ("jaeger-ui", "https://www.jaegertracing.io/docs/latest/", 90, 28, None),
    ("platform-eng", "https://platformengineering.org/", 94, 35, None),
    ("cloud-fundamentals", "https://aws.amazon.com/training/", 97, 43, None),
    ("observability", "https://opentelemetry.io/docs/", 100, 34, None),
]
PROFILES = [
    ("Desktop", "Chrome", "Windows"), ("Mobile", "Chrome", "Android"),
    ("Mobile", "Safari", "iOS"), ("Desktop", "Chrome", "macOS"),
    ("Desktop", "Firefox", "Linux"), ("Desktop", "Edge", "Windows"),
    ("Tablet", "Safari", "iOS"), ("Desktop", "Safari", "macOS"),
]
REFERRERS = ["Direct", "github.com", "www.google.com", "www.linkedin.com",
             "news.ycombinator.com", "dev.to", "www.reddit.com", "t.co"]
COUNTRIES = ["IN", "US", "DE", "GB", "CA", "SG", "BR", "AU", "FR", "JP", "NL", "ID"]


def compose(service, *command, data=""):
    return subprocess.run(
        ["docker", "compose", "exec", "-T", service, *command],
        cwd=ROOT, input=data, text=True, check=True, capture_output=True,
    ).stdout.strip()


def postgres(sql):
    return compose("postgres", "psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-U", "uzip", "-d", "uzip", data=sql)


def clickhouse(query, records=""):
    return compose("clickhouse", "clickhouse-client", "--password", "uzip", "--query", query, data=records)


def sql(value):
    if value is None:
        return "NULL"
    return "'" + str(value).replace("'", "''") + "'"


def uid(key):
    return str(uuid.uuid5(uuid.NAMESPACE_URL, "uzip.local/" + key))


def generate():
    statements = []
    clicks = []
    total = 0
    for i, (alias, destination, age, weight, end) in enumerate(CAMPAIGNS):
        link = uid(alias)
        created = NOW - age * DAY
        expired = NOW + end * DAY if isinstance(end, (int, float)) else None
        archived = NOW - (i % 12 + 3) * DAY if end == "archive" else None
        until = min(archived or NOW, expired or NOW, NOW)
        redirect = 301 if i % 4 == 2 else 302
        updated = archived or created
        if i % 5 == 1 and not archived:
            updated = created + (until - created) / 2
        statements.append(f"""INSERT INTO links(id,tenant_id,alias,destination,redirect_type,expires_at,archived_at,created_at,updated_at)
            VALUES('{link}','{TENANT}',{sql(alias)},{sql(destination)},{redirect},{sql(expired)},{sql(archived)},{sql(created)},{sql(updated)});""")
        actions = [("created", created)]
        if updated != created:
            actions.append(("archived" if archived else "updated", updated))
        for action, timestamp in actions:
            statements.append(f"""INSERT INTO audit_log(tenant_id,actor_id,action,resource_type,resource_id,metadata,created_at)
                VALUES('{TENANT}','{TENANT}','{action}','link','{link}',jsonb_build_object('label',{sql(alias)}),{sql(timestamp)});""")

        human = []
        for days_ago in range(age, -1, -1):
            date = NOW.replace(hour=0, minute=0, second=0) - days_ago * DAY
            if date >= until:
                continue
            # Working days, launches and weekly newsletter spikes have distinct profiles.
            rate = weight * (0.56 if date.weekday() >= 5 else 1)
            rate *= 1.7 if age - days_ago < 3 else 1
            rate *= 1.45 if days_ago in (2, 9, 16, 23, 30, 44) else 1
            rate *= 1 + 0.19 * math.sin((days_ago + i) / 3)
            visitors = []
            for n in range(round(rate * RNG.uniform(.7, 1.3))):
                hour = RNG.choices(range(24), weights=[2,1,1,1,2,4,6,7,8,8,7,7,6,6,8,9,8,7,6,6,5,4,3,2])[0]
                at = date + dt.timedelta(hours=hour, seconds=RNG.randrange(3600))
                if not created <= at < until:
                    continue
                event = uid(f"{alias}/{date.date()}/{n}")
                bot = RNG.random() < .035
                if visitors and RNG.random() < .22:
                    visitor, country, device, browser, system = RNG.choice(visitors)
                else:
                    visitor = uid("visitor/" + event).replace("-", "")
                    country = RNG.choices(COUNTRIES, [32,22,8,7,6,6,5,4,4,3,2,1])[0]
                    device, browser, system = RNG.choices(PROFILES,[24,22,17,12,10,8,4,3])[0]
                    visitors.append((visitor,country,device,browser,system))
                referrer = RNG.choices(REFERRERS, [24,20,18,13,9,7,6,3])[0]
                if not bot:
                    human.append(at)
                clicks.append(json.dumps({
                    "event_id": event, "occurred_at": at.strftime("%Y-%m-%d %H:%M:%S"),
                    "tenant_id": TENANT, "link_id": link, "alias": alias, "visitor_id": visitor,
                    "referrer": referrer, "country": country, "device": device, "browser": browser,
                    "os": system, "user_agent": "", "is_bot": int(bot),
                }, separators=(",", ":")))
        total += len(human)
        notified = bool(expired and expired <= NOW + DAY)
        statements.append(f"""INSERT INTO link_notification_targets(link_id,tenant_id,recipient_id,alias,expires_at,canceled,expiry_notified,click_count)
            VALUES('{link}','{TENANT}','{TENANT}',{sql(alias)},{sql(expired)},{bool(archived)},{notified},{min(1000, len(human))});""")
        notices = [("created", 0, created, None)]
        human.sort()
        for milestone in (100,1000):
            if len(human) >= milestone:
                notices.append(("click_milestone", milestone, human[milestone - 1], None))
        if notified:
            notices.append(("expiring", 0, expired - DAY, expired))
        # Mark all historical notifications delivered. Seeding must never send webhooks.
        for kind, milestone, timestamp, expiry in notices:
            statements.append(f"""INSERT INTO link_notifications(tenant_id,recipient_id,link_id,alias,kind,milestone,expires_at,created_at,delivered_at)
                VALUES('{TENANT}','{TENANT}','{link}',{sql(alias)},'{kind}',{milestone},{sql(expiry)},{sql(timestamp)},{sql(timestamp)});""")
    return "\n".join(statements), "\n".join(clicks) + "\n", total


def render_files(directory):
    """Build a PostgreSQL fixture for the Render image. Never contact a database."""
    directory.mkdir(parents=True, exist_ok=True)
    statements, events, _ = generate()
    (directory / "campaigns.sql").write_text(statements)
    fields = ("event_id", "tenant_id", "link_id", "occurred_at", "visitor_id",
              "country", "device", "browser", "os", "referrer")
    with gzip.open(directory / "clicks.csv.gz", "wt", newline="") as output:
        writer = csv.writer(output)
        for line in events.splitlines():
            row = json.loads(line)
            if not row["is_bot"]:
                writer.writerow([row[key] for key in fields])


def main():
    # Compose waits for the database, but the API creates its tenant on startup.
    for _ in range(30):
        if postgres(f"SELECT count(*) FROM tenants WHERE id='{TENANT}' AND slug='demo'") == "1":
            break
        time.sleep(1)
    else:
        raise SystemExit("Local demo tenant missing. Start Compose with development auth first.")
    if postgres(f"SELECT count(*) FROM links WHERE tenant_id='{TENANT}'") != "0" or clickhouse(
            f"SELECT count() FROM uzip.click_events WHERE tenant_id='{TENANT}'") != "0":
        print("Demo already contains data. No changes made.")
        return
    statements, events, total = generate()
    postgres("BEGIN;\n" + statements + "\nCOMMIT;")
    clickhouse("INSERT INTO uzip.click_events FORMAT JSONEachRow", events)
    actual = int(clickhouse(f"SELECT count() FROM uzip.click_events FINAL WHERE tenant_id='{TENANT}' AND is_bot=0"))
    if actual != total:
        raise SystemExit(f"Expected {total} human clicks, found {actual}")
    print(f"Loaded {len(CAMPAIGNS)} links and {actual:,} human clicks over 100 days, plus bot traffic.")


if __name__ == "__main__":
    try:
        if len(sys.argv) == 3 and sys.argv[1] == "--render":
            render_files(Path(sys.argv[2]))
        elif len(sys.argv) == 1:
            main()
        else:
            raise SystemExit("usage: seed-demo.py [--render DIRECTORY]")
    except subprocess.CalledProcessError as exc:
        raise SystemExit(exc.stderr) from exc
