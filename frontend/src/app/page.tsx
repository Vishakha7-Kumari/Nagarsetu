"use client";

import { useCallback, useState } from "react";
import AgentGraph from "@/components/AgentGraph";
import ComplaintForm from "@/components/ComplaintForm";
import DebateStream from "@/components/DebateStream";
import HitlDrawer from "@/components/HitlDrawer";
import { useTelemetry } from "@/components/Telemetry";
import TicketQueue from "@/components/TicketQueue";
import type { WorkflowEvent } from "@/lib/types";

export default function Page() {
  const { tickets, refresh } = useTelemetry();
  const [selected, setSelected] = useState<string | null>(null);
  const [events, setEvents] = useState<WorkflowEvent[]>([]);

  function select(id: string) {
    if (id === selected) return;
    setEvents([]);
    setSelected(id);
  }

  // Each event may have changed the ticket, so reload the list with it.
  const onEvents = useCallback(
    (next: WorkflowEvent[]) => {
      setEvents(next);
      void refresh();
    },
    [refresh],
  );

  const ticket = tickets.find((t) => t.ticket_id === selected);
  const pause = events.findLast((e) => e.type === "hitl_required");

  return (
    <main className="grid gap-4 p-4 lg:grid-cols-[38fr_62fr]">
      <div className="min-w-0 space-y-4">
        <ComplaintForm onCreated={(id) => { select(id); void refresh(); }} />
        <TicketQueue tickets={tickets} selected={selected} onSelect={select} />
      </div>
      <div className="min-w-0 space-y-4">
        <AgentGraph events={events} />
        {ticket && (
          <HitlDrawer
            key={`review-${ticket.ticket_id}`}
            ticket={ticket}
            reasons={pause?.type === "hitl_required" ? pause.data.reasons : []}
            onDecided={() => void refresh()}
          />
        )}
        {selected ? (
          <DebateStream key={`stream-${selected}`} ticketId={selected} onEvents={onEvents} />
        ) : (
          <p className="card text-sm text-slate-500">Submit a grievance to watch the agents work.</p>
        )}
      </div>
    </main>
  );
}
