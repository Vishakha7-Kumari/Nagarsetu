package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"golang.org/x/sync/errgroup"
	"google.golang.org/adk/tool"

	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/metrics"
	"nagarsetu/backend/internal/store"
)

const (
	maxDebateRounds     = 2
	minConfidence       = 0.80
	debateCostThreshold = 50_000
)

// Outcomes reported by the workflow_completed event.
const (
	OutcomeDispatched      = "dispatched"
	OutcomeSpam            = "spam"
	OutcomeOutsideCoverage = "outside_coverage"
	OutcomeRejected        = "rejected_by_commissioner"
	OutcomeError           = "error"
)

// ErrInvalidDecision means a decision request was incomplete or malformed.
var ErrInvalidDecision = errors.New("agents: invalid decision")

// Dispatcher hands a work order to a contractor.
type Dispatcher interface {
	Dispatch(ctx context.Context, order domain.WorkOrder) (domain.A2AReceipt, error)
}

// Config holds the orchestrator's dependencies.
type Config struct {
	Store         *store.Store
	Models        Models
	Toolset       tool.Toolset
	Dispatcher    Dispatcher
	ContractorURL string // used when no warranty contractor applies
	Log           *slog.Logger
	Policy        Policy            // zero value means DefaultPolicy
	Metrics       *metrics.Registry // optional
}

// Orchestrator runs the agent workflow and publishes its events.
type Orchestrator struct {
	db            *store.Store
	models        Models
	toolset       tool.Toolset
	dispatcher    Dispatcher
	contractorURL string
	log           *slog.Logger
	policy        Policy
	metrics       *metrics.Registry

	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

// New builds an orchestrator.
func New(cfg Config) *Orchestrator {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.ContractorURL == "" {
		cfg.ContractorURL = store.DefaultContractorURL
	}
	if cfg.Policy.Attempts == 0 {
		cfg.Policy = DefaultPolicy
	}
	return &Orchestrator{
		policy: cfg.Policy, metrics: cfg.Metrics,
		db: cfg.Store, models: cfg.Models, toolset: cfg.Toolset, dispatcher: cfg.Dispatcher,
		contractorURL: cfg.ContractorURL, log: cfg.Log, subs: map[string]map[chan struct{}]struct{}{},
	}
}

// Subscribe returns a channel that is signalled whenever a ticket gets a new
// event, or any ticket if ticketID is empty. Signals coalesce, so the reader
// fetches from the store.
func (o *Orchestrator) Subscribe(ticketID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.subs[ticketID] == nil {
		o.subs[ticketID] = map[chan struct{}]struct{}{}
	}
	o.subs[ticketID][ch] = struct{}{}
	return ch, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.subs[ticketID], ch)
		if len(o.subs[ticketID]) == 0 {
			delete(o.subs, ticketID)
		}
	}
}

