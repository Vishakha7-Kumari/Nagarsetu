package agents

import (
	"context"
	"fmt"
	"strings"

	"nagarsetu/backend/internal/domain"
)

type critique struct {
	Challenge string `json:"challenge"`
	Satisfied bool   `json:"satisfied"`
}

type synthesis struct {
	Department domain.Department `json:"department"`
	Scope      string            `json:"scope"`
}

// challenge is Agent 4's debate turn.
func (o *Orchestrator) challenge(ctx context.Context, in caseInput) (critique, error) {
	return runAgent[critique](ctx, agentSpec{
		name: "supervisor", llm: o.models.Supervisor, instruction: critiqueInstruction, schema: critiqueSchema,
	}, in)
}

// synthesize is Agent 4's final turn: it settles the department and scope.
func (o *Orchestrator) synthesize(ctx context.Context, in caseInput) (synthesis, error) {
	out, err := runAgent[synthesis](ctx, agentSpec{
		name: "supervisor", llm: o.models.Supervisor, instruction: synthesisInstruction, schema: synthesisSchema,
	}, in)
	if err != nil {
		return out, err
	}
	if !out.Department.Valid() || strings.TrimSpace(out.Scope) == "" {
		return out, fmt.Errorf("supervisor: incomplete work order %+v", out)
	}
	return out, nil
}
