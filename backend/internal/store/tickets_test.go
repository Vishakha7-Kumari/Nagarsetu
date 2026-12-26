package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"nagarsetu/backend/internal/domain"
)

func TestMigrationKeepsTicketsAndEvents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	oldSchema := strings.Replace(schema, ",'FAILED'", "", 1)
	for _, stmt := range []string{
		oldSchema,
		`INSERT INTO tickets VALUES ('NS-OLD','REJECTED','{"description":"x"}','{}',1,1)`,
		`INSERT INTO ticket_events VALUES ('NS-OLD',1,'agent_started','intake',NULL,1)`,
	} {
		if _, err := old.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveState(ctx, "NS-OLD", domain.StatusFailed, domain.AgentState{}); err != nil {
		t.Fatalf("FAILED not accepted after migration: %v", err)
	}
	events, err := s.EventsSince(ctx, "NS-OLD", 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("events after migration: %d, %v", len(events), err)
	}
}

func TestPaging(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	want := map[string]bool{}
	for range 5 {
		ticket, err := s.CreateTicket(ctx, domain.Complaint{Description: "x"})
		if err != nil {
			t.Fatal(err)
		}
		want[ticket.TicketID] = true
	}
	cursor, pages := "", 0
	for {
		tickets, next, err := s.ListPage(ctx, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, ticket := range tickets {
			if !want[ticket.TicketID] {
				t.Errorf("ticket %s repeated or unknown", ticket.TicketID)
			}
			delete(want, ticket.TicketID)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if pages != 3 || len(want) != 0 {
		t.Errorf("pages = %d, missed %d", pages, len(want))
	}
	if _, _, err := s.ListPage(ctx, 2, "nonsense"); !errors.Is(err, ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
}

func TestStats(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		status domain.TicketStatus
		mode   domain.BillingMode
	}{
		{domain.StatusDispatched, domain.BillingDLPWarrantyFree},
		{domain.StatusDispatched, domain.BillingMunicipalBudget},
		{domain.StatusRejected, domain.BillingDLPWarrantyFree},
	} {
		ticket, err := s.CreateTicket(ctx, domain.Complaint{Description: "x"})
		if err != nil {
			t.Fatal(err)
		}
		state := domain.AgentState{WorkOrder: &domain.WorkOrder{BillingMode: tc.mode, EstimatedCostINR: 1000}}
		if err := s.SaveState(ctx, ticket.TicketID, tc.status, state); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.SavedINR != 1000 || got.ByStatus[domain.StatusDispatched] != 2 {
		t.Errorf("stats = %+v", got)
	}
}
