package agents

import (
	"context"
	"fmt"

	"nagarsetu/backend/internal/civicmcp"
	"nagarsetu/backend/internal/domain"
)

// auditResult pairs the finding with the tool facts the orchestrator needs.
type auditResult struct {
	finding   domain.AuditFinding
	endpoint  string
	heavyRain bool
}

// audit is Agent 3: the budget and DLP warranty auditor. Warranty and weather
// facts come from the MCP tool results, not from the model's reply.
func (o *Orchestrator) audit(ctx context.Context, ticketID string, in caseInput) (auditResult, error) {
	var out auditResult
	calls := o.newToolRecorder(ctx, ticketID, "auditor", map[string]map[string]any{
		civicmcp.ToolCheckDLPWarranty: {"ward_id": in.WardID, "text": in.Description},
		civicmcp.ToolCheckWeather:     {"lat": in.Latitude, "lon": in.Longitude},
	})
	reply, err := runAgent[domain.AuditFinding](ctx, o.withTools(agentSpec{
		name: "dlp_auditor", llm: o.models.Fast, instruction: auditorInstruction, schema: auditorSchema,
	}, calls), in)
	if err != nil {
		return out, err
	}
	var warranty civicmcp.WarrantyOutput
	if err := calls.result(civicmcp.ToolCheckDLPWarranty, &warranty); err != nil {
		return out, fmt.Errorf("auditor: %w", err)
	}
	var weather civicmcp.WeatherOutput
	if err := calls.result(civicmcp.ToolCheckWeather, &weather); err != nil {
		return out, fmt.Errorf("auditor: %w", err)
	}
	out.finding = domain.AuditFinding{
		UnderDLPWarranty: warranty.UnderDLPWarranty,
		WeatherRisk:      reply.WeatherRisk,
		Reasoning:        reply.Reasoning,
	}
	if warranty.UnderDLPWarranty {
		out.finding.ContractorName, out.finding.TenderID = warranty.ContractorName, warranty.TenderID
		out.endpoint = warranty.ContractorEndpoint
	}
	out.heavyRain = weather.HeavyRainAlert
	return out, nil
}

// rateCard is the planning estimate in rupees, by category and severity
// (low, medium, high, critical).
var rateCard = map[string][4]int64{
	"road":        {8_000, 18_000, 35_000, 90_000},
	"drainage":    {12_000, 30_000, 60_000, 120_000},
	"electrical":  {10_000, 25_000, 75_000, 150_000},
	"streetlight": {3_000, 6_000, 12_000, 30_000},
	"sanitation":  {4_000, 9_000, 20_000, 45_000},
	"water":       {8_000, 20_000, 45_000, 100_000},
	"other":       {5_000, 15_000, 30_000, 60_000},
}

func estimateCost(category string, severity domain.Severity) int64 {
	rates, ok := rateCard[category]
	if !ok {
		rates = rateCard["other"]
	}
	switch severity {
	case domain.SeverityLow:
		return rates[0]
	case domain.SeverityMedium:
		return rates[1]
	case domain.SeverityHigh:
		return rates[2]
	default:
		return rates[3]
	}
}
