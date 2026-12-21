"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Activity, ArrowUpRight, Bell, ChartNoAxesCombined, KeyRound, LayoutGrid, Link2, LogOut, Menu, X } from "lucide-react";
import { useAuth } from "./auth";

const items = [
  { href: "/", label: "Overview", icon: LayoutGrid },
  { href: "/links", label: "Links", icon: Link2 },
  { href: "/analytics", label: "Analytics", icon: ChartNoAxesCombined },
  { href: "/notifications", label: "Notifications", icon: Bell },
];
const adminItems = [
  { href: "/activity", label: "Activity log", icon: Activity },
  { href: "/keys", label: "API keys", icon: KeyRound },
];

export function Brand() {
  return <Link href="/" className="brand" aria-label="Uzip overview"><span><Link2 size={25} strokeWidth={2.6}/></span>Uzip</Link>;
}

export function Shell({ children }: { children: React.ReactNode }) {
  const auth = useAuth();
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const menu = useRef<HTMLButtonElement>(null);
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    function close(event: KeyboardEvent) {
      if (event.key === "Escape" && open) { setOpen(false); menu.current?.focus(); }
    }
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [open]);

  if (!auth.ready) return <main className="welcome"><Brand/><p role="status">Loading workspace…</p></main>;
  if (!auth.authenticated) return <main className="welcome">
    <Brand/>
    <section className="welcome-body">
      <div>
        <p className="eyebrow">Link management</p>
        <h1>Short links.<br/><em>Clear signals.</em></h1>
        <p className="lede">Create short URLs, share QR codes and see which links bring people back.</p>
        {auth.error && <p className="error" role="alert">{auth.error}</p>}
        <button onClick={auth.login} disabled={auth.busy}>{auth.busy ? "Signing in…" : auth.demo ? "Enter demo workspace" : "Sign in with Cognito"} <ArrowUpRight size={19}/></button>
        <small>{auth.demo ? "Shared demo. Use public URLs only." : "Use your organization account to continue."}</small>
      </div>
      <svg className="route-art" viewBox="0 0 420 420" aria-hidden="true">
        <defs>
          <pattern id="dots" width="16" height="16" patternUnits="userSpaceOnUse"><circle cx="8" cy="8" r="1" opacity=".23"/></pattern>
          <path id="route" d="M-12 100 H242 A49 49 0 0 1 242 198 H154 A49 49 0 0 0 154 296 H435"/>
        </defs>
        <rect width="420" height="420" fill="var(--lime)"/>
        <rect width="420" height="420" fill="url(#dots)"/>
        <g fill="none" stroke="var(--color-accent-ink)">
          <use href="#route" strokeWidth="42"/>
          <use href="#route" strokeWidth="2" stroke="var(--lime)" strokeDasharray="8 10"/>
          <path d="M240 355 362 233 M287 233H362V308" strokeWidth="35" />
        </g>
        <g transform="translate(55 57) rotate(-12 43 43)">
          <rect width="86" height="86" rx="21" fill="var(--paper)" stroke="var(--color-accent-ink)" strokeWidth="3"/>
          <Link2 x="12" y="12" width="62" height="62" color="var(--ink)" transform="rotate(-32 43 43)"/>
        </g>
      </svg>
    </section>
  </main>;

  function navItem({ href, label, icon: Icon }: typeof items[number]) {
    return <Link key={href} href={href} onClick={() => setOpen(false)} aria-current={pathname === href ? "page" : undefined}>
      <Icon size={18}/>{label}
    </Link>;
  }

  const email = auth.claims?.email || "Workspace member";
  return (
    <div className="workspace">
      <a className="skip-link" href="#main-content">Skip to content</a>
      <aside className={open ? "sidebar open" : "sidebar"}>
        <div className="sidebar-top">
          <Brand/>
          <button ref={menu} className="menu-button icon" onClick={() => setOpen(value => !value)} aria-expanded={open} aria-label="Toggle navigation">
            {open ? <X/> : <Menu/>}
          </button>
        </div>
        <nav aria-label="Main navigation">
          <p className="eyebrow">{auth.demo ? "Demo workspace" : "Workspace"}</p>
          {items.map(navItem)}
          {auth.admin && <><p className="eyebrow">Manage</p>{adminItems.map(navItem)}</>}
        </nav>
        <div className="tenant">
          <span className="avatar">{email[0].toUpperCase()}</span>
          <div><strong title={email}>{email}</strong><small>{auth.claims?.["custom:role"] ?? "Member"}</small></div>
          <button className="icon" onClick={auth.logout} disabled={auth.busy} aria-label="Sign out" title="Sign out"><LogOut size={17}/></button>
        </div>
      </aside>
      {open && <button className="backdrop" onClick={() => setOpen(false)} aria-label="Close navigation"/>}
      <main id="main-content" tabIndex={-1} inert={open}>
        {auth.error && <p className="error" role="alert">{auth.error}</p>}
        {children}
      </main>
    </div>
  );
}