func (o *Orchestrator) emit(ctx context.Context, ticketID string, typ domain.EventType, agentName string, data any) {
	raw, err := json.Marshal(data)
	if err == nil {
		_, err = o.db.AppendEvent(ctx, domain.Event{TicketID: ticketID, Type: typ, Agent: agentName, Data: raw})
	}
	if err != nil {
		o.log.Error("event not recorded", "ticket_id", ticketID, "type", typ, "error", err)
		return
	}
	o.log.Info("workflow event", "ticket_id", ticketID, "type", typ, "agent", agentName)
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, key := range []string{ticketID, ""} {
		for ch := range o.subs[key] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (o *Orchestrator) started(ctx context.Context, ticketID, agentName, message string) {
	o.emit(ctx, ticketID, domain.EventAgentStarted, agentName, map[string]string{"message": message})
}

func (o *Orchestrator) say(ctx context.Context, ticketID string, m domain.DebateMessage, finding any) {
	o.emit(ctx, ticketID, domain.EventDebateMessage, m.From, struct {
		domain.DebateMessage
		Finding any `json:"finding,omitempty"`
	}{m, finding})
}

func (o *Orchestrator) finish(ctx context.Context, ticketID string, status domain.TicketStatus, state domain.AgentState, outcome, reason string) error {
	if err := o.db.SaveState(ctx, ticketID, status, state); err != nil {
		return err
	}
	o.metrics.Add(fmt.Sprintf("nagarsetu_workflows_total{outcome=%q}", outcome), 1)
	o.emit(ctx, ticketID, domain.EventWorkflowCompleted, "orchestrator",
		map[string]string{"status": string(status), "outcome": outcome, "reason": reason})
	return nil
}

// Handle carries a queued ticket forward, whether it is new, decided, retried or
// left over from a restart.
func (o *Orchestrator) Handle(ctx context.Context, ticketID string) {
	ticket, err := o.db.GetTicket(ctx, ticketID)
	if err != nil {
		o.log.Error("cannot load ticket", "ticket_id", ticketID, "error", err)
		return
	}
	if ticket.State.Decision != nil {
		o.Resume(ctx, ticketID)
	} else {
		o.Process(ctx, ticketID)
	}
}

// Process runs a ticket until it is dispatched, rejected or paused, continuing
// from its last checkpoint.
func (o *Orchestrator) Process(ctx context.Context, ticketID string) {
	ticket, err := o.db.GetTicket(ctx, ticketID)
	if err != nil {
		o.log.Error("cannot load ticket", "ticket_id", ticketID, "error", err)
		return
	}
	if ticket.Status != domain.StatusProcessing {
		return
	}
	state := ticket.State
	state.Error = ""
	err = o.run(ctx, ticket, &state)
	// On shutdown the ticket stays PROCESSING and is queued again at startup.
	if err == nil || ctx.Err() != nil {
		return
	}
	o.log.Error("workflow failed", "ticket_id", ticketID, "error", err)
	// Keep the last checkpoint, not a half-finished step, for the retry.
	if saved, loadErr := o.db.GetTicket(ctx, ticketID); loadErr == nil {
		state = saved.State
	}
	state.Error = err.Error()
	if err := o.finish(ctx, ticketID, domain.StatusFailed, state, OutcomeError, state.Error); err != nil {
		o.log.Error("cannot record failure", "ticket_id", ticketID, "error", err)
	}
}

// run performs the steps the checkpoint does not already cover.
func (o *Orchestrator) run(ctx context.Context, ticket domain.Ticket, state *domain.AgentState) error {
	id, c := ticket.TicketID, ticket.Complaint
	checkpoint := func() error { return o.db.SaveState(ctx, id, domain.StatusProcessing, *state) }
	if state.WorkOrder != nil {
		return o.gate(ctx, id, state)
	}

	// Step 1: intake.
	if state.Triage == nil {
		o.started(ctx, id, "intake", "Triaging the complaint.")
		triage, err := retry(ctx, o, "intake", func(ctx context.Context) (domain.TriageAssessment, error) {
			return o.intake(ctx, c)
		})
		if err != nil {
			return err
		}
		state.Triage = &triage
		o.say(ctx, id, domain.DebateMessage{From: "intake", To: "supervisor", Message: triage.HazardSummary}, triage)
	}
	triage := state.Triage
	if triage.IsSpam {
		return o.finish(ctx, id, domain.StatusRejected, *state, OutcomeSpam, "Not a civic infrastructure complaint.")
	}
	ward, err := o.db.WardByLocation(ctx, c.Location)
	if errors.Is(err, store.ErrNotFound) {
		return o.finish(ctx, id, domain.StatusRejected, *state, OutcomeOutsideCoverage, "Location is outside the covered wards.")
	}
	if err != nil {
		return err
	}
	if err := checkpoint(); err != nil {
		return err
	}

	// Step 2: router and auditor in parallel.
	in := caseInput{
		Description: c.Description, Latitude: c.Location.Latitude, Longitude: c.Location.Longitude,
		WardID: ward.WardID, Category: triage.Category, Severity: string(triage.Severity),
	}
	if state.Jurisdiction == nil || state.Audit == nil {
		jurisdiction, audit, err := o.fanOut(ctx, id, in)
		if err != nil {
			return err
		}
		// Fixed rule: a heavy rain alert makes drainage and electrical hazards critical.
		if audit.heavyRain && (triage.Category == "drainage" || triage.Category == "electrical") && triage.Severity != domain.SeverityCritical {
			message := fmt.Sprintf("Heavy rain is due within 12 hours: severity raised from %s to critical.", triage.Severity)
			triage.Severity = domain.SeverityCritical
			in.Severity = string(triage.Severity)
			o.say(ctx, id, domain.DebateMessage{From: "auditor", To: "supervisor", Message: message}, nil)
		}
		audit.finding.EstimatedCostINR = estimateCost(triage.Category, triage.Severity)
		state.Jurisdiction, state.Audit = &jurisdiction, &audit.finding
		o.say(ctx, id, domain.DebateMessage{From: "router", To: "supervisor", Message: jurisdiction.Reasoning}, jurisdiction)
		o.say(ctx, id, domain.DebateMessage{From: "auditor", To: "supervisor", Message: audit.finding.Reasoning}, audit.finding)
		if err := checkpoint(); err != nil {
			return err
		}
	}

	// Step 3: bounded debate.
	o.started(ctx, id, "supervisor", "Reviewing the specialists' findings.")
	if needsDebate(*state.Jurisdiction, *state.Audit) {
		for round := state.DebateRounds + 1; round <= maxDebateRounds; round++ {
			in.Findings = map[string]any{"jurisdiction": state.Jurisdiction, "audit": state.Audit, "round": round}
			crit, err := retry(ctx, o, "supervisor", func(ctx context.Context) (critique, error) {
				return o.challenge(ctx, in)
			})
			if err != nil {
				return err
			}
			// A boundary dispute always gets both rounds.
			if crit.Satisfied && round > 1 && !state.Jurisdiction.BoundaryDisputeZone {
				break
			}
			o.record(ctx, id, state, domain.DebateMessage{Round: round, From: "supervisor", To: "router, auditor", Message: crit.Challenge}, nil)

			revisedIn := in
			revisedIn.Challenge, revisedIn.Findings = crit.Challenge, nil
			jurisdiction, audit, err := o.fanOut(ctx, id, revisedIn)
			if err != nil {
				return err
			}
			audit.finding.EstimatedCostINR = state.Audit.EstimatedCostINR
			state.Jurisdiction, state.Audit, state.DebateRounds = &jurisdiction, &audit.finding, round
			o.record(ctx, id, state, domain.DebateMessage{Round: round, From: "router", To: "supervisor", Message: jurisdiction.Reasoning}, jurisdiction)
			o.record(ctx, id, state, domain.DebateMessage{Round: round, From: "auditor", To: "supervisor", Message: audit.finding.Reasoning}, audit.finding)
			if err := checkpoint(); err != nil {
				return err
			}
			if crit.Satisfied && !jurisdiction.BoundaryDisputeZone {
				break
			}
		}
	}

	in.Findings = map[string]any{"jurisdiction": state.Jurisdiction, "audit": state.Audit, "debate": state.Debate}
	final, err := retry(ctx, o, "supervisor", func(ctx context.Context) (synthesis, error) {
		return o.synthesize(ctx, in)
	})
	if err != nil {
		return err
	}
	order := domain.WorkOrder{
		WorkOrderID: "WO-" + id, TicketID: id, Department: final.Department, Severity: triage.Severity,
		Location: c.Location, Scope: final.Scope, BillingMode: domain.BillingMunicipalBudget,
		ContractorURL: o.contractorURL, EstimatedCostINR: state.Audit.EstimatedCostINR,
	}
	if state.Audit.UnderDLPWarranty {
		order.BillingMode = domain.BillingDLPWarrantyFree
		order.ContractorName, order.TenderID = state.Audit.ContractorName, state.Audit.TenderID
		order.ContractorURL = state.Audit.ContractorURL
	}
	state.WorkOrder = &order
	o.say(ctx, id, domain.DebateMessage{From: "supervisor", To: "dispatch", Message: order.Scope}, order)
	return o.gate(ctx, id, state)
}

// gate is Step 4: it pauses for a person or goes on to dispatch.
func (o *Orchestrator) gate(ctx context.Context, id string, state *domain.AgentState) error {
	var reasons []string
	if state.WorkOrder.Severity == domain.SeverityCritical {
		reasons = append(reasons, "Severity is critical.")
	}
	if state.DebateRounds > 0 {
		reasons = append(reasons, fmt.Sprintf("The agents debated for %d round(s).", state.DebateRounds))
	}
	if len(reasons) > 0 {
		return o.pause(ctx, id, *state, reasons)
	}
	return o.dispatch(ctx, id, state)
}
func needsDebate(j domain.JurisdictionDecision, a domain.AuditFinding) bool {
	return j.Confidence < minConfidence || j.BoundaryDisputeZone ||
		(a.UnderDLPWarranty && a.EstimatedCostINR > debateCostThreshold)
}

// record adds a debate turn to the checkpoint and publishes it.
func (o *Orchestrator) record(ctx context.Context, id string, state *domain.AgentState, m domain.DebateMessage, finding any) {
	state.Debate = append(state.Debate, m)
	o.say(ctx, id, m, finding)
}

func (o *Orchestrator) fanOut(ctx context.Context, id string, in caseInput) (domain.JurisdictionDecision, auditResult, error) {
	var jurisdiction domain.JurisdictionDecision
	var audit auditResult
	o.started(ctx, id, "router", "Checking which department has jurisdiction.")
	o.started(ctx, id, "auditor", "Auditing warranty, budget and weather.")
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		jurisdiction, err = retry(gctx, o, "router", func(ctx context.Context) (domain.JurisdictionDecision, error) {
			return o.route(ctx, id, in)
		})
		return err
	})
	g.Go(func() (err error) {
		audit, err = retry(gctx, o, "auditor", func(ctx context.Context) (auditResult, error) {
			return o.audit(ctx, id, in)
		})
		return err
	})
	err := g.Wait()
	return jurisdiction, audit, err
}

