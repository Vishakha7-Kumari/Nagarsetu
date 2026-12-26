// Package civicmcp exposes the municipal database as MCP tools.
package civicmcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/store"
)

// Tool names.
const (
	ToolLookupJurisdiction = "lookup_jurisdiction"
	ToolCheckDLPWarranty   = "check_dlp_warranty"
	ToolCheckWeather       = "check_weather"
)

const (
	// HeavyRainWindowHours is how far ahead a heavy alert escalates severity.
	HeavyRainWindowHours = 12
	forecastHours        = 48
)

// roadDefectTerms mark complaints that a road construction warranty can cover.
var roadDefectTerms = []string{"pothole", "road surface", "asphalt", "crack", "cave-in", "crater", "carriageway", "resurfac", "subsid", "broken road"}

// LocationInput is a coordinate argument.
type LocationInput struct {
	Lat float64 `json:"lat" jsonschema:"latitude in decimal degrees"`
	Lon float64 `json:"lon" jsonschema:"longitude in decimal degrees"`
}

// JurisdictionOutput is the result of lookup_jurisdiction.
type JurisdictionOutput struct {
	Found                  bool     `json:"found"`
	WardID                 int      `json:"ward_id"`
	WardName               string   `json:"ward_name"`
	PrimaryDept            string   `json:"primary_dept"`
	BoundaryDisputeZone    bool     `json:"boundary_dispute_zone"`
	OverlappingDepartments []string `json:"overlapping_departments"`
	SQL                    string   `json:"sql"`
}

// WarrantyInput is the argument of check_dlp_warranty.
type WarrantyInput struct {
	WardID int    `json:"ward_id" jsonschema:"ward identifier"`
	Text   string `json:"text" jsonschema:"the citizen's complaint text"`
}

// WarrantyOutput is the result of check_dlp_warranty.
type WarrantyOutput struct {
	UnderDLPWarranty   bool   `json:"under_dlp_warranty"`
	TenderID           string `json:"tender_id"`
	RoadName           string `json:"road_name"`
	ContractorName     string `json:"contractor_name"`
	ContractorEndpoint string `json:"contractor_a2a_endpoint"`
	DLPExpiryDate      string `json:"dlp_expiry_date"`
	Note               string `json:"note"`
	SQL                string `json:"sql"`
}

// WeatherOutput is the result of check_weather.
type WeatherOutput struct {
	WardID         int                   `json:"ward_id"`
	HeavyRainAlert bool                  `json:"heavy_rain_alert"`
	Summary        string                `json:"summary"`
	Alerts         []domain.WeatherAlert `json:"alerts"`
	SQL            string                `json:"sql"`
}

type tools struct {
	db  *store.Store
	now func() time.Time
}

// New builds the MCP server. now may be nil, meaning time.Now.
func New(db *store.Store, now func() time.Time) *mcp.Server {
	if now == nil {
		now = time.Now
	}
	t := &tools{db: db, now: now}
	s := mcp.NewServer(&mcp.Implementation{Name: "nagarsetu-civic", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: ToolLookupJurisdiction, Description: "Find the ward and responsible department for a coordinate."}, t.jurisdiction)
	mcp.AddTool(s, &mcp.Tool{Name: ToolCheckDLPWarranty, Description: "Check whether a road defect in a ward is covered by a contractor's Defect Liability Period."}, t.warranty)
	mcp.AddTool(s, &mcp.Tool{Name: ToolCheckWeather, Description: "Get rainfall alerts for a coordinate."}, t.weather)
	return s
}

