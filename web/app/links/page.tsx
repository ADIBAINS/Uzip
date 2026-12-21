"use client";

import Link from "next/link";
import { FormEvent, useEffect, useRef, useState } from "react";
import { useSearchParams, useRouter } from "next/navigation";
import { QRCodeSVG } from "qrcode.react";
import { Archive, ChartNoAxesColumn, Check, Copy, Download, Link2, Pencil, Plus, QrCode, Search, X } from "lucide-react";
import { graphql } from "../api";
import { useAuth } from "../auth";
import { useQuery } from "../query";

type Record = {
  id: string; alias: string; destination: string; redirect_type: number;
  updated_at: string; created_at: string; archived_at?: string; expires_at?: string;
};
const pageSize = 20;

function localTime(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}

function Dialog({ title, close, children }: { title: string; close: () => void; children: React.ReactNode }) {
  const el = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = el.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog ref={el} onCancel={event => { event.preventDefault(); close(); }} aria-labelledby="dialog-title">
    <div className="section-title"><h2 id="dialog-title">{title}</h2><button className="icon" aria-label="Close" onClick={close}><X/></button></div>
    {children}
  </dialog>;
}

function Editor({ link, close, saved }: { link?: Record; close: () => void; saved: (message: string) => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    setBusy(true); setError("");
    try {
      const expiry = String(fields.get("expires_at"));
      const input = {
        destination: String(fields.get("destination")).trim(),
        redirect_type: Number(fields.get("redirect_type")),
        expires_at: expiry ? expiry === localTime(link?.expires_at) ? link?.expires_at : new Date(expiry).toISOString() : null,
      };
      if (link) {
        await graphql("mutation Edit($id: ID!, $input: UpdateLinkInput!) { updateLink(id: $id, input: $input) { id } }",
          { id: link.id, input: { ...input, updated_at: link.updated_at } });
        saved(`Updated /${link.alias}`);
      } else {
        const result = await graphql<{ createLink: { short_url: string } }>(
          "mutation Create($input: CreateLinkInput!) { createLink(input: $input) { short_url } }",
          { input: { ...input, alias: String(fields.get("alias")).trim() } });
        saved(`Created ${result.createLink.short_url}`);
      }
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not save link."); }
    finally { setBusy(false); }
  }
  return <Dialog title={link ? `Edit /${link.alias}` : "Create a short link"} close={() => { if (!busy) close(); }}>
    <form className="editor" onSubmit={submit}>
      <label>Destination URL<input autoFocus type="url" required maxLength={8192} name="destination" placeholder="https://example.com/launch" defaultValue={link?.destination}/></label>
      {!link && <label>Custom alias<input name="alias" pattern="(?:[a-zA-Z0-9_]|-){3,64}" maxLength={64}
        title="3–64 letters, numbers, hyphens or underscores" placeholder="Leave blank to generate one"/></label>}
      <label>Redirect type<select name="redirect_type" defaultValue={link?.redirect_type ?? 302}>
        <option value={302}>302 · Temporary</option><option value={301}>301 · Permanent</option>
      </select></label>
      <label>Expires at<input type="datetime-local" name="expires_at" defaultValue={localTime(link?.expires_at)}/>
        <small>Local time. Leave blank for no expiry.</small>
      </label>
      {error && <p role="alert" className="error">{error}</p>}
      <div className="actions"><button disabled={busy}>{busy ? "Saving…" : link ? "Save changes" : "Create link"}</button>
        <button className="secondary" type="button" disabled={busy} onClick={close}>Cancel</button></div>
    </form>
  </Dialog>;
}

function Code({ url, close }: { url: string; close: () => void }) {
  const svg = useRef<SVGSVGElement>(null);
  function download() {
    const blob = new Blob([new XMLSerializer().serializeToString(svg.current!)], { type: "image/svg+xml" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${url.split("/").at(-1)}.svg`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }
  return <Dialog title="Share QR code" close={close}>
    <div className="qr">
      <QRCodeSVG ref={svg} value={url} marginSize={4} size={256} level="M" title={url}/>
      <strong>{url}</strong>
      <button onClick={download}><Download/>Download SVG</button>
    </div>
  </Dialog>;
}

export default function Links() {
  const { admin, redirectURL } = useAuth();
  const router = useRouter();
  const params = useSearchParams();
  const [editor, setEditor] = useState<Record | "create" | null>(params.has("create") ? "create" : null);
  const [qr, setQR] = useState("");
  const [search, setSearch] = useState("");
  const [term, setTerm] = useState("");
  const [offset, setOffset] = useState(0);
  const [copied, setCopied] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [failure, setFailure] = useState("");
  const { data, error, refresh, loading } = useQuery<{ links: Record[] }>(`
    query Find($query: String, $offset: Int!, $limit: Int!) {
      links(query: $query, offset: $offset, limit: $limit) {
        id alias destination redirect_type expires_at archived_at created_at updated_at
      }
    }
  `, { query: term, offset, limit: pageSize + 1 });
  function closeEditor() {
    setEditor(null);
    if (params.has("create")) router.replace("/links");
    refresh();
  }
  async function copy(url: string) {
    try { await navigator.clipboard.writeText(url); }
    catch { setFailure("Select the URL to copy it manually."); return; }
    setCopied(url);
    setTimeout(() => setCopied(value => value === url ? "" : value), 1600);
  }
  async function archive(link: Record) {
    if (!window.confirm(`Archive “${link.alias}”? Its short URL will stop redirecting.`)) return;
    setBusy(true); setFailure(""); setNotice("");
    try {
      await graphql("mutation Archive($id: ID!) { archiveLink(id: $id) }", { id: link.id });
      setNotice(`Archived /${link.alias}`);
    } catch (e) { setFailure(e instanceof Error ? e.message : "Could not archive link."); }
    finally { setBusy(false); refresh(); }
  }
  return <>
    <header className="page-header"><h1>Links</h1><button onClick={() => setEditor("create")}><Plus/>New link</button></header>
    {editor && <Editor link={editor === "create" ? undefined : editor} close={closeEditor} saved={message => {
      setSearch(""); setTerm(""); setOffset(0); setNotice(message); setFailure(""); closeEditor();
    }}/>}
    {qr && <Code url={qr} close={() => setQR("")}/>}
    <section className="panel">
      <form className="inline" role="search" onSubmit={e => {
        e.preventDefault(); setOffset(0); setTerm(search.trim()); setNotice(""); refresh();
      }}>
        <label className="search"><Search/><input type="search" value={search} onChange={e => setSearch(e.target.value)} placeholder="Search by alias or destination" aria-label="Search links"/></label>
        <button className="secondary">Search</button>
      </form>
      {(failure || error) && <p role="alert" className="error">{failure || error}</p>}
      <p role="status" className="notice">{copied ? "Short URL copied" : notice}</p>
      {loading && <p role="status">Loading links…</p>}
      {data?.links.length === 0 && <p className="empty">{term ? "No matching links. Try a different search." : "Create your first short link to share it here."}</p>}
      <div className="list">{data?.links.slice(0, pageSize).map(link => {
        const url = new URL(`${redirectURL.replace(/\/$/, "")}/${link.alias}`, window.location.origin).href;
        const expired = !!link.expires_at && Date.parse(link.expires_at) <= Date.now();
        const active = !link.archived_at && !expired;
        return <article key={link.id}>
          <div className="entry"><span className="glyph"><Link2/></span>
            <div className="link-details">
              {active ? <a href={url} target="_blank" rel="noreferrer">{url}</a> : <strong>{url}</strong>}
              <p title={link.destination}>{link.destination}</p>
              <small>{link.archived_at ? "Archived" : expired ? "Expired" : link.expires_at ? `Expires ${new Date(link.expires_at).toLocaleString()}` : "Active"} · {link.redirect_type} · Created {new Date(link.created_at).toLocaleDateString()}</small>
            </div>
          </div>
          <div className="actions">
            {active && <>
              <button className="icon" title="Copy short URL" aria-label={`Copy /${link.alias}`} onClick={() => copy(url)}>{copied === url ? <Check/> : <Copy/>}</button>
              <button className="icon" title="Share QR code" aria-label={`QR code for /${link.alias}`} onClick={() => setQR(url)}><QrCode/></button>
            </>}
            <Link className="icon" href={`/analytics?link=${link.id}`} title="View analytics" aria-label={`Analytics for /${link.alias}`}><ChartNoAxesColumn/></Link>
            {admin && !link.archived_at && <>
              <button className="icon" title="Edit" aria-label={`Edit /${link.alias}`} onClick={() => setEditor(link)}><Pencil/></button>
              <button className="icon danger" title="Archive" aria-label={`Archive /${link.alias}`} disabled={busy} onClick={() => archive(link)}><Archive/></button>
            </>}
          </div>
        </article>;
      })}</div>
      <div className="pagination">
        <button className="secondary" disabled={loading || offset === 0} onClick={() => setOffset(offset - pageSize)}>Previous</button>
        <small>Page {offset / pageSize + 1}</small>
        <button className="secondary" disabled={!data || data.links.length <= pageSize} onClick={() => setOffset(offset + pageSize)}>Next</button>
      </div>
    </section>
  </>;
}
