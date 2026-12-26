"use client";

import { useEffect, useState } from "react";
import { Database, Gavel, Inbox, MessagesSquare, ClipboardList, Play, Truck, Flag } from "lucide-react";
import { API_URL } from "@/lib/api";
import type { Connection, WorkflowEvent } from "@/lib/types";

type Phase = "intake" | "checks" | "debate" | "plan" | "approval" | "crew" | "end";

const PHASES: Record<Phase, { title: string; icon: typeof Inbox }> = {
  intake: { title: "We read your complaint", icon: Inbox },
  checks: { title: "We checked the city records", icon: Database },
  debate: { title: "The agents talked it through", icon: MessagesSquare },
  plan: { title: "The work order was written", icon: ClipboardList },
  approval: { title: "Waiting for the commissioner", icon: Gavel },
  crew: { title: "A crew was called", icon: Truck },
  end: { title: "Case closed for now", icon: Flag },
};

const PEOPLE: Record<string, { name: string; initials: string; colour: string }> = {
  intake: { name: "Intake officer", initials: "IN", colour: "bg-ink text-white" },
  router: { name: "Jurisdiction router", initials: "JR", colour: "bg-sky text-white" },
  auditor: { name: "Warranty auditor", initials: "WA", colour: "bg-marigold text-white" },
  supervisor: { name: "Supervisor", initials: "SV", colour: "bg-leaf text-white" },
};

const TOOL_LABEL: Record<string, string> = {
  lookup_jurisdiction: "Ward lookup",
  check_dlp_warranty: "Warranty check",
  check_weather: "Weather check",
};

interface Chapter {
  phase: Phase;
  events: WorkflowEvent[];
}

/** Groups the flat event log into the chapters of a case, in order. */
function chapters(events: WorkflowEvent[]): Chapter[] {
  const out: Chapter[] = [];
  let reviewing = false;
  for (const e of events) {
    if (e.type === "agent_started" && e.agent === "supervisor") reviewing = true;
    let phase: Phase;
    if (e.type === "workflow_completed") phase = "end";
    else if (e.type === "hitl_required") phase = "approval";
    else if (e.agent === "dispatch") phase = "crew";
    else if (e.agent === "intake") phase = "intake";
    else if (e.type === "debate_message" && e.data.to === "dispatch") phase = "plan";
    else phase = reviewing ? "debate" : "checks";

    const last = out.at(-1);
    if (last?.phase === phase) last.events.push(e);
    else out.push({ phase, events: [e] });
  }
  return out;
}

function Bubble({ event }: { event: Extract<WorkflowEvent, { type: "debate_message" }> }) {
  const who = PEOPLE[event.data.from] ?? PEOPLE.intake!;
  const right = event.data.from === "supervisor";
  return (
    <li className={`flex animate-rise gap-2 ${right ? "flex-row-reverse" : ""}`}>
      <span aria-hidden className={`grid size-8 shrink-0 place-items-center rounded-full text-[11px] font-semibold ${who.colour}`}>
        {who.initials}
      </span>
      <div className={`max-w-[85%] rounded-2xl px-3 py-2 ${right ? "rounded-tr-sm bg-leaf-soft" : "rounded-tl-sm bg-canvas"}`}>
        <p className="text-[11px] text-muted">
          {who.name}
          {event.data.round > 0 && ` · round ${event.data.round}`}
        </p>
        <p className="text-sm">{event.data.message}</p>
      </div>
    </li>
  );
}

function ChapterBody({ chapter }: { chapter: Chapter }) {
  const tools = chapter.events.filter((e) => e.type === "mcp_tool_called");
  return (
    <>
      {tools.length > 0 && (
        <div className="mb-2 flex flex-wrap items-start gap-1">
          {tools.map((e) => (
            <details key={e.seq} className="open:w-full">
              <summary className="cursor-pointer list-none rounded-full border border-sky/30 bg-sky-soft px-2.5 py-0.5 text-[11px] text-sky">
                {TOOL_LABEL[e.data.tool] ?? e.data.tool}
              </summary>
              <pre className="mt-1 rounded-lg bg-canvas p-2 font-mono text-[11px] whitespace-pre-wrap">
                {JSON.stringify(e.data.error ?? e.data.result, null, 2)}
              </pre>
            </details>
          ))}
        </div>
      )}
      <ul className="space-y-2">
        {chapter.events.map((e) => {
          switch (e.type) {
            case "debate_message":
              return <Bubble key={e.seq} event={e} />;
            case "hitl_required":
              return <li key={e.seq} className="text-sm text-marigold">{e.data.reasons.join(" ")}</li>;
            case "a2a_dispatched":
              return (
                <li key={e.seq} className="text-sm text-leaf">
                  {e.data.receipt.contractor_name} accepted: {e.data.receipt.message}
                </li>
              );
            case "workflow_completed":
              return <li key={e.seq} className="text-sm">{e.data.reason}</li>;
            default:
              return null;
          }
        })}
      </ul>
      <details className="mt-2 text-[11px] text-muted">
        <summary className="cursor-pointer">Technical log ({chapter.events.length})</summary>
        <pre className="mt-1 max-h-60 overflow-auto rounded-lg bg-canvas p-2 font-mono whitespace-pre-wrap">
          {chapter.events.map((e) => `#${e.seq} ${e.type} ${e.agent ?? ""}\n${JSON.stringify(e.data)}`).join("\n\n")}
        </pre>
      </details>
    </>
  );
}

