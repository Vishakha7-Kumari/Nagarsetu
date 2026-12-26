// Package store persists municipal reference data, tickets, checkpoints and
// telemetry events in SQLite.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"nagarsetu/backend/internal/domain"
)

var (
	// ErrNotFound means no row matched.
	ErrNotFound = errors.New("store: not found")
	// ErrStatusConflict means the ticket was not in the expected status.
	ErrStatusConflict = errors.New("store: ticket status conflict")
)

// dateLayout is how calendar dates are stored.
const dateLayout = "2006-01-02"

const schema = `
CREATE TABLE IF NOT EXISTS gis_wards (
	ward_id               INTEGER PRIMARY KEY,
	ward_name             TEXT    NOT NULL,
	min_lat               REAL    NOT NULL,
	max_lat               REAL    NOT NULL,
	min_lon               REAL    NOT NULL,
	max_lon               REAL    NOT NULL,
	primary_dept          TEXT    NOT NULL CHECK (primary_dept IN ('PWD','Municipal_Corp','State_Electricity_Board')),
	boundary_dispute_zone INTEGER NOT NULL CHECK (boundary_dispute_zone IN (0,1)),
	CHECK (min_lat < max_lat AND min_lon < max_lon)
);

CREATE TABLE IF NOT EXISTS road_tenders (
	tender_id                   TEXT    PRIMARY KEY,
	ward_id                     INTEGER NOT NULL REFERENCES gis_wards(ward_id),
	road_name                   TEXT    NOT NULL,
	contractor_name             TEXT    NOT NULL,
	contractor_a2a_endpoint     TEXT    NOT NULL,
	construction_completed_date TEXT    NOT NULL,
	dlp_expiry_date             TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_road_tenders_ward ON road_tenders(ward_id);

CREATE TABLE IF NOT EXISTS weather_alerts (
	alert_id        TEXT    PRIMARY KEY,
	ward_id         INTEGER NOT NULL REFERENCES gis_wards(ward_id),
	alert_type      TEXT    NOT NULL,
	intensity       TEXT    NOT NULL CHECK (intensity IN ('light','moderate','heavy')),
	rainfall_mm     INTEGER NOT NULL,
	starts_in_hours INTEGER NOT NULL CHECK (starts_in_hours >= 0),
	duration_hours  INTEGER NOT NULL CHECK (duration_hours > 0),
	description     TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS tickets (
	ticket_id    TEXT PRIMARY KEY,
	status       TEXT NOT NULL CHECK (status IN ('PROCESSING','AWAITING_HITL','DISPATCHED','REJECTED')),
	payload_json TEXT NOT NULL,
	state_json   TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS ticket_events (
	ticket_id  TEXT    NOT NULL REFERENCES tickets(ticket_id) ON DELETE CASCADE,
	seq        INTEGER NOT NULL,
	type       TEXT    NOT NULL,
	agent      TEXT    NOT NULL,
	data_json  TEXT,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (ticket_id, seq)
);
`

// Store is a SQLite-backed repository. It is safe for concurrent use.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (creating if needed) the database at path and applies the schema.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" || strings.Contains(path, "?") {
		return nil, fmt.Errorf("store: invalid database path %q", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: create database directory: %w", err)
	}

	// The API server and MCP server share this file, so wait on locks and
	// take the write lock when a transaction begins.
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: migrate: %w", err)
	}
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

const wardColumns = `ward_id, ward_name, min_lat, max_lat, min_lon, max_lon, primary_dept, boundary_dispute_zone`

// WardByLocation returns the ward containing the point.
func (s *Store) WardByLocation(ctx context.Context, p domain.GPS) (domain.Ward, error) {
	var w domain.Ward
	err := s.db.QueryRowContext(ctx,
		`SELECT `+wardColumns+` FROM gis_wards
		 WHERE ? >= min_lat AND ? < max_lat AND ? >= min_lon AND ? < max_lon
		 ORDER BY ward_id LIMIT 1`,
		p.Latitude, p.Latitude, p.Longitude, p.Longitude,
	).Scan(&w.WardID, &w.WardName, &w.MinLat, &w.MaxLat, &w.MinLon, &w.MaxLon, &w.PrimaryDept, &w.BoundaryDisputeZone)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Ward{}, ErrNotFound
	}
	if err != nil {
		return domain.Ward{}, fmt.Errorf("store: ward by location: %w", err)
	}
	return w, nil
}

