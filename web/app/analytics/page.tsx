"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { ArrowLeft } from "lucide-react";
import { Traffic } from "../traffic";
import { useQuery } from "../query";

function Single({ id }: { id: string }) {
  const { data, loading, error } = useQuery<{ link?: { alias: string; destination: string } }>(
    "query Detail($id: ID!) { link(id: $id) { alias destination } }", { id }
  );
  return <>
    <Link href="/links" className="text-link"><ArrowLeft/>All links</Link>
    {loading ? <p role="status">Loading link…</p> : !data?.link ? <p role="alert">{error || "Link not found."}</p> : <>
      <header className="page-header"><div><h1>/{data.link.alias}</h1><p className="lede">{data.link.destination}</p></div>
        <Link className="secondary" href="/analytics">All traffic</Link>
      </header>
      <Traffic link={id}/>
    </>}
  </>;
}

export default function Analytics() {
  const id = useSearchParams().get("link");
  if (id) return <Single id={id}/>;
  return <>
    <header className="page-header"><h1>Analytics</h1><Link className="secondary" href="/links">Choose a link</Link></header>
    <Traffic/>
  </>;
}
