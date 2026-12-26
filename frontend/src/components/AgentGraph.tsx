import { ChevronRight } from "lucide-react";
import type { WorkflowEvent } from "@/lib/types";

type State = "idle" | "active" | "done" | "paused" | "stopped";
type Agent = "intake" | "router" | "auditor" | "supervisor" | "dispatch";

const DOT: Record<State, string> = {
  idle: "bg-slate-600",
  active: "bg-cyan-400 animate-pulse",
  done: "bg-emerald-400",
  paused: "bg-amber-400 animate-pulse",
  stopped: "bg-rose-400",
};

const STAGES: { title: string; agents: [Agent, string][] }[] = [
  { title: "Intake", agents: [["intake", "Field intake"]] },
  { title: "Router || Auditor", agents: [["router", "Jurisdiction"], ["auditor", "DLP + weather"]] },
  { title: "Supervisor", agents: [["supervisor", "Resolve + synthesize"]] },
  { title: "A2A Dispatch", agents: [["dispatch", "Contractor"]] },
];

function derive(events: WorkflowEvent[]) {
  const state: Record<Agent, State> = { intake: "idle", router: "idle", auditor: "idle", supervisor: "idle", dispatch: "idle" };
  const tools: Partial<Record<Agent, Record<string, number>>> = {};
  for (const e of events) {
    const agent = e.agent as Agent;
    switch (e.type) {
      case "agent_started":
        state[agent] = "active";
        break;
      case "mcp_tool_called": {
        const counts = (tools[agent] ??= {});
        counts[e.data.tool] = (counts[e.data.tool] ?? 0) + 1;
        break;
      }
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
  return { state, tools };
}

export default function AgentGraph({ events }: { events: WorkflowEvent[] }) {
  const { state, tools } = derive(events);
  return (
    <section className="card" aria-label="Agent pipeline">
      <ol className="grid gap-2 sm:grid-cols-2 2xl:grid-cols-4">
        {STAGES.map((stage, i) => (
          <li key={stage.title} className="flex min-w-0 items-center gap-2">
            <div className="h-full min-w-0 flex-1 rounded-lg border border-line bg-canvas p-3">
              <h3 className="mb-2 text-xs font-semibold">{stage.title}</h3>
              {stage.agents.map(([agent, label]) => (
                <div key={agent} className="mb-1">
                  <p className="flex items-center gap-2 text-xs text-slate-400">
                    <span className={`size-2 rounded-full ${DOT[state[agent]]}`} />
                    {label}
                    <span className="ml-auto font-mono text-[10px]">
                      {state[agent] === "paused" ? "on hold" : state[agent]}
                    </span>
                  </p>
                  <div className="mt-1 flex flex-wrap gap-1">
                    {Object.entries(tools[agent] ?? {}).map(([tool, n]) => (
                      <span key={tool} className="rounded-full border border-cyan-500/30 px-2 font-mono text-[10px] break-all text-cyan-300">
                        {tool}
                        {n > 1 && ` ×${n}`}
                      </span>
                    ))}
                  </div>
                </div>
              ))}
            </div>
            {i < STAGES.length - 1 && <ChevronRight className="hidden size-4 shrink-0 text-slate-600 2xl:block" aria-hidden />}
          </li>
        ))}
      </ol>
    </section>
  );
}
