// Package domain holds the strictly typed models shared by the NagarSetu
// store, agents, MCP server, A2A client and HTTP API.
package domain

import (
	"encoding/json"
	"time"
)

// TicketStatus is the lifecycle state of a grievance ticket.
type TicketStatus string

const (
	StatusProcessing   TicketStatus = "PROCESSING"
	StatusAwaitingHITL TicketStatus = "AWAITING_HITL"
	StatusDispatched   TicketStatus = "DISPATCHED"
	StatusRejected     TicketStatus = "REJECTED"
	// StatusFailed means the system, not a person or the intake filter, could not
	// finish the ticket. It can be retried.
	StatusFailed TicketStatus = "FAILED"
)

// Valid reports whether s is a known status.
func (s TicketStatus) Valid() bool {
	switch s {
	case StatusProcessing, StatusAwaitingHITL, StatusDispatched, StatusRejected, StatusFailed:
		return true
	}
	return false
}

// Severity ranks how urgent a hazard is.
type Severity string

const (
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// Valid reports whether s is a known severity.
func (s Severity) Valid() bool {
	switch s {
	case SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return true
	}
	return false
}

// Department is a municipal body that can own a ticket.
type Department string

const (
	DeptPWD              Department = "PWD"
	DeptMunicipalCorp    Department = "Municipal_Corp"
	DeptStateElectricity Department = "State_Electricity_Board"
)

// Valid reports whether d is a known department.
func (d Department) Valid() bool {
	switch d {
	case DeptPWD, DeptMunicipalCorp, DeptStateElectricity:
		return true
	}
	return false
}

// BillingMode says who pays for a dispatched repair.
type BillingMode string

const (
	BillingDLPWarrantyFree BillingMode = "DLP_WARRANTY_FREE"
	BillingMunicipalBudget BillingMode = "MUNICIPAL_BUDGET"
)

// GPS is a WGS84 coordinate.
type GPS struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Complaint is what a citizen submits.
type Complaint struct {
	Description   string `json:"description"`
	Location      GPS    `json:"location"`
	ImageBase64   string `json:"image_base64,omitempty"`
	ImageMIMEType string `json:"image_mime_type,omitempty"`
}

// TriageAssessment is the output of the Field Intake agent.
type TriageAssessment struct {
	Category      string   `json:"category"`
	Severity      Severity `json:"severity"`
	HazardSummary string   `json:"hazard_summary"`
	IsSpam        bool     `json:"is_spam"`
}

// JurisdictionDecision is the output of the Jurisdiction Router agent.
type JurisdictionDecision struct {
	Department          Department `json:"department"`
	Confidence          float64    `json:"confidence"`
	Reasoning           string     `json:"reasoning"`
	WardID              int        `json:"ward_id"`
	WardName            string     `json:"ward_name"`
	BoundaryDisputeZone bool       `json:"boundary_dispute_zone"`
}

// AuditFinding is the output of the Budget & DLP Auditor agent.
type AuditFinding struct {
	UnderDLPWarranty bool   `json:"under_dlp_warranty"`
	ContractorName   string `json:"contractor_name,omitempty"`
	TenderID         string `json:"tender_id,omitempty"`
	EstimatedCostINR int64  `json:"estimated_cost_inr"`
	ContractorURL    string `json:"contractor_a2a_endpoint,omitempty"`
	WeatherRisk      string `json:"weather_risk"`
	Reasoning        string `json:"reasoning"`
}

// WorkOrder is the Supervisor's synthesized instruction to a contractor.
type WorkOrder struct {
	WorkOrderID      string      `json:"work_order_id"`
	TicketID         string      `json:"ticket_id"`
	Department       Department  `json:"department"`
	Severity         Severity    `json:"severity"`
	Location         GPS         `json:"gps"`
	Scope            string      `json:"scope"`
	BillingMode      BillingMode `json:"billing_mode"`
	ContractorName   string      `json:"contractor_name,omitempty"`
	ContractorURL    string      `json:"contractor_a2a_endpoint"`
	TenderID         string      `json:"tender_id,omitempty"`
	EstimatedCostINR int64       `json:"estimated_cost_inr"`
}

// A2ATask is the payload sent to a contractor agent.
type A2ATask struct {
	WorkOrderID string      `json:"work_order_id"`
	Location    GPS         `json:"gps"`
	Scope       string      `json:"scope"`
	BillingMode BillingMode `json:"billing_mode"`
}

// A2AReceipt is a contractor's acknowledgment of a task.
type A2AReceipt struct {
	TaskID         string    `json:"task_id"`
	WorkOrderID    string    `json:"work_order_id"`
	Accepted       bool      `json:"accepted"`
	ContractorName string    `json:"contractor_name"`
	CrewETAMinutes int       `json:"crew_eta_minutes"`
	Message        string    `json:"message"`
	ReceivedAt     time.Time `json:"received_at"`
}

// DebateMessage is one turn of the Supervisor-led debate.
type DebateMessage struct {
	Round   int    `json:"round"`
	From    string `json:"from"`
	To      string `json:"to"`
	Message string `json:"message"`
}

// HITLDecision is the commissioner's answer on a paused ticket.
// Approved is a pointer so that a missing field is not read as a rejection.
type HITLDecision struct {
	Approved     *bool      `json:"approved"`
	OverrideDept Department `json:"override_dept,omitempty"`
}

// EventType names a server-sent event.
type EventType string

const (
	EventAgentStarted      EventType = "agent_started"
	EventMCPToolCalled     EventType = "mcp_tool_called"
	EventDebateMessage     EventType = "debate_message"
	EventHITLRequired      EventType = "hitl_required"
	EventA2ADispatched     EventType = "a2a_dispatched"
	EventWorkflowCompleted EventType = "workflow_completed"
)

// Event is one entry in a ticket's telemetry stream. Seq increases by one per
// ticket, so a reconnecting client can resume where it left off.
type Event struct {
	Seq       int64           `json:"seq"`
	TicketID  string          `json:"ticket_id"`
	Type      EventType       `json:"type"`
	Agent     string          `json:"agent,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// AgentState is the checkpoint persisted between workflow steps and across the
// human-in-the-loop pause.
type AgentState struct {
	Triage       *TriageAssessment     `json:"triage,omitempty"`
	Jurisdiction *JurisdictionDecision `json:"jurisdiction,omitempty"`
	Audit        *AuditFinding         `json:"audit,omitempty"`
	DebateRounds int                   `json:"debate_rounds"`
	Debate       []DebateMessage       `json:"debate,omitempty"`
	WorkOrder    *WorkOrder            `json:"work_order,omitempty"`
	Decision     *HITLDecision         `json:"decision,omitempty"`
	Receipt      *A2AReceipt           `json:"receipt,omitempty"`
	Error        string                `json:"error,omitempty"`
}

// Ticket is a persisted grievance.
type Ticket struct {
	TicketID  string       `json:"ticket_id"`
	Status    TicketStatus `json:"status"`
	Complaint Complaint    `json:"complaint"`
	State     AgentState   `json:"state"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// Ward is a GIS ward boundary. Minimum bounds are inclusive and maximum bounds
// exclusive, so a point on a shared edge belongs to exactly one ward.
type Ward struct {
	WardID              int        `json:"ward_id"`
	WardName            string     `json:"ward_name"`
	MinLat              float64    `json:"min_lat"`
	MaxLat              float64    `json:"max_lat"`
	MinLon              float64    `json:"min_lon"`
	MaxLon              float64    `json:"max_lon"`
	PrimaryDept         Department `json:"primary_dept"`
	BoundaryDisputeZone bool       `json:"boundary_dispute_zone"`
}

// RoadTender is a road contract with its Defect Liability Period.
type RoadTender struct {
	TenderID           string    `json:"tender_id"`
	WardID             int       `json:"ward_id"`
	RoadName           string    `json:"road_name"`
	ContractorName     string    `json:"contractor_name"`
	ContractorEndpoint string    `json:"contractor_a2a_endpoint"`
	ConstructionDoneOn time.Time `json:"construction_completed_date"`
	DLPExpiresOn       time.Time `json:"dlp_expiry_date"`
}

// UnderWarranty reports whether the DLP is still running at t. The expiry date
// itself is covered.
func (r RoadTender) UnderWarranty(t time.Time) bool {
	return t.UTC().Before(r.DLPExpiresOn.AddDate(0, 0, 1))
}

// WeatherAlert is a simulated forecast for a ward. The start is relative to the
// time of the query, so the demo scenarios never go stale.
type WeatherAlert struct {
	AlertID       string `json:"alert_id"`
	WardID        int    `json:"ward_id"`
	AlertType     string `json:"alert_type"`
	Intensity     string `json:"intensity"`
	RainfallMM    int    `json:"rainfall_mm"`
	StartsInHours int    `json:"starts_in_hours"`
	DurationHours int    `json:"duration_hours"`
	Description   string `json:"description"`
}
