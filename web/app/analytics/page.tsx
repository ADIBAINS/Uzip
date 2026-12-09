"use client";

import { useEffect, useState } from "react";
import { graphql } from "../api";
import { AuthGuard } from "../auth";

type Summary = { total_clicks: number; unique_visitors: number };
type Point = { timestamp: string; clicks: number; unique_visitors: number };

const dayLabel = new Intl.DateTimeFormat(undefined, { timeZone: "UTC", month: "short", day: "numeric" });
const fullDate = new Intl.DateTimeFormat(undefined, { timeZone: "UTC" });

export default function Analytics() {
  return <AuthGuard><AnalyticsDashboard /></AuthGuard>;
}

function AnalyticsDashboard() {
  const [summary, setSummary] = useState<Summary>();
  const [points, setPoints] = useState<Point[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    graphql<{ analyticsSummary: Summary; analyticsTimeseries: Point[] }>(`
      query AnalyticsDashboard {
        analyticsSummary { total_clicks unique_visitors }
        analyticsTimeseries(interval: DAY) { timestamp clicks unique_visitors }
      }
    `).then(result => {
      setSummary(result.analyticsSummary);
      setPoints(result.analyticsTimeseries);
    }).catch(reason => setError(reason.message)).finally(() => setLoading(false));
  }, []);
  const max = Math.max(1, ...points.map(point => point.clicks));
  return (
    <>
      <header className="page-header"><div><p className="eyebrow">Last 30 days</p><h1>Analytics</h1><p className="lede">Human traffic only; identified bots are excluded.</p></div></header>
      {error && <p className="error" role="alert">{error}</p>}
      <section className="grid two"><article className="metric"><span>Total clicks</span><strong>{loading ? "—" : summary?.total_clicks.toLocaleString() ?? "—"}</strong></article><article className="metric"><span>Unique visitors</span><strong>{loading ? "—" : summary?.unique_visitors.toLocaleString() ?? "—"}</strong></article></section>
      <section className="panel"><div className="section-title"><div><p className="eyebrow">Daily volume</p><h2>Click activity</h2></div></div>
        {loading ? <div className="chart-skeleton"/> : points.length ? <div className="chart" role="img" aria-label="Daily clicks for the last 30 days">{points.map((point, index) => <div className="bar-column" key={point.timestamp}><span className="bar-value">{point.clicks}</span><i title={`${fullDate.format(new Date(point.timestamp))}: ${point.clicks} clicks`} style={{height: `${Math.max(5, point.clicks/max*100)}%`}}/><small>{index === 0 || index === points.length - 1 || index % 7 === 0 ? dayLabel.format(new Date(point.timestamp)) : ""}</small></div>)}</div> : <p className="empty">Analytics will appear after links receive traffic.</p>}
      </section>
    </>
  );
}