func (o *Orchestrator) pause(ctx context.Context, id string, state domain.AgentState, reasons []string) error {
	if err := o.db.SaveState(ctx, id, domain.StatusAwaitingHITL, state); err != nil {
		return err
	}
	o.emit(ctx, id, domain.EventHITLRequired, "orchestrator", map[string]any{"reasons": reasons, "work_order": state.WorkOrder})
	return nil
}

// Decide claims a paused ticket and records the commissioner's answer. Only one
// caller can win; follow a successful call with Resume.
func (o *Orchestrator) Decide(ctx context.Context, ticketID string, d domain.HITLDecision) error {
	if d.Approved == nil {
		return fmt.Errorf("%w: \"approved\" is required", ErrInvalidDecision)
	}
	if d.OverrideDept != "" && !d.OverrideDept.Valid() {
		return fmt.Errorf("%w: unknown department %q", ErrInvalidDecision, d.OverrideDept)
	}
	ticket, err := o.db.GetTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	ticket.State.Decision, ticket.State.Error = &d, ""
	// Claiming and recording are one statement, so a crash cannot lose the answer.
	return o.db.ClaimTicket(ctx, ticketID, domain.StatusAwaitingHITL, ticket.State)
}

// Retry claims a FAILED ticket so it can be queued again from its checkpoint.
func (o *Orchestrator) Retry(ctx context.Context, ticketID string) error {
	ticket, err := o.db.GetTicket(ctx, ticketID)
	if err != nil {
		return err
	}
	ticket.State.Error = ""
	return o.db.ClaimTicket(ctx, ticketID, domain.StatusFailed, ticket.State)
}

