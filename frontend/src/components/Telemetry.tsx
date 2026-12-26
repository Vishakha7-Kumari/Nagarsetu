"use client";

import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { IndianRupee, RadioTower } from "lucide-react";
import { getHealth, listTickets, rupees } from "@/lib/api";
import type { Ticket } from "@/lib/types";

interface Telemetry {
  tickets: Ticket[];
  online: boolean;
  mode: "gemini" | "offline" | null;
  refresh: () => Promise<void>;
}

const Context = createContext<Telemetry>({ tickets: [], online: false, mode: null, refresh: async () => {} });

export const useTelemetry = () => useContext(Context);

export function TelemetryProvider({ children }: { children: React.ReactNode }) {
  const [tickets, setTickets] = useState<Ticket[]>([]);
  const [online, setOnline] = useState(false);
  const [mode, setMode] = useState<Telemetry["mode"]>(null);

  const refresh = useCallback(async () => {
    try {
      const [health, list] = await Promise.all([getHealth(), listTickets()]);
      setMode(health.llm_mode);
      setTickets(list);
      setOnline(true);
    } catch {
      setOnline(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
    const timer = setInterval(refresh, 3000);
    return () => clearInterval(timer);
  }, [refresh]);

  return <Context.Provider value={{ tickets, online, mode, refresh }}>{children}</Context.Provider>;
}

export function TelemetryHeader() {
  const { tickets, online, mode } = useTelemetry();
  const saved = tickets
    .filter((t) => t.status === "DISPATCHED" && t.state.work_order?.billing_mode === "DLP_WARRANTY_FREE")
    .reduce((sum, t) => sum + (t.state.work_order?.estimated_cost_inr ?? 0), 0);

  return (
    <header className="flex flex-wrap items-center justify-between gap-3 border-b border-line bg-surface px-4 py-3">
      <h1 className="flex items-center gap-2 font-mono text-base font-semibold tracking-tight">
        <RadioTower className="size-5 text-cyan-400" aria-hidden />
        NagarSetu <span className="text-slate-500">{"//"}</span> Civic Swarm OS
      </h1>
      <div className="flex flex-wrap items-center gap-4 font-mono text-xs">
        {mode === "offline" && (
          <span className="rounded border border-amber-500/40 px-2 py-1 text-amber-300">
            OFFLINE MODEL: keyword rules, not Gemini
          </span>
        )}
        <span className="flex items-center gap-2" role="status">
          <span className={`size-2 rounded-full ${online ? "bg-emerald-400" : "bg-rose-400"}`} />
          {online ? "API connected" : "API unreachable"}
        </span>
        <span className="flex items-center gap-1 rounded-lg border border-emerald-500/30 px-3 py-1.5 text-emerald-300">
          <IndianRupee className="size-3.5" aria-hidden />
          Saved under DLP warranty: <strong>{rupees(saved)}</strong>
        </span>
      </div>
    </header>
  );
}
