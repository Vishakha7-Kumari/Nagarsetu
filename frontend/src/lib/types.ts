// Mirrors of backend/internal/domain/models.go.

export type TicketStatus = "PROCESSING" | "AWAITING_HITL" | "DISPATCHED" | "REJECTED" | "FAILED";
export type Severity = "low" | "medium" | "high" | "critical";
export type Department = "PWD" | "Municipal_Corp" | "State_Electricity_Board";
export type BillingMode = "DLP_WARRANTY_FREE" | "MUNICIPAL_BUDGET";

export const DEPARTMENTS: Department[] = ["PWD", "Municipal_Corp", "State_Electricity_Board"];

export interface GPS {
  latitude: number;
  longitude: number;
}

export interface Complaint {
  description: string;
  location: GPS;
  image_mime_type?: string;
}

export interface TriageAssessment {
  category: string;
  severity: Severity;
  hazard_summary: string;
  is_spam: boolean;
}

export interface JurisdictionDecision {
  department: Department;
  confidence: number;
  reasoning: string;
  ward_id: number;
  ward_name: string;
  boundary_dispute_zone: boolean;
}

export interface AuditFinding {
  under_dlp_warranty: boolean;
  contractor_name?: string;
  tender_id?: string;
  estimated_cost_inr: number;
  weather_risk: string;
  reasoning: string;
}

export interface WorkOrder {
  work_order_id: string;
  ticket_id: string;
  department: Department;
  severity: Severity;
  gps: GPS;
  scope: string;
  billing_mode: BillingMode;
  contractor_name?: string;
  contractor_a2a_endpoint: string;
  tender_id?: string;
  estimated_cost_inr: number;
}

export interface A2AReceipt {
  task_id: string;
  work_order_id: string;
  accepted: boolean;
  contractor_name: string;
  crew_eta_minutes: number;
  message: string;
  received_at: string;
}

export interface DebateMessage {
  round: number;
  from: string;
  to: string;
  message: string;
  finding?: unknown;
}

export interface AgentState {
  triage?: TriageAssessment;
  jurisdiction?: JurisdictionDecision;
  audit?: AuditFinding;
  debate_rounds: number;
  debate?: DebateMessage[];
  work_order?: WorkOrder;
  receipt?: A2AReceipt;
  error?: string;
}

export interface Ticket {
  ticket_id: string;
  status: TicketStatus;
  complaint: Complaint;
  state: AgentState;
  created_at: string;
  updated_at: string;
}

interface BaseEvent {
  seq: number;
  ticket_id: string;
  agent?: string;
  created_at: string;
}

export type WorkflowEvent = BaseEvent &
  (
    | { type: "agent_started"; data: { message: string } }
    | { type: "mcp_tool_called"; data: { tool: string; args: unknown; result?: unknown; error?: string } }
    | { type: "debate_message"; data: DebateMessage }
    | { type: "hitl_required"; data: { reasons: string[]; work_order: WorkOrder } }
    | { type: "a2a_dispatched"; data: { work_order: WorkOrder; receipt: A2AReceipt } }
    | { type: "workflow_completed"; data: { status: TicketStatus; outcome: string; reason: string } }
  );

export type Connection = "idle" | "connecting" | "live" | "closed";
