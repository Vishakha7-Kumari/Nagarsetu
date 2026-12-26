"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { IndianRupee, RadioTower } from "lucide-react";
import { API_URL, getHealth, getStats, listTickets, rupees } from "@/lib/api";
import type { Ticket } from "@/lib/types";

interface Telemetry {
  tickets: Ticket[];
  online: boolean;
  mode: "gemini" | "offline" | null;
  authRequired: boolean;
  saved: number;
  hasMore: boolean;
  loadMore: () => void;
  refresh: () => Promise<void>;
}

const Context = createContext<Telemetry>({
  tickets: [], online: false, mode: null, authRequired: false, saved: 0, hasMore: false,
  loadMore: () => {}, refresh: async () => {},
});

export const useTelemetry = () => useContext(Context);

export function TelemetryProvider({ children }: { children: React.ReactNode }) {
  const [data, setData] = useState({
    tickets: [] as Ticket[], mode: null as Telemetry["mode"], authRequired: false, saved: 0, hasMore: false,
  });
  const [online, setOnline] = useState(false);
  const [pages, setPages] = useState(1);
  const latest = useRef(0);

  const refresh = useCallback(async () => {
    const run = ++latest.current;
    try {
      const [health, stats] = await Promise.all([getHealth(), getStats()]);
      const tickets: Ticket[] = [];
      let cursor = "";
      for (let page = 0; page < pages; page++) {
        const next = await listTickets(cursor);
        tickets.push(...next.tickets);
        cursor = next.next_cursor;
        if (!cursor) break;
      }
      if (run !== latest.current) return; // a newer refresh has started
      setData({
        tickets, mode: health.llm_mode, authRequired: health.auth_required,
        saved: stats.saved_inr, hasMore: cursor !== "",
      });
      setOnline(true);
    } catch {
      if (run === latest.current) setOnline(false);
    }
  }, [pages]);

  // The server announces changes; the slow timer only covers a missed one.
  useEffect(() => {
    void refresh();
    const source = new EventSource(`${API_URL}/api/events`);
    source.onmessage = () => void refresh();
    source.onerror = () => setOnline(false);
    const timer = setInterval(refresh, 30_000);
    return () => {
      source.close();
      clearInterval(timer);
    };
  }, [refresh]);

  const loadMore = useCallback(() => setPages((n) => n + 1), []);

  return <Context.Provider value={{ ...data, online, loadMore, refresh }}>{children}</Context.Provider>;
}

export function TelemetryHeader() {
  const { online, mode, saved } = useTelemetry();

  return (
    <header className="flex flex-wrap items-center justify-between gap-3 border-b border-line bg-surface px-4 py-3">
      <h1 className="flex items-center gap-2 font-mono text-base font-semibold tracking-tight">
        <RadioTower className="size-5 text-leaf" aria-hidden />
        NagarSetu <span className="text-muted">{"//"}</span> Civic Swarm OS
      </h1>
      <div className="flex flex-wrap items-center gap-4 font-mono text-xs">
        {mode === "offline" && (
          <span className="rounded border border-marigold/40 bg-marigold-soft px-2 py-1 text-marigold">
            OFFLINE MODEL: keyword rules, not Gemini
          </span>
        )}
        <span className="flex items-center gap-2" role="status">
          <span className={`size-2 rounded-full ${online ? "bg-leaf" : "bg-brick"}`} />
          {online ? "API connected" : "API unreachable"}
        </span>
        <span className="flex items-center gap-1 rounded-lg border border-leaf/30 bg-leaf-soft px-3 py-1.5 text-leaf">
          <IndianRupee className="size-3.5" aria-hidden />
          Saved under DLP warranty: <strong>{rupees(saved)}</strong>
        </span>
      </div>
    </header>
  );
}
