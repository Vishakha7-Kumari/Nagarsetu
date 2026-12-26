"use client";

import { useState } from "react";
import { BadgeCheck, Gavel, ShieldAlert, X } from "lucide-react";
import { decide, rupees } from "@/lib/api";
import { DEPARTMENTS, type Department, type Ticket } from "@/lib/types";
import HoldButton from "./HoldButton";

function Fact({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-line bg-canvas p-2">
      <dt className="text-[10px] text-muted uppercase">{label}</dt>
      <dd className="text-sm">{value}</dd>
    </div>
  );
}

/** Commissioner review card, and the outcome once the ticket is settled. */
export default function HitlDrawer({ ticket, reasons, onDecided }: {
  ticket: Ticket;
  reasons: string[];
  onDecided: () => void;
}) {
  const [override, setOverride] = useState<Department | "">("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { jurisdiction, audit, work_order: order, receipt, debate_rounds: rounds, triage } = ticket.state;

  async function answer(approved: boolean) {
    setBusy(true);
    setError("");
    try {
      await decide(ticket.ticket_id, approved, override || undefined);
      onDecided();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not send the decision.");
    } finally {
      setBusy(false);
    }
  }

  if (ticket.status === "DISPATCHED" && receipt && order) {
    return (
      <section className="card relative mt-4 animate-rise border-leaf/40 bg-leaf-soft/40">
        <span aria-hidden className="absolute -top-3 right-4 animate-stamp rounded-md border-4 border-leaf bg-surface px-3 py-1 text-sm font-bold tracking-widest text-leaf">
          DISPATCHED
        </span>
        <h2 className="mb-2 flex items-center gap-2 text-sm font-semibold text-leaf">
          <BadgeCheck className="size-4" aria-hidden /> A2A receipt
        </h2>
        <dl className="grid grid-cols-2 gap-2 md:grid-cols-4">
          <Fact label="Task" value={receipt.task_id} />
          <Fact label="Contractor" value={order.contractor_name || receipt.contractor_name} />
          <Fact label="Crew ETA" value={`${receipt.crew_eta_minutes} min`} />
          <Fact label="Billing" value={order.billing_mode === "DLP_WARRANTY_FREE" ? "Warranty (free)" : "Municipal budget"} />
        </dl>
        <p className="mt-2 text-xs text-muted">{order.department}: {order.scope}</p>
      </section>
    );
  }

  if (ticket.status === "REJECTED") {
    return (
      <section className="card mt-4">
        <p className="text-sm">
          Ticket rejected.{" "}
          <span className="text-muted">
            {ticket.state.error ?? (triage?.is_spam ? "Filtered as spam by the intake agent." : "No work order was dispatched.")}
          </span>
        </p>
      </section>
    );
  }

  if (ticket.status !== "AWAITING_HITL" || !order || !audit || !jurisdiction) return null;

  return (
    <section className="card mt-4 animate-rise border-2 border-marigold/60" aria-label="Commissioner review">
      <h2 className="mb-2 flex items-center gap-2 text-sm font-semibold text-marigold">
        <Gavel className="size-4" aria-hidden /> Commissioner review
      </h2>
      {reasons.length > 0 && (
        <p className="mb-2 flex items-start gap-2 text-xs text-marigold">
          <ShieldAlert className="size-4 shrink-0" aria-hidden /> {reasons.join(" ")}
        </p>
      )}
      <dl className="grid grid-cols-2 gap-2 md:grid-cols-4">
        <Fact label="DLP warranty" value={audit.under_dlp_warranty ? `Yes: ${audit.contractor_name}` : "Not covered"} />
        <Fact label="Estimated cost" value={rupees(order.estimated_cost_inr)} />
        <Fact label="Severity" value={order.severity} />
        <Fact label="Ward" value={`${jurisdiction.ward_id} · ${jurisdiction.ward_name}`} />
      </dl>
      <p className="mt-2 text-xs text-muted">
        {jurisdiction.boundary_dispute_zone ? "Boundary dispute zone (PWD and Municipal Corp overlap). " : ""}
        Router chose {jurisdiction.department} at {Math.round(jurisdiction.confidence * 100)}% confidence after {rounds} debate
        round(s). Work order goes to {order.department}.
      </p>
      <p className="mt-1 text-sm">{order.scope}</p>
      <div className="mt-3 flex flex-wrap items-end gap-2">
        <label className="text-xs text-muted">
          Override department
          <select value={override} onChange={(e) => setOverride(e.target.value as Department | "")}
            className="field mt-1 text-ink">
            <option value="">Keep {order.department}</option>
            {DEPARTMENTS.map((d) => (
              <option key={d} value={d}>{d}</option>
            ))}
          </select>
        </label>
        <HoldButton disabled={busy} onConfirm={() => answer(true)}>
          Hold to approve &amp; dispatch
        </HoldButton>
        <button type="button" disabled={busy} onClick={() => answer(false)}
          className="flex items-center gap-2 rounded-full border border-brick/50 px-4 py-2 text-sm font-semibold text-brick hover:bg-brick/10 disabled:opacity-50">
          <X className="size-4" aria-hidden /> Reject
        </button>
      </div>
      {error && <p role="alert" className="mt-2 text-xs text-brick">{error}</p>}
    </section>
  );
}
