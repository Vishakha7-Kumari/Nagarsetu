import type { Ticket, TicketStatus } from "@/lib/types";

export const STATUS_STYLE: Record<TicketStatus, string> = {
  PROCESSING: "bg-sky-soft text-sky border-sky/30",
  AWAITING_HITL: "bg-marigold-soft text-marigold border-marigold/30",
  DISPATCHED: "bg-leaf-soft text-leaf border-leaf/30",
  REJECTED: "border-line text-muted",
  FAILED: "bg-brick/10 text-brick border-brick/30",
};

export function StatusBadge({ status }: { status: TicketStatus }) {
  return (
    <span className={`shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px] ${STATUS_STYLE[status]}`}>
      {status.replace("_", " ")}
    </span>
  );
}

export default function TicketQueue({ tickets, selected, onSelect, onMore }: {
  tickets: Ticket[];
  selected: string | null;
  onSelect: (id: string) => void;
  /** Present while older tickets remain. */
  onMore?: () => void;
}) {
  return (
    <section className="card">
      <h2 className="mb-2 text-sm font-semibold">Recent tickets</h2>
      {tickets.length === 0 ? (
        <p className="text-xs text-muted">No tickets yet. Pick a scenario and submit it.</p>
      ) : (
        <ul className="max-h-80 space-y-1 overflow-y-auto">
          {tickets.map((t) => (
            <li key={t.ticket_id}>
              <button type="button" onClick={() => onSelect(t.ticket_id)} aria-pressed={selected === t.ticket_id}
                className={`w-full rounded-lg border px-3 py-2 text-left ${selected === t.ticket_id ? "border-leaf bg-canvas" : "border-transparent hover:border-line"}`}>
                <span className="flex items-center justify-between gap-2">
                  <span className="font-mono text-xs text-muted">{t.ticket_id}</span>
                  <StatusBadge status={t.status} />
                </span>
                <span className="mt-1 block truncate text-xs">{t.complaint.description}</span>
              </button>
            </li>
          ))}
          {onMore && (
            <li>
              <button type="button" onClick={onMore} className="w-full py-1 text-xs text-leaf hover:underline">
                Show older tickets
              </button>
            </li>
          )}
        </ul>
      )}
    </section>
  );
}
