"use client";

import { KeyRound, Link2, RefreshCw } from "lucide-react";
import { useAuth } from "../auth";
import { useQuery } from "../query";

type Entry = {
  id: string;
  actor_id?: string;
  resource_type: string;
  action: string;
  label: string;
  created_at: string;
};

export default function Activity() {
  return useAuth().admin ? <History/> : <p role="alert">Only workspace administrators can view the activity log.</p>;
}

function History() {
  const { claims } = useAuth();
  const { data, error, loading, refresh } = useQuery<{ activity: Entry[] }>(
    "query History { activity { id actor_id resource_type action label created_at } }"
  );
  return <>
    <header className="page-header">
      <div><h1>Activity log</h1><p className="lede">The last 50 changes to workspace links and API keys.</p></div>
      <button className="secondary" onClick={refresh} disabled={loading}><RefreshCw/>Refresh</button>
    </header>
    <section className="panel">
      {error && <p role="alert" className="error">{error}</p>}
      {loading && <p role="status">Loading changes…</p>}
      {data?.activity.length === 0 && <p className="empty">No changes recorded yet.</p>}
      <div className="list">{data?.activity.map(item => {
        const key = item.resource_type === "api_key";
        return <article key={item.id}>
          <div className="entry">
            <span className="glyph">{key ? <KeyRound/> : <Link2/>}</span>
            <div><strong>{key ? "API key" : "Link"} {item.action} · {item.label}{key && "…"}</strong>
              <small title={item.actor_id}>By {item.actor_id === claims?.sub ? "you" : item.actor_id || "unknown actor"}</small>
            </div>
          </div>
          <time dateTime={item.created_at}>{new Date(item.created_at).toLocaleString()}</time>
        </article>;
      })}</div>
    </section>
  </>;
}