/**
 * Follows a ticket's server-sent events, shows them as a case timeline that can
 * be replayed, and reports what is visible upward. Mount it with a per-ticket
 * key so each ticket starts with an empty log.
 */
export default function DebateStream({ ticketId, onEvents, children }: {
  ticketId: string;
  onEvents: (events: WorkflowEvent[], replaying: boolean) => void;
  /** Shown under the timeline, for the decision card. */
  children?: React.ReactNode;
}) {
  const [events, setEvents] = useState<WorkflowEvent[]>([]);
  const [connection, setConnection] = useState<Connection>("connecting");
  // null follows the live log; a number replays the first that many events.
  const [step, setStep] = useState<number | null>(null);
  const [playing, setPlaying] = useState(false);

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
      // A failed case can be retried, so keep listening to it.
      if (event.type === "workflow_completed" && event.data.status !== "FAILED") {
        source.close();
        setConnection("closed");
      }
    };
    return () => source.close();
  }, [ticketId]);

  useEffect(() => {
    onEvents(step === null ? events : events.slice(0, step), step !== null);
  }, [events, step, onEvents]);

  useEffect(() => {
    if (!playing) return;
    const timer = setInterval(() => setStep((s) => Math.min((s ?? 0) + 1, events.length)), 600);
    return () => clearInterval(timer);
  }, [playing, events.length]);

  useEffect(() => {
    if (playing && step !== null && step >= events.length) {
      setPlaying(false);
      setStep(null);
    }
  }, [playing, step, events.length]);

  const shown = step === null ? events : events.slice(0, step);

  return (
    <section className="card">
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <h2 className="text-sm font-semibold">Case {ticketId}</h2>
        <span className="text-[11px] text-muted" role="status">
          {step !== null ? "replaying" : connection === "live" ? "live" : connection === "closed" ? "finished" : "connecting"}
        </span>
        <div className="ml-auto flex items-center gap-2">
          <button type="button" disabled={events.length === 0 || playing}
            onClick={() => { setStep(0); setPlaying(true); }}
            className="flex items-center gap-1 rounded-full border border-line px-3 py-1 text-xs hover:bg-leaf-soft disabled:opacity-50">
            <Play className="size-3" aria-hidden /> Replay
          </button>
          <input type="range" aria-label="Scrub through the case" min={0} max={events.length}
            value={step ?? events.length} className="w-32 accent-leaf"
            onChange={(e) => {
              setPlaying(false);
              const next = Number(e.target.value);
              setStep(next >= events.length ? null : next);
            }} />
        </div>
      </div>
      <ol>
        {chapters(shown).map((chapter, i, all) => {
          const { icon: Icon } = PHASES[chapter.phase];
          const failed = chapter.events.some((e) => e.type === "workflow_completed" && e.data.status === "FAILED");
          const title = failed ? "Something went wrong on our side" : PHASES[chapter.phase].title;
          return (
            <li key={chapter.events[0]!.seq} className="relative animate-rise pb-5 pl-11 last:pb-0">
              {i < all.length - 1 && <span aria-hidden className="absolute top-8 bottom-0 left-4 w-0.5 bg-leaf/30" />}
              <span aria-hidden className="absolute top-0 left-0 grid size-8 place-items-center rounded-full border-2 border-leaf bg-surface text-leaf">
                <Icon className="size-4" />
              </span>
              <h3 className="mb-1 pt-1.5 text-sm font-semibold">{title}</h3>
              <ChapterBody chapter={chapter} />
            </li>
          );
        })}
      </ol>
      {children}
    </section>
  );
}
