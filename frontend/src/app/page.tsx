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
  const { tickets, hasMore, loadMore, refresh } = useTelemetry();
  const [selected, setSelected] = useState<string | null>(null);
  const [view, setView] = useState<{ events: WorkflowEvent[]; replaying: boolean }>({ events: [], replaying: false });

  function select(id: string) {
    if (id === selected) return;
    setView({ events: [], replaying: false });
    setSelected(id);
  }

  // A new event may have changed the ticket, so reload the list with it.
  const onEvents = useCallback(
    (events: WorkflowEvent[], replaying: boolean) => {
      setView({ events, replaying });
      if (!replaying) void refresh();
    },
    [refresh],
  );

  const ticket = tickets.find((t) => t.ticket_id === selected);
  const pause = view.events.findLast((e) => e.type === "hitl_required");

  return (
    <main className="mx-auto grid max-w-7xl gap-4 p-4 lg:grid-cols-[38fr_62fr]">
      <div className="min-w-0 space-y-4">
        <ComplaintForm onCreated={(id) => { select(id); void refresh(); }} />
        <TicketQueue tickets={tickets} selected={selected} onSelect={select} onMore={hasMore ? loadMore : undefined} />
      </div>
      <div className="min-w-0 space-y-4">
        <AgentGraph events={view.events} />
        {selected ? (
          <DebateStream key={`stream-${selected}`} ticketId={selected} onEvents={onEvents}>
            {/* Hidden during replay, which shows the past. */}
            {ticket && !view.replaying && (
              <HitlDrawer
                key={`review-${ticket.ticket_id}`}
                ticket={ticket}
                reasons={pause?.type === "hitl_required" ? pause.data.reasons : []}
                onDecided={() => void refresh()}
              />
            )}
          </DebateStream>
        ) : (
          <p className="card text-sm text-muted">Send a complaint and follow its journey here.</p>
        )}
      </div>
    </main>
  );
}
