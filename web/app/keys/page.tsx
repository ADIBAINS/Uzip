"use client";

import { FormEvent, useState } from "react";
import { Copy, KeyRound, Plus } from "lucide-react";
import { useAuth } from "../auth";
import { graphql } from "../api";
import { useQuery } from "../query";

type Key = { id: string; name: string; prefix: string; created_at: string; last_used_at?: string; revoked_at?: string };

export default function Keys() {
  return useAuth().admin ? <ManageKeys/> : <p role="alert">Only workspace administrators can manage API keys.</p>;
}

function ManageKeys() {
  const { demo } = useAuth();
  const { data, error, refresh, loading } = useQuery<{ apiKeys: Key[] }>(
    "query Keys { apiKeys { id name prefix created_at last_used_at revoked_at } }"
  );
  const [secret, setSecret] = useState("");
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  async function issue(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const name = String(new FormData(form).get("name")).trim();
    if (!name) { setMessage("Enter a key name."); return; }
    setMessage(""); setBusy(true); setCopied(false);
    try {
      const result = await graphql<{ createAPIKey: { secret: string } }>(
        "mutation Issue($name: String!) { createAPIKey(name: $name) { secret } }", { name }
      );
      setSecret(result.createAPIKey.secret);
      form.reset();
      refresh();
    } catch (e) { setMessage(e instanceof Error ? e.message : "Could not issue key."); }
    finally { setBusy(false); }
  }
  async function revoke(key: Key) {
    if (!window.confirm(`Revoke “${key.name}”? Applications using this key will lose access immediately.`)) return;
    setBusy(true); setMessage("");
    try {
      await graphql("mutation Revoke($id: ID!) { revokeAPIKey(id: $id) }", { id: key.id });
      setSecret("");
      refresh();
    } catch (e) { setMessage(e instanceof Error ? e.message : "Could not revoke key."); }
    finally { setBusy(false); }
  }
  return <>
    <header className="page-header"><div><h1>API keys</h1>
      <p className="lede">Use a bearer token to create and read links and query analytics.</p>
    </div></header>
    <section className="panel">
      <h2>Create a key</h2>
      {demo && <p className="empty">This workspace is shared. Use demo keys for testing only.</p>}
      {secret ? <div role="status">
        <p>Save this secret now. You won’t be able to see it again.</p>
        <code className="secret">{secret}</code>
        <div className="actions">
          <button onClick={async () => {
            try { await navigator.clipboard.writeText(secret); setCopied(true); }
            catch { setMessage("Select and copy the secret manually."); }
          }}><Copy/>{copied ? "Copied" : "Copy secret"}</button>
          <button className="secondary" onClick={() => { setSecret(""); setMessage(""); }}>Done</button>
        </div>
      </div> : <form className="inline" onSubmit={issue}>
        <label>Key name<input name="name" required maxLength={80} placeholder="e.g. Staging integration"/></label>
        <button disabled={busy}><Plus/>Create key</button>
      </form>}
      {message && <p className="error" role="alert">{message}</p>}
    </section>
    <section className="panel">
      <h2>Workspace keys</h2>
      {loading && <p role="status">Loading keys…</p>}
      {error && <p role="alert" className="error">{error}</p>}
      {data?.apiKeys.length === 0 && <p className="empty">No keys created yet.</p>}
      <div className="list">{data?.apiKeys.map(key => <article key={key.id}>
        <div className="entry"><span className="glyph"><KeyRound/></span><div>
          <strong>{key.name}</strong>
          <small>{key.prefix}… · Created {new Date(key.created_at).toLocaleDateString()} · {key.last_used_at ? `Last used ${new Date(key.last_used_at).toLocaleString()}` : "Never used"}</small>
        </div></div>
        {key.revoked_at ? <small>Revoked {new Date(key.revoked_at).toLocaleDateString()}</small> :
          <button className="secondary danger" onClick={() => revoke(key)} disabled={busy}>Revoke</button>}
      </article>)}</div>
    </section>
  </>;
}