// TendersByWard returns a ward's road tenders, latest DLP expiry first.
func (s *Store) TendersByWard(ctx context.Context, wardID int) ([]domain.RoadTender, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT tender_id, ward_id, road_name, contractor_name, contractor_a2a_endpoint,
		        construction_completed_date, dlp_expiry_date
		 FROM road_tenders WHERE ward_id = ?
		 ORDER BY dlp_expiry_date DESC, tender_id`, wardID)
	if err != nil {
		return nil, fmt.Errorf("store: tenders by ward: %w", err)
	}
	defer rows.Close()

	var out []domain.RoadTender
	for rows.Next() {
		var t domain.RoadTender
		var done, expiry string
		if err := rows.Scan(&t.TenderID, &t.WardID, &t.RoadName, &t.ContractorName, &t.ContractorEndpoint, &done, &expiry); err != nil {
			return nil, fmt.Errorf("store: scan tender: %w", err)
		}
		if t.ConstructionDoneOn, err = time.Parse(dateLayout, done); err != nil {
			return nil, fmt.Errorf("store: tender %s completion date: %w", t.TenderID, err)
		}
		if t.DLPExpiresOn, err = time.Parse(dateLayout, expiry); err != nil {
			return nil, fmt.Errorf("store: tender %s expiry date: %w", t.TenderID, err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// WeatherAlertsByWard returns a ward's alerts starting within withinHours,
// soonest first.
func (s *Store) WeatherAlertsByWard(ctx context.Context, wardID, withinHours int) ([]domain.WeatherAlert, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT alert_id, ward_id, alert_type, intensity, rainfall_mm, starts_in_hours, duration_hours, description
		 FROM weather_alerts WHERE ward_id = ? AND starts_in_hours <= ?
		 ORDER BY starts_in_hours, alert_id`, wardID, withinHours)
	if err != nil {
		return nil, fmt.Errorf("store: weather alerts: %w", err)
	}
	defer rows.Close()

	var out []domain.WeatherAlert
	for rows.Next() {
		var a domain.WeatherAlert
		if err := rows.Scan(&a.AlertID, &a.WardID, &a.AlertType, &a.Intensity, &a.RainfallMM, &a.StartsInHours, &a.DurationHours, &a.Description); err != nil {
			return nil, fmt.Errorf("store: scan weather alert: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateTicket stores a new complaint in PROCESSING status.
func (s *Store) CreateTicket(ctx context.Context, c domain.Complaint) (domain.Ticket, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return domain.Ticket{}, fmt.Errorf("store: ticket id: %w", err)
	}
	now := s.now()
	t := domain.Ticket{
		TicketID:  "NS-" + strings.ToUpper(hex.EncodeToString(b[:])),
		Status:    domain.StatusProcessing,
		Complaint: c,
		CreatedAt: now,
		UpdatedAt: now,
	}
	payload, err := json.Marshal(t.Complaint)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("store: encode complaint: %w", err)
	}
	state, err := json.Marshal(t.State)
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("store: encode state: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO tickets (ticket_id, status, payload_json, state_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		t.TicketID, t.Status, string(payload), string(state), now.UnixNano(), now.UnixNano(),
	); err != nil {
		return domain.Ticket{}, fmt.Errorf("store: insert ticket: %w", err)
	}
	return t, nil
}

const ticketColumns = `ticket_id, status, payload_json, state_json, created_at, updated_at`

func scanTicket(row interface{ Scan(...any) error }) (domain.Ticket, error) {
	var t domain.Ticket
	var payload, state string
	var created, updated int64
	if err := row.Scan(&t.TicketID, &t.Status, &payload, &state, &created, &updated); err != nil {
		return domain.Ticket{}, err
	}
	if err := json.Unmarshal([]byte(payload), &t.Complaint); err != nil {
		return domain.Ticket{}, fmt.Errorf("decode complaint of %s: %w", t.TicketID, err)
	}
	if err := json.Unmarshal([]byte(state), &t.State); err != nil {
		return domain.Ticket{}, fmt.Errorf("decode state of %s: %w", t.TicketID, err)
	}
	t.CreatedAt = time.Unix(0, created).UTC()
	t.UpdatedAt = time.Unix(0, updated).UTC()
	return t, nil
}

// GetTicket loads one ticket, including its checkpointed state.
func (s *Store) GetTicket(ctx context.Context, id string) (domain.Ticket, error) {
	t, err := scanTicket(s.db.QueryRowContext(ctx, `SELECT `+ticketColumns+` FROM tickets WHERE ticket_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Ticket{}, ErrNotFound
	}
	if err != nil {
		return domain.Ticket{}, fmt.Errorf("store: get ticket: %w", err)
	}
	return t, nil
}

// ListTickets returns every ticket, newest first.
func (s *Store) ListTickets(ctx context.Context) ([]domain.Ticket, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+ticketColumns+` FROM tickets ORDER BY created_at DESC, ticket_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list tickets: %w", err)
	}
	defer rows.Close()

	out := []domain.Ticket{} // encodes as [] rather than null
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list tickets: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveState checkpoints the agent state and sets the ticket status.
func (s *Store) SaveState(ctx context.Context, id string, status domain.TicketStatus, state domain.AgentState) error {
	if !status.Valid() {
		return fmt.Errorf("store: invalid status %q", status)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("store: encode state: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tickets SET status = ?, state_json = ?, updated_at = ? WHERE ticket_id = ?`,
		status, string(raw), s.now().UnixNano(), id)
	if err != nil {
		return fmt.Errorf("store: save state: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: save state: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// TransitionStatus moves a ticket from one status to another atomically. Only
// one of several concurrent callers succeeds, which stops a paused ticket from
// being approved, and therefore dispatched, twice.
func (s *Store) TransitionStatus(ctx context.Context, id string, from, to domain.TicketStatus) error {
	if !to.Valid() {
		return fmt.Errorf("store: invalid status %q", to)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tickets SET status = ?, updated_at = ? WHERE ticket_id = ? AND status = ?`,
		to, s.now().UnixNano(), id, from)
	if err != nil {
		return fmt.Errorf("store: transition: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: transition: %w", err)
	}
	if n == 1 {
		return nil
	}
	if _, err := s.GetTicket(ctx, id); err != nil {
		return err
	}
	return ErrStatusConflict
}

// AppendEvent records an event, assigning its sequence number and timestamp.
func (s *Store) AppendEvent(ctx context.Context, e domain.Event) (domain.Event, error) {
	e.CreatedAt = s.now()
	var data any
	if len(e.Data) > 0 {
		if !json.Valid(e.Data) {
			return domain.Event{}, fmt.Errorf("store: event data is not valid JSON")
		}
		data = string(e.Data)
	}
	// A single statement, so parallel agents cannot claim the same seq.
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO ticket_events (ticket_id, seq, type, agent, data_json, created_at)
		 SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ? FROM ticket_events WHERE ticket_id = ?
		 RETURNING seq`,
		e.TicketID, e.Type, e.Agent, data, e.CreatedAt.UnixNano(), e.TicketID,
	).Scan(&e.Seq)
	if err != nil {
		return domain.Event{}, fmt.Errorf("store: append event: %w", err)
	}
	return e, nil
}

// EventsSince returns a ticket's events with seq greater than after, in order.
func (s *Store) EventsSince(ctx context.Context, ticketID string, after int64) ([]domain.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT seq, type, agent, data_json, created_at FROM ticket_events
		 WHERE ticket_id = ? AND seq > ? ORDER BY seq`, ticketID, after)
	if err != nil {
		return nil, fmt.Errorf("store: events: %w", err)
	}
	defer rows.Close()

	var out []domain.Event
	for rows.Next() {
		e := domain.Event{TicketID: ticketID}
		var data sql.NullString
		var created int64
		if err := rows.Scan(&e.Seq, &e.Type, &e.Agent, &data, &created); err != nil {
			return nil, fmt.Errorf("store: scan event: %w", err)
		}
		if data.Valid {
			e.Data = json.RawMessage(data.String)
		}
		e.CreatedAt = time.Unix(0, created).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}
