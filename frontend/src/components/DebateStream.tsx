"use client";

import { useEffect, useRef, useState } from "react";
import { API_URL } from "@/lib/api";
import type { Connection, WorkflowEvent } from "@/lib/types";

const ACCENT: Record<WorkflowEvent["type"], string> = {
  agent_started: "border-l-slate-500",
  mcp_tool_called: "border-l-cyan-400",
  debate_message: "border-l-slate-300",
  hitl_required: "border-l-amber-400",
  a2a_dispatched: "border-l-emerald-400",
  workflow_completed: "border-l-emerald-400",
};

function Json({ label, value }: { label: string; value: unknown }) {
  return (
    <details className="mt-1">
      <summary className="cursor-pointer text-slate-500 hover:text-slate-300">{label}</summary>
      <pre className="mt-1 overflow-x-auto rounded bg-surface p-2 whitespace-pre-wrap text-slate-400">
        {JSON.stringify(value, null, 2)}
      </pre>
    </details>
  );
}

function Body({ event }: { event: WorkflowEvent }) {
  switch (event.type) {
    case "agent_started":
      return <p>{event.data.message}</p>;
    case "mcp_tool_called":
      return (
        <>
          <p>
            <span className="rounded bg-cyan-500/10 px-1.5 text-cyan-300">MCP {event.data.tool}</span>
          </p>
          {event.data.error && <p className="text-rose-300">{event.data.error}</p>}
          <Json label="arguments and result" value={{ args: event.data.args, result: event.data.result }} />
        </>
      );
    case "debate_message":
      return (
        <>
          <p className="text-slate-500">
            {event.data.from} → {event.data.to}
            {event.data.round > 0 && <span className="ml-2 text-amber-300">round {event.data.round}</span>}
          </p>
          <p className="font-sans text-sm">{event.data.message}</p>
          {event.data.finding != null && <Json label="structured output" value={event.data.finding} />}
        </>
      );
    case "hitl_required":
      return <p className="text-amber-300">Human approval required: {event.data.reasons.join(" ")}</p>;
    case "a2a_dispatched":
      return (
        <>
          <p className="text-emerald-300">
            A2A accepted by {event.data.receipt.contractor_name}: {event.data.receipt.message}
          </p>
          <Json label="work order and receipt" value={event.data} />
        </>
      );
    case "workflow_completed":
      return (
        <p>
          Workflow finished: {event.data.status}. {event.data.reason}
        </p>
      );
  }
}

/**
 * Follows a ticket's server-sent events and reports them upward. Mount it with
 * key={ticketId} so each ticket starts with an empty log.
 */
export default function DebateStream({ ticketId, onEvents }: {
  ticketId: string;
  onEvents: (events: WorkflowEvent[]) => void;
}) {
  const [events, setEvents] = useState<WorkflowEvent[]>([]);
  const [connection, setConnection] = useState<Connection>("connecting");
  const bottom = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let log: WorkflowEvent[] = [];
    setEvents(log);
    const source = new EventSource(`${API_URL}/api/tickets/${encodeURIComponent(ticketId)}/stream`);
    source.onopen = () => setConnection("live");
    // The browser reconnects by itself and resumes from the last event id.
    source.onerror = () => setConnection("connecting");
    source.onmessage = (message) => {
      const event = JSON.parse(message.data) as WorkflowEvent;
      if (event.seq <= (log.at(-1)?.seq ?? 0)) return;
      log = [...log, event];
      setEvents(log);
      if (event.type === "workflow_completed") {
        source.close();
        setConnection("closed");
      }
    };
    return () => source.close();
  }, [ticketId]);

  useEffect(() => {
    onEvents(events);
    const box = bottom.current?.parentElement;
    if (box) box.scrollTop = box.scrollHeight;
  }, [events, onEvents]);

  return (
    <section className="card">
      <h2 className="mb-2 flex items-center justify-between text-sm font-semibold">
        Debate and telemetry
        <span className="font-mono text-[10px] font-normal text-slate-500" role="status">
          {ticketId} · stream {connection}
        </span>
      </h2>
      <div className="max-h-[28rem] space-y-2 overflow-y-auto font-mono text-xs" aria-live="polite">
        {events.map((e) => (
          <article key={e.seq} className={`rounded border-l-2 bg-canvas px-3 py-2 ${ACCENT[e.type]}`}>
            <header className="flex justify-between text-[10px] text-slate-500">
              <span>
                #{e.seq} {e.type} · {e.agent}
              </span>
              <time dateTime={e.created_at}>{new Date(e.created_at).toLocaleTimeString("en-IN", { hour12: false })}</time>
            </header>
            <Body event={e} />
          </article>
        ))}
        <div ref={bottom} />
      </div>
    </section>
  );
}
