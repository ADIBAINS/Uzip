"use client";

import Link from "next/link";
import { ArrowRight, ChartNoAxesColumn, Link2, Plus } from "lucide-react";
import { Traffic } from "./traffic";
import { useQuery } from "./query";

type Recent = { id: string; alias: string; destination: string; archived_at?: string; expires_at?: string };

export default function Home() {
  const { data, error, loading } = useQuery<{ links: Recent[] }>(
    "query Recent { links(limit: 5) { id alias destination archived_at expires_at } }"
  );
  return <>
    <header className="page-header">
      <h1>Overview</h1>
      <Link className="button" href="/links?create=1"><Plus/>New link</Link>
    </header>
    <Traffic overview/>
    <section className="panel">
      <div className="section-title">
        <h2>Recent links</h2>
        <Link className="text-link" href="/links">View all <ArrowRight/></Link>
      </div>
      {loading && <p role="status">Loading links…</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {data?.links.length === 0 && <p className="empty">Your newest links will appear here. <Link href="/links?create=1">Create a link</Link></p>}
      <div className="list">{data?.links.map(link => <article key={link.id}>
        <div className="entry"><span className="glyph"><Link2/></span><div className="link-details">
          <strong>/{link.alias}</strong><p>{link.destination}</p>
        </div></div>
        <div className="actions">
          <small>{link.archived_at ? "Archived" : link.expires_at && Date.parse(link.expires_at) <= Date.now() ? "Expired" : "Active"}</small>
          <Link className="icon" href={`/analytics?link=${link.id}`} aria-label={`Analytics for /${link.alias}`}><ChartNoAxesColumn/></Link>
        </div>
      </article>)}</div>
    </section>
  </>;
}