// Resume carries out a recorded decision, reloading state from the database.
func (o *Orchestrator) Resume(ctx context.Context, ticketID string) {
	ticket, err := o.db.GetTicket(ctx, ticketID)
	if err != nil {
		o.log.Error("cannot load ticket", "ticket_id", ticketID, "error", err)
		return
	}
	state := ticket.State
	switch {
	case ticket.Status != domain.StatusProcessing || state.Decision == nil || state.WorkOrder == nil:
		return
	case !*state.Decision.Approved:
		err = o.finish(ctx, ticketID, domain.StatusRejected, state, OutcomeRejected, "Rejected by the commissioner.")
	default:
		if dept := state.Decision.OverrideDept; dept != "" {
			state.WorkOrder.Department = dept
		}
		err = o.dispatch(ctx, ticketID, &state)
	}
	if err != nil {
		o.log.Error("resume failed", "ticket_id", ticketID, "error", err)
	}
}

// dispatch is Step 5. A failed dispatch pauses the ticket so it can be retried.
func (o *Orchestrator) dispatch(ctx context.Context, id string, state *domain.AgentState) error {
	if err := o.db.SaveState(ctx, id, domain.StatusProcessing, *state); err != nil {
		return err
	}
	o.started(ctx, id, "dispatch", "Sending the work order to the contractor over A2A.")
	// Safe to repeat: contractors recognise the work order id.
	receipt, err := retry(ctx, o, "dispatch", func(ctx context.Context) (domain.A2AReceipt, error) {
		return o.dispatcher.Dispatch(ctx, *state.WorkOrder)
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state.Error, state.Decision = err.Error(), nil
		return o.pause(ctx, id, *state, []string{"Dispatch failed, approve to retry: " + err.Error()})
	}
	state.Receipt, state.Error = &receipt, ""
	if err := o.db.SaveState(ctx, id, domain.StatusDispatched, *state); err != nil {
		return err
	}
	o.emit(ctx, id, domain.EventA2ADispatched, "dispatch", map[string]any{"work_order": state.WorkOrder, "receipt": receipt})
	return o.finish(ctx, id, domain.StatusDispatched, *state, OutcomeDispatched, receipt.Message)
}

// Interrupted lists the tickets a restart left in PROCESSING. Call it before
// accepting new tickets, so that none of them is queued twice.
func (o *Orchestrator) Interrupted(ctx context.Context) ([]domain.Ticket, error) {
	return o.db.ListByStatus(ctx, domain.StatusProcessing)
}
