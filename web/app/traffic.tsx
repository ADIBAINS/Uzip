"use client";

import Link from "next/link";
import { useMemo, useState } from "react";
import { ArrowUpRight, Download, Link2, MousePointer2, RefreshCw, Users } from "lucide-react";
import { useQuery } from "./query";

type Point = { timestamp: string; clicks: number; unique_visitors: number };
type Volume = {
  analyticsSummary: { total_clicks: number; unique_visitors: number };
  analyticsTimeseries: Point[];
};
type Breakdown = { name: string; clicks: number };
const utcDay = 86400000;
const dayLabel = new Intl.DateTimeFormat(undefined, { timeZone: "UTC", month: "short", day: "numeric" });
const dimensions = ["Device", "Browser", "Country", "OS", "Referrer"];

function dailySeries(points: Point[], start: number, days: number) {
  const byDay = new Map(points.map(p => [p.timestamp.slice(0, 10), p]));
  return Array.from({ length: days }, (_, i) => {
    const timestamp = new Date(start + i * utcDay).toISOString().slice(0, 10);
    return { timestamp, clicks: byDay.get(timestamp)?.clicks ?? 0, unique_visitors: byDay.get(timestamp)?.unique_visitors ?? 0 };
  });
}

function TrafficChart({ rows }: { rows: Point[] }) {
  const [hover, setHover] = useState<number>();
  const peak = Math.max(1, ...rows.map(p => p.clicks));
  const active = rows[hover ?? rows.length - 1] || rows.at(-1)!;
  const csv = ["date_utc,clicks,unique_visitors", ...rows.map(r => [r.timestamp, r.clicks, r.unique_visitors].join(","))].join("\n");
  return <section className="panel">
    <div className="section-title"><h2>Click activity</h2>
      <a className="secondary" href={`data:text/csv;charset=utf-8,${encodeURIComponent(csv)}`} download={`uzip-${rows[0].timestamp}.csv`}><Download/>Export CSV</a>
    </div>
    <div className="chart-details">
      <strong>{dayLabel.format(new Date(active.timestamp))} UTC</strong>
      <span>{active.clicks.toLocaleString()} clicks</span><span>{active.unique_visitors.toLocaleString()} visitors</span>
    </div>
    <div className="plot" onMouseLeave={() => setHover(undefined)} onBlur={() => setHover(undefined)}>
      <div className="axis"><span>{peak.toLocaleString()}</span><span>0</span></div>
      {rows.map(({ timestamp, clicks, unique_visitors }, i) => (
        <button type="button" className="bar" key={timestamp} onFocus={() => setHover(i)} onMouseEnter={() => setHover(i)} onClick={() => setHover(i)}
          aria-label={`${timestamp} UTC, ${clicks} clicks, ${unique_visitors} visitors`}>
          <span style={{ height: clicks ? `${Math.max(2, clicks / peak * 100)}%` : "2px" }} className={clicks ? "volume" : ""}/>
          {(i === 0 || i === rows.length - 1 || (i % Math.ceil(rows.length / 4) === 0 && i < rows.length - 2)) && <small>{dayLabel.format(new Date(timestamp))}</small>}
        </button>
      ))}
    </div>
    {peak === 1 && !rows.some(p => p.clicks) && <p className="empty">No human clicks recorded for this period.</p>}
  </section>;
}

function Sources({ link, from, to }: { link?: string; from: string; to: string }) {
  const [dimension, setDimension] = useState("Device");
  const { data, error, loading } = useQuery<{ analyticsBreakdown: Breakdown[] }>(`
    query Sources($id: ID, $dimension: AnalyticsDimension!, $from: String!, $to: String!) {
      analyticsBreakdown(linkId: $id, dimension: $dimension, from: $from, to: $to) { name clicks }
    }`, { id: link, dimension: dimension.toUpperCase(), from, to });
  return <section className="panel">
    <div className="section-title">
      <h2>Traffic breakdown</h2>
      <select aria-label="Breakdown" value={dimension} onChange={e => setDimension(e.target.value)}>
        {dimensions.map(label => <option key={label}>{label}</option>)}
      </select>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {loading && <p role="status">Loading breakdown…</p>}
    {data?.analyticsBreakdown.length === 0 && <p className="empty">No traffic for this period.</p>}
    {data?.analyticsBreakdown.map(entry => <div className="breakdown" key={entry.name}>
      <span>{entry.name}</span>
      <meter value={entry.clicks} max={data.analyticsBreakdown[0].clicks}>{entry.clicks}</meter>
      <strong>{entry.clicks.toLocaleString()}</strong>
    </div>)}
  </section>;
}

function Inventory() {
  const { data, error } = useQuery<{ linkStats: { active: number; expired: number; archived: number } }>(
    "query Inventory { linkStats { active expired archived } }"
  );
  return <Link className="metric accent" href="/links">
    <span><Link2/>Active links<ArrowUpRight/></span>
    <strong>{data?.linkStats.active.toLocaleString() ?? "—"}</strong>
    <small>{data ? `${data.linkStats.expired} expired · ${data.linkStats.archived} archived` : error || "Loading…"}</small>
  </Link>;
}

export function Traffic({ overview = false, link }: { overview?: boolean; link?: string }) {
  const [days, setDays] = useState(30);
  const [now, setNow] = useState(() => Date.now());
  const start = Math.floor(now / utcDay) * utcDay - (days - 1) * utcDay;
  const from = new Date(start).toISOString();
  const to = new Date(now).toISOString();
  const { data, error, loading } = useQuery<Volume>(`
    query Traffic($id: ID, $from: String!, $to: String!) {
      analyticsSummary(linkId: $id, from: $from, to: $to) { total_clicks unique_visitors }
      analyticsTimeseries(linkId: $id, interval: DAY, from: $from, to: $to) { timestamp clicks unique_visitors }
    }`, { id: link, from, to });
  const rows = useMemo(() => dailySeries(data?.analyticsTimeseries ?? [], start, days), [data, start, days]);
  return <>
    <div className="toolbar">
      <span>Human traffic · UTC</span>
      <div className="actions">
        <select aria-label="Date range" value={days} onChange={e => {setDays(Number(e.target.value));setNow(Date.now());}}>
          {[7, 14, 30, 90].map(d => <option key={d} value={d}>Last {d} days</option>)}
        </select>
        <button className="icon" disabled={loading} title="Refresh traffic" aria-label="Refresh traffic" onClick={() => setNow(Date.now())}><RefreshCw/></button>
      </div>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    <section className={overview ? "metrics" : "metrics pair"}>
      <article className="metric"><span><MousePointer2/>Total clicks</span>
        <strong>{data?.analyticsSummary.total_clicks.toLocaleString() ?? "—"}</strong><small>Known bots excluded</small>
      </article>
      <article className="metric"><span><Users/>Unique visitors</span>
        <strong>{data?.analyticsSummary.unique_visitors.toLocaleString() ?? "—"}</strong><small>Identifiers reset daily</small>
      </article>
      {overview && <Inventory/>}
    </section>
    {loading && <div className="panel placeholder" role="status">Loading traffic…</div>}
    {data && <TrafficChart rows={rows}/>}
    {!overview && <Sources link={link} from={from} to={to}/>}
  </>;
}
