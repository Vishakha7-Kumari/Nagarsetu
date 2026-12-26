package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"nagarsetu/backend/internal/domain"
)

// ErrBadCursor means a paging cursor was not produced by ListPage.
var ErrBadCursor = errors.New("store: invalid cursor")

// migrate upgrades databases created before the FAILED status existed. SQLite
// cannot alter a CHECK constraint, so the table is rebuilt.
func (s *Store) migrate(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var ddl string
	if err := conn.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'tickets'`).Scan(&ddl); err != nil {
		return err
	}
	if !strings.Contains(ddl, "'FAILED'") {
		// Off while the table is swapped, or dropping it would delete its events.
		if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return err
		}
		defer conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`) //nolint:errcheck

		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback() //nolint:errcheck // no-op after Commit
		for _, stmt := range []string{
			strings.Replace(ticketsTable, "tickets", "tickets_new", 1),
			`INSERT INTO tickets_new SELECT ` + ticketColumns + ` FROM tickets`,
			`DROP TABLE tickets`,
			`ALTER TABLE tickets_new RENAME TO tickets`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	_, err = conn.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS idx_tickets_page ON tickets(created_at, ticket_id);
		CREATE INDEX IF NOT EXISTS idx_tickets_status ON tickets(status);`)
	return err
}

// ClaimTicket moves a ticket from one status back to PROCESSING and stores its
// new state in a single statement. Only one of several callers succeeds.
func (s *Store) ClaimTicket(ctx context.Context, id string, from domain.TicketStatus, state domain.AgentState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("store: encode state: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tickets SET status = ?, state_json = ?, updated_at = ? WHERE ticket_id = ? AND status = ?`,
		domain.StatusProcessing, string(raw), s.now().UnixNano(), id, from)
	if err != nil {
		return fmt.Errorf("store: claim: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: claim: %w", err)
	}
	if n == 1 {
		return nil
	}
	if _, err := s.GetTicket(ctx, id); err != nil {
		return err
	}
	return ErrStatusConflict
}

func (s *Store) queryTickets(ctx context.Context, clause string, args ...any) ([]domain.Ticket, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+ticketColumns+` FROM tickets `+clause, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query tickets: %w", err)
	}
	defer rows.Close()

	out := []domain.Ticket{} // encodes as [] rather than null
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("store: query tickets: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListPage returns up to limit tickets, newest first, starting after cursor.
// next is empty on the last page.
func (s *Store) ListPage(ctx context.Context, limit int, cursor string) (tickets []domain.Ticket, next string, err error) {
	clause, args := "", []any{}
	if cursor != "" {
		at, id, ok := strings.Cut(cursor, "_")
		nanos, parseErr := strconv.ParseInt(at, 10, 64)
		if !ok || parseErr != nil {
			return nil, "", ErrBadCursor
		}
		clause, args = "WHERE (created_at, ticket_id) < (?, ?) ", []any{nanos, id}
	}
	// One extra row tells whether there is another page.
	tickets, err = s.queryTickets(ctx, clause+"ORDER BY created_at DESC, ticket_id DESC LIMIT ?", append(args, limit+1)...)
	if err != nil || len(tickets) <= limit {
		return tickets, "", err
	}
	tickets = tickets[:limit]
	last := tickets[limit-1]
	return tickets, fmt.Sprintf("%d_%s", last.CreatedAt.UnixNano(), last.TicketID), nil
}

// ListByStatus returns every ticket in one status, oldest first.
func (s *Store) ListByStatus(ctx context.Context, status domain.TicketStatus) ([]domain.Ticket, error) {
	return s.queryTickets(ctx, "WHERE status = ? ORDER BY created_at, ticket_id", status)
}

// Stats summarises all tickets.
type Stats struct {
	ByStatus map[domain.TicketStatus]int `json:"by_status"`
	// SavedINR is the estimated cost of dispatched warranty repairs.
	SavedINR int64 `json:"saved_inr"`
}

// Stats counts tickets and totals the money saved under warranty.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	out := Stats{ByStatus: map[domain.TicketStatus]int{}}
	rows, err := s.db.QueryContext(ctx, `
		SELECT status, COUNT(*),
		       COALESCE(SUM(CASE WHEN status = 'DISPATCHED'
		           AND json_extract(state_json, '$.work_order.billing_mode') = 'DLP_WARRANTY_FREE'
		           THEN json_extract(state_json, '$.work_order.estimated_cost_inr') ELSE 0 END), 0)
		FROM tickets GROUP BY status`)
	if err != nil {
		return out, fmt.Errorf("store: stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var status domain.TicketStatus
		var count int
		var saved int64
		if err := rows.Scan(&status, &count, &saved); err != nil {
			return out, fmt.Errorf("store: stats: %w", err)
		}
		out.ByStatus[status] = count
		out.SavedINR += saved
	}
	return out, rows.Err()
}

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
