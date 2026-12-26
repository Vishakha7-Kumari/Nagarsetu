package agents

import (
	"context"
	"fmt"

	"nagarsetu/backend/internal/civicmcp"
	"nagarsetu/backend/internal/domain"
)

// route is Agent 2: the jurisdiction router. Ward facts come from the MCP tool
// result, not from the model's reply.
func (o *Orchestrator) route(ctx context.Context, ticketID string, in caseInput) (domain.JurisdictionDecision, error) {
	calls := o.newToolRecorder(ctx, ticketID, "router", map[string]map[string]any{
		civicmcp.ToolLookupJurisdiction: {"lat": in.Latitude, "lon": in.Longitude},
	})
	out, err := runAgent[domain.JurisdictionDecision](ctx, o.withTools(agentSpec{
		name: "jurisdiction_router", llm: o.models.Fast, instruction: routerInstruction, schema: routerSchema,
	}, calls), in)
	if err != nil {
		return out, err
	}
	var ward civicmcp.JurisdictionOutput
	if err := calls.result(civicmcp.ToolLookupJurisdiction, &ward); err != nil {
		return out, fmt.Errorf("router: %w", err)
	}
	if !out.Department.Valid() {
		return out, fmt.Errorf("router: unknown department %q", out.Department)
	}
	out.Confidence = min(max(out.Confidence, 0), 1)
	out.WardID, out.WardName, out.BoundaryDisputeZone = ward.WardID, ward.WardName, ward.BoundaryDisputeZone
	return out, nil
}
