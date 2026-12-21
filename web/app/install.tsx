"use client";

import { useEffect, useRef, useState } from "react";
import { Download, X } from "lucide-react";

type InstallEvent = Event & { prompt: () => Promise<{ outcome: "accepted" | "dismissed" }> };

export function useInstall() {
  const [prompt, setPrompt] = useState<InstallEvent>();
  const [installed, setInstalled] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    if (process.env.NODE_ENV === "production" && "serviceWorker" in navigator) {
      navigator.serviceWorker.register("/sw.js", { updateViaCache: "none" })
        .catch(error => console.warn("Offline support unavailable", error));
    }
    const capture = (event: Event) => {
      event.preventDefault();
      setPrompt(event as InstallEvent);
    };
    const finish = () => setInstalled(true);
    if (window.matchMedia("(display-mode: standalone)").matches ||
        (navigator as Navigator & { standalone?: boolean }).standalone) finish();
    window.addEventListener("beforeinstallprompt", capture);
    window.addEventListener("appinstalled", finish);
    return () => {
      window.removeEventListener("beforeinstallprompt", capture);
      window.removeEventListener("appinstalled", finish);
    };
  }, []);

  async function install() {
    if (prompt) {
      setPrompt(undefined);
      try {
        if ((await prompt.prompt()).outcome === "accepted") setInstalled(true);
        return;
      } catch { /* The browser may have expired the one-use prompt. */ }
    }
    dialog.current?.showModal();
  }

  if (installed) return null;
  return <>
    <button className="secondary install" onClick={install}><Download/>Install app</button>
    <dialog className="install-guide" ref={dialog} aria-labelledby="install-heading">
      <div className="section-title">
        <h2 id="install-heading">Install Uzip</h2>
        <button className="icon" aria-label="Close" onClick={() => dialog.current?.close()}><X/></button>
      </div>
      <strong>iPhone and iPad</strong>
      <p>In Safari, tap Share, then Add to Home Screen. Turn on Open as Web App if shown, then tap Add.</p>
      <strong>Android</strong>
      <p>In Chrome, open the ⋮ menu and choose Add to Home screen, then Install.</p>
      <strong>Desktop</strong>
      <p>Look for the install icon in the address bar in Chrome or Edge.</p>
    </dialog>
  </>;
}
