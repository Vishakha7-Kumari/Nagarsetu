package store

import (
	"context"
	"database/sql"
	"fmt"

	"nagarsetu/backend/internal/domain"
)

// DefaultContractorURL is the local mock contractor's task endpoint.
const DefaultContractorURL = "http://localhost:8082/a2a/tasks"

// The demo city is a 2 x 4 grid of wards laid over central Ludhiana. Wards,
// tenders, contractors and forecasts are fictional.
var seedWards = []domain.Ward{
	{WardID: 1, WardName: "Old City", MinLat: 30.88, MaxLat: 30.90, MinLon: 75.80, MaxLon: 75.82, PrimaryDept: domain.DeptMunicipalCorp},
	{WardID: 2, WardName: "Civil Lines", MinLat: 30.88, MaxLat: 30.90, MinLon: 75.82, MaxLon: 75.84, PrimaryDept: domain.DeptMunicipalCorp},
	{WardID: 3, WardName: "Sarabha Nagar", MinLat: 30.88, MaxLat: 30.90, MinLon: 75.84, MaxLon: 75.86, PrimaryDept: domain.DeptMunicipalCorp},
	{WardID: 4, WardName: "Station Road", MinLat: 30.88, MaxLat: 30.90, MinLon: 75.86, MaxLon: 75.88, PrimaryDept: domain.DeptPWD},
	{WardID: 5, WardName: "Industrial Area", MinLat: 30.90, MaxLat: 30.92, MinLon: 75.80, MaxLon: 75.82, PrimaryDept: domain.DeptStateElectricity},
	{WardID: 6, WardName: "BRS Nagar", MinLat: 30.90, MaxLat: 30.92, MinLon: 75.82, MaxLon: 75.84, PrimaryDept: domain.DeptPWD},
	{WardID: 7, WardName: "Model Town Border", MinLat: 30.90, MaxLat: 30.92, MinLon: 75.84, MaxLon: 75.86, PrimaryDept: domain.DeptMunicipalCorp, BoundaryDisputeZone: true},
	{WardID: 8, WardName: "Focal Point", MinLat: 30.90, MaxLat: 30.92, MinLon: 75.86, MaxLon: 75.88, PrimaryDept: domain.DeptPWD},
}

type seedTender struct {
	id         string
	wardID     int
	road       string
	contractor string
	completed  string
	expiry     string
}

var seedTenders = []seedTender{
	// Active warranties.
	{"TND-2025-W04-011", 4, "Station Road", "ABC Infra Ltd", "2025-03-31", "2028-03-31"},
	{"TND-2025-W06-007", 6, "BRS Nagar Main Road", "Sutlej Roadworks Pvt Ltd", "2025-09-15", "2028-09-15"},
	{"TND-2024-W08-019", 8, "Focal Point Link Road", "Doaba Constructions", "2024-12-20", "2027-12-20"},
	{"TND-2025-W03-004", 3, "Sarabha Nagar Market Road", "Malwa Buildtech", "2025-01-10", "2027-01-31"},
	// Expired in 2024.
	{"TND-2021-W02-002", 2, "Civil Lines Mall Road", "Greenfield Civil Works", "2021-08-01", "2024-08-01"},
	{"TND-2021-W07-014", 7, "Model Town Extension Road", "Pioneer Asphalt Co", "2021-05-20", "2024-05-20"},
	{"TND-2021-W01-009", 1, "Chaura Bazaar Road", "Heritage Paving Co", "2021-02-28", "2024-02-28"},
}

var seedAlerts = []domain.WeatherAlert{
	{AlertID: "WX-W02-HEAVY", WardID: 2, AlertType: "rainfall", Intensity: "heavy", RainfallMM: 85, StartsInHours: 6, DurationHours: 8, Description: "Heavy rainfall alert: waterlogging likely in low-lying streets."},
	{AlertID: "WX-W04-LIGHT", WardID: 4, AlertType: "rainfall", Intensity: "light", RainfallMM: 4, StartsInHours: 30, DurationHours: 2, Description: "Light drizzle expected."},
	{AlertID: "WX-W07-MODERATE", WardID: 7, AlertType: "rainfall", Intensity: "moderate", RainfallMM: 22, StartsInHours: 18, DurationHours: 4, Description: "Moderate showers expected."},
}

// Seed loads the demo reference data into each table that is empty.
// contractorURL is the A2A endpoint recorded on every tender; an empty value
// means DefaultContractorURL.
func (s *Store) Seed(ctx context.Context, contractorURL string) error {
	if contractorURL == "" {
		contractorURL = DefaultContractorURL
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: seed: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	// Wards come first: the other tables reference them.
	err = seedIfEmpty(ctx, tx, "gis_wards", func() error {
		for _, w := range seedWards {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO gis_wards (`+wardColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				w.WardID, w.WardName, w.MinLat, w.MaxLat, w.MinLon, w.MaxLon, w.PrimaryDept, w.BoundaryDisputeZone,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	err = seedIfEmpty(ctx, tx, "road_tenders", func() error {
		for _, t := range seedTenders {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO road_tenders (tender_id, ward_id, road_name, contractor_name,
				 contractor_a2a_endpoint, construction_completed_date, dlp_expiry_date)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				t.id, t.wardID, t.road, t.contractor, contractorURL, t.completed, t.expiry,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	err = seedIfEmpty(ctx, tx, "weather_alerts", func() error {
		for _, a := range seedAlerts {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO weather_alerts (alert_id, ward_id, alert_type, intensity, rainfall_mm,
				 starts_in_hours, duration_hours, description) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				a.AlertID, a.WardID, a.AlertType, a.Intensity, a.RainfallMM, a.StartsInHours, a.DurationHours, a.Description,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: seed commit: %w", err)
	}
	return nil
}

// seedIfEmpty runs insert when table has no rows. table is always a constant
// from this file.
func seedIfEmpty(ctx context.Context, tx *sql.Tx, table string, insert func() error) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		return fmt.Errorf("store: count %s: %w", table, err)
	}
	if n > 0 {
		return nil
	}
	if err := insert(); err != nil {
		return fmt.Errorf("store: seed %s: %w", table, err)
	}
	return nil
}
