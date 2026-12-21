"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Activity, ArrowUpRight, Bell, ChartNoAxesCombined, KeyRound, LayoutGrid, Link2, LogOut, Menu, X } from "lucide-react";
import { useInstall } from "./install";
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
  return <Link href="/" className="brand" aria-label="Uzip overview"><img src="/link-64.png" alt="" width="36" height="36"/>Uzip</Link>;
}

export function Shell({ children }: { children: React.ReactNode }) {
  const auth = useAuth();
  const install = useInstall();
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

  if (!auth.ready) return <main className="splash">
    <img src="/link-192.png" width="112" height="112" alt="Uzip"/>
    <div role="status" aria-label="Loading workspace"/>
  </main>;
  if (!auth.authenticated) return <main className="welcome">
    <header><Brand/>{install}</header>
    <section className="welcome-body">
      <div className="pitch">
        <h1>Short links.<br/><span>Clear signals.</span></h1>
        <p>Share a short URL or QR code. See where clicks come from and which links bring people back.</p>
        {auth.error && <p className="error" role="alert">{auth.error}</p>}
        <button className="enter" onClick={auth.login} disabled={auth.busy}>
          {auth.busy ? "Signing in…" : auth.demo ? "Enter demo workspace" : "Sign in with Cognito"} <ArrowUpRight/>
        </button>
        <small>{auth.demo ? "Shared demo. Use public URLs only." : "Use your organization account to continue."}</small>
      </div>
      <div className="link-art" aria-hidden="true">
        <img src="/links.webp" alt="" width="960" height="960" fetchPriority="high"/>
      </div>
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
        {install}
        <div className="tenant">
          <span className="avatar">{email[0].toUpperCase()}</span>
          <div><strong title={email}>{email}</strong><small>{auth.claims?.["custom:role"] ?? "Member"}</small></div>
          <button className="icon" onClick={auth.logout} disabled={auth.busy} aria-label="Sign out" title="Sign out"><LogOut size={17}/></button>
        </div>
      </aside>
      {!open && <nav className="dock" aria-label="Quick navigation">{items.map(navItem)}</nav>}
      {open && <button className="backdrop" onClick={() => setOpen(false)} aria-label="Close navigation"/>}
      <main id="main-content" tabIndex={-1} inert={open}>
        {auth.error && <p className="error" role="alert">{auth.error}</p>}
        {children}
      </main>
    </div>
  );
}