func (t *tools) jurisdiction(ctx context.Context, _ *mcp.CallToolRequest, in LocationInput) (*mcp.CallToolResult, JurisdictionOutput, error) {
	out := JurisdictionOutput{
		OverlappingDepartments: []string{},
		SQL:                    fmt.Sprintf("SELECT * FROM gis_wards WHERE %.5f BETWEEN lat bounds AND %.5f BETWEEN lon bounds", in.Lat, in.Lon),
	}
	w, err := t.db.WardByLocation(ctx, domain.GPS{Latitude: in.Lat, Longitude: in.Lon})
	if errors.Is(err, store.ErrNotFound) {
		return nil, out, nil
	}
	if err != nil {
		return nil, out, err
	}
	out.Found, out.WardID, out.WardName = true, w.WardID, w.WardName
	out.PrimaryDept, out.BoundaryDisputeZone = string(w.PrimaryDept), w.BoundaryDisputeZone
	if w.BoundaryDisputeZone {
		out.OverlappingDepartments = []string{string(domain.DeptPWD), string(domain.DeptMunicipalCorp)}
	}
	return nil, out, nil
}

func (t *tools) warranty(ctx context.Context, _ *mcp.CallToolRequest, in WarrantyInput) (*mcp.CallToolResult, WarrantyOutput, error) {
	out := WarrantyOutput{SQL: fmt.Sprintf("SELECT * FROM road_tenders WHERE ward_id = %d ORDER BY dlp_expiry_date DESC", in.WardID)}
	text := strings.ToLower(in.Text)
	roadDefect := false
	for _, term := range roadDefectTerms {
		if strings.Contains(text, term) {
			roadDefect = true
			break
		}
	}
	if !roadDefect {
		out.Note = "Not a road surface defect, so road construction warranties do not apply."
		return nil, out, nil
	}
	tenders, err := t.db.TendersByWard(ctx, in.WardID)
	if err != nil {
		return nil, out, err
	}
	if len(tenders) == 0 {
		out.Note = "No road tender on record for this ward."
		return nil, out, nil
	}
	chosen := tenders[0]
	for _, tender := range tenders {
		if strings.Contains(text, strings.ToLower(tender.RoadName)) {
			chosen = tender
			break
		}
	}
	out.TenderID, out.RoadName = chosen.TenderID, chosen.RoadName
	out.ContractorName, out.ContractorEndpoint = chosen.ContractorName, chosen.ContractorEndpoint
	out.DLPExpiryDate = chosen.DLPExpiresOn.Format("2006-01-02")
	out.UnderDLPWarranty = chosen.UnderWarranty(t.now())
	if out.UnderDLPWarranty {
		out.Note = fmt.Sprintf("%s must repair free of charge until %s.", chosen.ContractorName, out.DLPExpiryDate)
	} else {
		out.Note = "The Defect Liability Period expired on " + out.DLPExpiryDate + "."
	}
	return nil, out, nil
}

func (t *tools) weather(ctx context.Context, _ *mcp.CallToolRequest, in LocationInput) (*mcp.CallToolResult, WeatherOutput, error) {
	out := WeatherOutput{Alerts: []domain.WeatherAlert{}, Summary: "No rainfall alerts."}
	w, err := t.db.WardByLocation(ctx, domain.GPS{Latitude: in.Lat, Longitude: in.Lon})
	if errors.Is(err, store.ErrNotFound) {
		out.Summary = "Location is outside the covered wards."
		return nil, out, nil
	}
	if err != nil {
		return nil, out, err
	}
	out.WardID = w.WardID
	out.SQL = fmt.Sprintf("SELECT * FROM weather_alerts WHERE ward_id = %d AND starts_in_hours <= %d", w.WardID, forecastHours)
	alerts, err := t.db.WeatherAlertsByWard(ctx, w.WardID, forecastHours)
	if err != nil {
		return nil, out, err
	}
	for i, a := range alerts {
		out.Alerts = append(out.Alerts, a)
		if i == 0 {
			out.Summary = fmt.Sprintf("%s rain in %d h (%d mm).", a.Intensity, a.StartsInHours, a.RainfallMM)
		}
		if a.Intensity == "heavy" && a.StartsInHours <= HeavyRainWindowHours {
			out.HeavyRainAlert = true
			out.Summary = fmt.Sprintf("Heavy rain in %d h (%d mm).", a.StartsInHours, a.RainfallMM)
		}
	}
	return nil, out, nil
}
