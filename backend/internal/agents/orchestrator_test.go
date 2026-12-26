package agents

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"nagarsetu/backend/internal/a2a"
	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/mockcontractor"
	"nagarsetu/backend/internal/store"
)

type flaky struct {
	fail bool
	next Dispatcher
}

func (f *flaky) Dispatch(ctx context.Context, w domain.WorkOrder) (domain.A2AReceipt, error) {
	if f.fail {
		return domain.A2AReceipt{}, errors.New("contractor offline")
	}
	return f.next.Dispatch(ctx, w)
}

func newHarness(t *testing.T) (*Orchestrator, *store.Store, *flaky) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	contractor := httptest.NewServer(mockcontractor.NewHandler())
	t.Cleanup(contractor.Close)
	url := contractor.URL + "/a2a/tasks"
	if err := db.Seed(ctx, url); err != nil {
		t.Fatal(err)
	}
	toolset, err := NewInProcessToolset(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := &flaky{next: a2a.New()}
	o := New(Config{
		Store: db, Models: NewOfflineModels(), Toolset: toolset, Dispatcher: dispatcher,
		ContractorURL: url, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Policy: Policy{Attempts: 3, Timeout: 5 * time.Second, Backoff: time.Millisecond},
	})
	return o, db, dispatcher
}

func submit(t *testing.T, o *Orchestrator, db *store.Store, text string, lat, lon float64) domain.Ticket {
	t.Helper()
	ctx := context.Background()
	created, err := db.CreateTicket(ctx, domain.Complaint{Description: text, Location: domain.GPS{Latitude: lat, Longitude: lon}})
	if err != nil {
		t.Fatal(err)
	}
	o.Process(ctx, created.TicketID)
	return reload(t, db, created.TicketID)
}

