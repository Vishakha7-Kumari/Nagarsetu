import { Truck } from "lucide-react";
import type { WorkflowEvent } from "@/lib/types";

type State = "idle" | "active" | "done" | "paused" | "stopped";
type Agent = "intake" | "router" | "auditor" | "supervisor" | "dispatch";

const DOT: Record<State, string> = {
  idle: "border-line bg-surface",
  active: "border-sky bg-sky animate-pulse",
  done: "border-leaf bg-leaf",
  paused: "border-marigold bg-marigold animate-pulse",
  stopped: "border-brick bg-brick",
};

const STOPS: { title: string; agents: Agent[] }[] = [
  { title: "Received", agents: ["intake"] },
  { title: "Checked", agents: ["router", "auditor"] },
  { title: "Planned", agents: ["supervisor"] },
  { title: "Crew sent", agents: ["dispatch"] },
];

function derive(events: WorkflowEvent[]) {
  const state: Record<Agent, State> = { intake: "idle", router: "idle", auditor: "idle", supervisor: "idle", dispatch: "idle" };
  for (const e of events) {
    const agent = e.agent as Agent;
    switch (e.type) {
      case "agent_started":
        state[agent] = "active";
        break;
      case "debate_message":
        // The supervisor is only finished once it hands over the work order.
        if (e.data.from !== "supervisor" || e.data.to === "dispatch") state[agent] = "done";
        break;
      case "hitl_required":
        state.dispatch = "paused";
        break;
      case "a2a_dispatched":
        state.dispatch = "done";
        break;
      case "workflow_completed":
        for (const key of Object.keys(state) as Agent[]) {
          if (state[key] === "active" || state[key] === "paused") state[key] = "stopped";
        }
        break;
    }
  }
  return state;
}

/** Combines the states of the agents behind one stop on the road. */
function stopState(states: State[]): State {
  for (const s of ["stopped", "paused", "active"] as const) {
    if (states.includes(s)) return s;
  }
  return states.every((s) => s === "done") ? "done" : "idle";
}

/** The road a complaint travels, with a truck showing how far it has got. */
export default function AgentGraph({ events }: { events: WorkflowEvent[] }) {
  const state = derive(events);
  const stops = STOPS.map((s) => ({ ...s, state: stopState(s.agents.map((a) => state[a])) }));
  const reached = Math.max(0, stops.findLastIndex((s) => s.state !== "idle"));

  return (
    <section className="card" aria-label="Progress">
      <div className="relative h-8">
        <div className="absolute inset-x-[12.5%] top-3 h-3 rounded-full bg-ink/80">
          <div className="mx-2 mt-[5px] border-t-2 border-dashed border-white/70" />
        </div>
        <Truck aria-hidden
          className="absolute top-0 size-8 -translate-x-1/2 rounded-full border-2 border-ink bg-marigold-soft p-1 transition-[left] duration-700 ease-in-out"
          style={{ left: `${12.5 + reached * 25}%` }} />
      </div>
      <ol className="mt-2 grid grid-cols-4 text-center">
        {stops.map((s) => (
          <li key={s.title} className="flex flex-col items-center gap-1">
            <span className={`size-3 rounded-full border-2 ${DOT[s.state]}`} />
            <span className="text-xs font-semibold">{s.title}</span>
            <span className="text-[11px] text-muted">
              {s.state === "idle" ? "waiting" : s.state === "paused" ? "needs approval" : s.state === "active" ? "working" : s.state}
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
}
