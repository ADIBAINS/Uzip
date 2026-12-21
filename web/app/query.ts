"use client";

import { useEffect, useState } from "react";
import { graphql } from "./api";

export function useQuery<T>(query: string, variables: Record<string, unknown> = {}) {
  const key = JSON.stringify(variables);
  const [revision, reload] = useState(0);
  const [state, set] = useState<{ data?: T; error?: string; loading: boolean }>({ loading: true });
  useEffect(() => {
    const controller = new AbortController();
    set({ loading: true });
    graphql<T>(query, JSON.parse(key), controller.signal).then(data => {
      if (!controller.signal.aborted) set({ data, loading: false });
    }).catch(error => {
      if (!controller.signal.aborted) set({ error: error.message, loading: false });
    });
    return () => controller.abort();
  }, [query, key, revision]);
  return { ...state, refresh: () => reload(n => n + 1) };
}