func reload(t *testing.T, db *store.Store, id string) domain.Ticket {
	t.Helper()
	ticket, err := db.GetTicket(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return ticket
}

func count(t *testing.T, db *store.Store, id string, typ domain.EventType) int {
	t.Helper()
	events, err := db.EventsSince(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

// The four scenarios use the same text and coordinates as the frontend presets.
const (
	scenarioA = "Deep pothole on Station Road near the railway station, two-wheelers are swerving to avoid it."
	scenarioB = "Exposed transformer wire hanging over an open drain near the Model Town border. Children walk past here."
	scenarioC = "Clogged storm drain in Civil Lines, water is starting to back up onto the street."
	scenarioD = "lol blurry selfie with my friends at the party"
)

func TestScenarios(t *testing.T) {
	for _, tc := range []struct {
		name     string
		text     string
		lat, lon float64
		status   domain.TicketStatus
		severity domain.Severity
		rounds   int
		billing  domain.BillingMode
		tools    int
	}{
		{"A warranty", scenarioA, 30.89, 75.87, domain.StatusDispatched, domain.SeverityHigh, 0, domain.BillingDLPWarrantyFree, 3},
		{"B dispute", scenarioB, 30.91, 75.85, domain.StatusAwaitingHITL, domain.SeverityCritical, 2, domain.BillingMunicipalBudget, 9},
		{"C weather", scenarioC, 30.89, 75.83, domain.StatusAwaitingHITL, domain.SeverityCritical, 0, domain.BillingMunicipalBudget, 3},
		{"D spam", scenarioD, 30.89, 75.81, domain.StatusRejected, domain.SeverityLow, 0, "", 0},
		{"outside city", scenarioA, 28.6, 77.2, domain.StatusRejected, domain.SeverityHigh, 0, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, db, _ := newHarness(t)
			got := submit(t, o, db, tc.text, tc.lat, tc.lon)
			if got.Status != tc.status || got.State.Error != "" {
				t.Fatalf("status = %s (error %q), want %s", got.Status, got.State.Error, tc.status)
			}
			if got.State.Triage.Severity != tc.severity || got.State.DebateRounds != tc.rounds {
				t.Errorf("severity %s rounds %d, want %s %d", got.State.Triage.Severity, got.State.DebateRounds, tc.severity, tc.rounds)
			}
			if tc.billing != "" && (got.State.WorkOrder == nil || got.State.WorkOrder.BillingMode != tc.billing) {
				t.Errorf("work order = %+v", got.State.WorkOrder)
			}
			if n := count(t, db, got.TicketID, domain.EventMCPToolCalled); n != tc.tools {
				t.Errorf("tool calls = %d, want %d", n, tc.tools)
			}
		})
	}
}

func decision(approved bool, dept domain.Department) domain.HITLDecision {
	return domain.HITLDecision{Approved: &approved, OverrideDept: dept}
}

func TestHumanDecision(t *testing.T) {
	ctx := context.Background()
	o, db, _ := newHarness(t)
	approved := submit(t, o, db, scenarioB, 30.91, 75.85)
	if err := o.Decide(ctx, approved.TicketID, decision(true, domain.DeptPWD)); err != nil {
		t.Fatal(err)
	}
	if err := o.Decide(ctx, approved.TicketID, decision(true, "")); !errors.Is(err, store.ErrStatusConflict) {
		t.Errorf("second decision: %v", err)
	}
	o.Resume(ctx, approved.TicketID)
	got := reload(t, db, approved.TicketID)
	if got.Status != domain.StatusDispatched || got.State.Receipt == nil || got.State.WorkOrder.Department != domain.DeptPWD {
		t.Errorf("approved ticket: %s %+v", got.Status, got.State.WorkOrder)
	}

	rejected := submit(t, o, db, scenarioC, 30.89, 75.83)
	if err := o.Decide(ctx, rejected.TicketID, decision(false, "")); err != nil {
		t.Fatal(err)
	}
	o.Resume(ctx, rejected.TicketID)
	if got := reload(t, db, rejected.TicketID); got.Status != domain.StatusRejected || got.State.Receipt != nil {
		t.Errorf("rejected ticket: %s %+v", got.Status, got.State.Receipt)
	}
	if err := o.Decide(ctx, rejected.TicketID, domain.HITLDecision{}); !errors.Is(err, ErrInvalidDecision) {
		t.Errorf("empty decision: %v", err)
	}
}

func TestDispatchFailureCanBeRetried(t *testing.T) {
	ctx := context.Background()
	o, db, dispatcher := newHarness(t)
	dispatcher.fail = true
	ticket := submit(t, o, db, scenarioA, 30.89, 75.87)
	if ticket.Status != domain.StatusAwaitingHITL || ticket.State.Error == "" {
		t.Fatalf("status = %s, error = %q", ticket.Status, ticket.State.Error)
	}
	dispatcher.fail = false
	if err := o.Decide(ctx, ticket.TicketID, decision(true, "")); err != nil {
		t.Fatal(err)
	}
	o.Resume(ctx, ticket.TicketID)
	if got := reload(t, db, ticket.TicketID); got.Status != domain.StatusDispatched {
		t.Errorf("status = %s, error = %q", got.Status, got.State.Error)
	}
}

func TestSubscribeIsSignalled(t *testing.T) {
	o, db, _ := newHarness(t)
	ctx := context.Background()
	created, err := db.CreateTicket(ctx, domain.Complaint{Description: scenarioD, Location: domain.GPS{Latitude: 30.89, Longitude: 75.81}})
	if err != nil {
		t.Fatal(err)
	}
	signal, cancel := o.Subscribe(created.TicketID)
	defer cancel()
	o.Process(ctx, created.TicketID)
	select {
	case <-signal:
	default:
		t.Error("no signal")
	}
}

func TestRecoverFinishesInterruptedTickets(t *testing.T) {
	o, db, _ := newHarness(t)
	ctx := context.Background()
	created, err := db.CreateTicket(ctx, domain.Complaint{Description: scenarioA, Location: domain.GPS{Latitude: 30.89, Longitude: 75.87}})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := o.Interrupted(ctx)
	if err != nil || len(pending) != 1 {
		t.Fatalf("Interrupted = %d tickets, err %v", len(pending), err)
	}
	for _, ticket := range pending {
		o.Handle(ctx, ticket.TicketID)
	}
	if got := reload(t, db, created.TicketID); got.Status != domain.StatusDispatched {
		t.Errorf("status = %s, error = %q", got.Status, got.State.Error)
	}
}
