"use client";

import { createContext, useContext, useEffect, useState } from "react";

type Claims = {
  sub: string;
  email?: string;
  "custom:tenant_id"?: string;
  "custom:role"?: string;
};

type Runtime = { demo: boolean; redirectURL: string };

type AuthState = Runtime & {
  ready: boolean;
  admin: boolean;
  busy: boolean;
  authenticated: boolean;
  claims?: Claims;
  error: string;
  login: () => Promise<void>;
  logout: () => Promise<void>;
};

const AuthContext = createContext<AuthState | null>(null);


async function sessionAction(action: "login" | "logout") {
  const response = await fetch(`/api/session/${action}`, { method: "POST", signal: AbortSignal.timeout(10000) });
  const result = await response.json();
  if (!response.ok) throw new Error(result.error);
  window.location.assign(result.url);
}

export function AuthProvider({ children, demo, redirectURL }: Runtime & { children: React.ReactNode }) {
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const [claims, setClaims] = useState<Claims>();
  const [error, setError] = useState("");

  useEffect(() => {
    // Remove credentials written by the previous browser token flow.
    try {
      localStorage.removeItem("uzip_id_token");
      localStorage.removeItem("uzip_refresh_token");
    } catch {
      // Browser storage may be disabled.
    }
    const expired = () => setClaims(undefined);
    window.addEventListener("uzip:session-expired", expired);
    const controller = new AbortController();
    const params = new URLSearchParams(window.location.search);
    if (params.get("sign-in") === "failed") {
      setError("Sign-in failed or your workspace access is missing. Try signing in again.");
    }
    fetch("/api/session", { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]) })
      .then(async response => {
        if (response.ok) setClaims(await response.json());
        else if (response.status !== 401) throw new Error("Session is temporarily unavailable.");
      })
      .catch(() => { if (!controller.signal.aborted) setError("Session is temporarily unavailable."); })
      .finally(() => { if (!controller.signal.aborted) setReady(true); });
    return () => {
      controller.abort();
      window.removeEventListener("uzip:session-expired", expired);
    };
  }, []);

  async function act(action: "login" | "logout") {
    setBusy(true);
    setError("");
    try { await sessionAction(action); }
    catch (reason) {
      setError(reason instanceof Error ? reason.message : "Session unavailable.");
      setBusy(false);
    }
  }

  const role = claims?.["custom:role"];
  const admin = role === "admin" || role === "owner";
  return <AuthContext.Provider value={{
    demo, redirectURL, ready, busy, admin, authenticated: Boolean(claims), claims, error,
    login: () => act("login"), logout: () => act("logout"),
  }}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error("useAuth must be used inside AuthProvider");
  return value;
}
