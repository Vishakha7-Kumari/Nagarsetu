package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"nagarsetu/backend/internal/domain"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "data", "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Seed(ctx, ""); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	return s
}

func TestSeedIsIdempotent(t *testing.T) {
	s := newStore(t)
	if err := s.Seed(context.Background(), "http://elsewhere.invalid"); err != nil {
		t.Fatalf("second Seed: %v", err)
	}
	for table, want := range map[string]int{
		"gis_wards":      len(seedWards),
		"road_tenders":   len(seedTenders),
		"weather_alerts": len(seedAlerts),
	} {
		var got int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: got %d rows, want %d", table, got, want)
		}
	}
}

func TestWardByLocation(t *testing.T) {
	s := newStore(t)
	tests := []struct {
		name    string
		point   domain.GPS
		ward    int
		dispute bool
		err     error
	}{
		{"station road", domain.GPS{Latitude: 30.89, Longitude: 75.87}, 4, false, nil},
		{"model town border", domain.GPS{Latitude: 30.91, Longitude: 75.85}, 7, true, nil},
		{"civil lines", domain.GPS{Latitude: 30.89, Longitude: 75.83}, 2, false, nil},
		{"shared edge goes to upper ward", domain.GPS{Latitude: 30.89, Longitude: 75.82}, 2, false, nil},
		{"outside the city", domain.GPS{Latitude: 28.61, Longitude: 77.21}, 0, false, ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, err := s.WardByLocation(context.Background(), tc.point)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if w.WardID != tc.ward || w.BoundaryDisputeZone != tc.dispute {
				t.Errorf("got ward %d dispute %v, want %d %v", w.WardID, w.BoundaryDisputeZone, tc.ward, tc.dispute)
			}
		})
	}
}

func TestTenderWarranty(t *testing.T) {
	s := newStore(t)
	asOf := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		ward   int
		active bool
	}{{4, true}, {2, false}, {7, false}} {
		tenders, err := s.TendersByWard(context.Background(), tc.ward)
		if err != nil {
			t.Fatal(err)
		}
		if len(tenders) == 0 {
			t.Fatalf("ward %d: no tenders", tc.ward)
		}
		if got := tenders[0].UnderWarranty(asOf); got != tc.active {
			t.Errorf("ward %d: UnderWarranty = %v, want %v", tc.ward, got, tc.active)
		}
		if tenders[0].ContractorEndpoint != DefaultContractorURL {
			t.Errorf("ward %d: endpoint = %q", tc.ward, tenders[0].ContractorEndpoint)
		}
	}

	expiry := domain.RoadTender{DLPExpiresOn: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)}
	if !expiry.UnderWarranty(time.Date(2027, 1, 31, 23, 59, 0, 0, time.UTC)) {
		t.Error("expiry day should be covered")
	}
	if expiry.UnderWarranty(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("day after expiry should not be covered")
	}
}

func TestWeatherAlertWindow(t *testing.T) {
	s := newStore(t)
	for _, tc := range []struct{ ward, within, want int }{
		{2, 12, 1}, // the heavy alert behind scenario C
		{2, 3, 0},
		{4, 12, 0},
		{1, 48, 0},
	} {
		alerts, err := s.WeatherAlertsByWard(context.Background(), tc.ward, tc.within)
		if err != nil {
			t.Fatal(err)
		}
		if len(alerts) != tc.want {
			t.Errorf("ward %d within %dh: got %d alerts, want %d", tc.ward, tc.within, len(alerts), tc.want)
		}
	}
}

func TestTicketCheckpointSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	complaint := domain.Complaint{Description: "exposed wire", Location: domain.GPS{Latitude: 30.91, Longitude: 75.85}}
	ticket, err := s.CreateTicket(ctx, complaint)
	if err != nil {
		t.Fatal(err)
	}
	state := domain.AgentState{
		Triage:       &domain.TriageAssessment{Category: "electrical", Severity: domain.SeverityCritical},
		DebateRounds: 2,
	}
	if err := s.SaveState(ctx, ticket.TicketID, domain.StatusAwaitingHITL, state); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.GetTicket(ctx, ticket.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusAwaitingHITL || got.Complaint != complaint ||
		got.State.DebateRounds != 2 || got.State.Triage == nil || got.State.Triage.Severity != domain.SeverityCritical {
		t.Errorf("checkpoint not restored: %+v", got)
	}
	list, err := reopened.ListTickets(ctx)
	if err != nil || len(list) != 1 {
		t.Errorf("ListTickets = %d tickets, err %v", len(list), err)
	}
}

func TestTicketErrors(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.GetTicket(ctx, "NS-MISSING"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetTicket: %v", err)
	}
	if err := s.SaveState(ctx, "NS-MISSING", domain.StatusRejected, domain.AgentState{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveState: %v", err)
	}
	if err := s.SaveState(ctx, "NS-MISSING", "BOGUS", domain.AgentState{}); err == nil {
		t.Error("SaveState accepted an invalid status")
	}
	err := s.TransitionStatus(ctx, "NS-MISSING", domain.StatusAwaitingHITL, domain.StatusProcessing)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("TransitionStatus: %v", err)
	}
}

func TestOnlyOneDecisionWins(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ticket, err := s.CreateTicket(ctx, domain.Complaint{Description: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveState(ctx, ticket.TicketID, domain.StatusAwaitingHITL, domain.AgentState{}); err != nil {
		t.Fatal(err)
	}

	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			errs <- s.TransitionStatus(ctx, ticket.TicketID, domain.StatusAwaitingHITL, domain.StatusProcessing)
		})
	}
	wg.Wait()
	close(errs)

	won := 0
	for err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrStatusConflict):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d callers claimed the ticket, want 1", won)
	}
}

func TestEventsFromParallelAgents(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ticket, err := s.CreateTicket(ctx, domain.Complaint{Description: "x"})
	if err != nil {
		t.Fatal(err)
	}

	const n = 20
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			if _, err := s.AppendEvent(ctx, domain.Event{
				TicketID: ticket.TicketID, Type: domain.EventAgentStarted, Agent: "router",
				Data: json.RawMessage(`{"ok":true}`),
			}); err != nil {
				t.Errorf("AppendEvent: %v", err)
			}
		})
	}
	wg.Wait()

	events, err := s.EventsSince(ctx, ticket.TicketID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != n {
		t.Fatalf("got %d events, want %d", len(events), n)
	}
	for i, e := range events {
		if e.Seq != int64(i+1) {
			t.Fatalf("event %d has seq %d", i, e.Seq)
		}
	}
	rest, err := s.EventsSince(ctx, ticket.TicketID, n-2)
	if err != nil || len(rest) != 2 {
		t.Errorf("resume: got %d events, err %v", len(rest), err)
	}
	if _, err := s.AppendEvent(ctx, domain.Event{TicketID: "NS-MISSING", Type: domain.EventAgentStarted}); err == nil {
		t.Error("event for an unknown ticket was accepted")
	}
}
