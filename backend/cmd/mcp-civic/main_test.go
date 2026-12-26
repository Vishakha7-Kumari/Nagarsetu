package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nagarsetu/backend/internal/civicmcp"
	"nagarsetu/backend/internal/store"
)

func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Seed(ctx, ""); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	serverSide, clientSide := mcp.NewInMemoryTransports()
	ss, err := civicmcp.New(db, now).Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Wait() })
	return cs
}

func call[T any](t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s returned a tool error: %v", name, res.GetError())
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLookupJurisdiction(t *testing.T) {
	cs := connect(t)
	for _, tc := range []struct {
		name     string
		lat, lon float64
		found    bool
		dept     string
		dispute  bool
	}{
		{"station road", 30.89, 75.87, true, "PWD", false},
		{"model town border", 30.91, 75.85, true, "Municipal_Corp", true},
		{"industrial area", 30.91, 75.81, true, "State_Electricity_Board", false},
		{"outside", 28.6, 77.2, false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call[civicmcp.JurisdictionOutput](t, cs, civicmcp.ToolLookupJurisdiction, map[string]any{"lat": tc.lat, "lon": tc.lon})
			if got.Found != tc.found || got.PrimaryDept != tc.dept || got.BoundaryDisputeZone != tc.dispute {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestCheckDLPWarranty(t *testing.T) {
	cs := connect(t)
	for _, tc := range []struct {
		name       string
		ward       int
		text       string
		covered    bool
		contractor string
	}{
		{"active warranty", 4, "Deep pothole on Station Road", true, "ABC Infra Ltd"},
		{"expired warranty", 2, "pothole on Civil Lines Mall Road", false, "Greenfield Civil Works"},
		{"not a road defect", 4, "streetlight out on Station Road", false, ""},
		{"ward without tender", 5, "pothole near the gate", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call[civicmcp.WarrantyOutput](t, cs, civicmcp.ToolCheckDLPWarranty, map[string]any{"ward_id": tc.ward, "text": tc.text})
			if got.UnderDLPWarranty != tc.covered || got.ContractorName != tc.contractor {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestCheckWeather(t *testing.T) {
	cs := connect(t)
	for _, tc := range []struct {
		name     string
		lat, lon float64
		heavy    bool
		alerts   int
	}{
		{"civil lines heavy rain", 30.89, 75.83, true, 1},
		{"station road drizzle", 30.89, 75.87, false, 1},
		{"old city clear", 30.89, 75.81, false, 0},
		{"outside", 28.6, 77.2, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := call[civicmcp.WeatherOutput](t, cs, civicmcp.ToolCheckWeather, map[string]any{"lat": tc.lat, "lon": tc.lon})
			if got.HeavyRainAlert != tc.heavy || len(got.Alerts) != tc.alerts {
				t.Errorf("got %+v", got)
			}
		})
	}
}
