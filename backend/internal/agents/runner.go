package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/agent/llmagent"
	"google.golang.org/adk/model"
	"google.golang.org/adk/model/gemini"
	"google.golang.org/adk/runner"
	"google.golang.org/adk/session"
	"google.golang.org/adk/tool"
	"google.golang.org/genai"
)

// Models are the LLMs behind the agents.
type Models struct {
	Fast       model.LLM // intake, router, auditor
	Supervisor model.LLM
	Mode       string // "gemini" or "offline"
}

// NewGeminiModels connects to the Gemini API.
func NewGeminiModels(ctx context.Context, apiKey, fast, supervisor string) (Models, error) {
	cfg := &genai.ClientConfig{APIKey: apiKey, Backend: genai.BackendGeminiAPI}
	f, err := gemini.NewModel(ctx, fast, cfg)
	if err != nil {
		return Models{}, fmt.Errorf("agents: model %s: %w", fast, err)
	}
	s, err := gemini.NewModel(ctx, supervisor, cfg)
	if err != nil {
		return Models{}, fmt.Errorf("agents: model %s: %w", supervisor, err)
	}
	return Models{Fast: f, Supervisor: s, Mode: "gemini"}, nil
}

type agentSpec struct {
	name        string
	llm         model.LLM
	instruction string
	schema      *genai.Schema
	toolsets    []tool.Toolset
	before      []llmagent.BeforeToolCallback
	after       []llmagent.AfterToolCallback
}

// runAgent runs one ADK agent for a single turn and decodes its structured reply.
func runAgent[T any](ctx context.Context, spec agentSpec, input any, extra ...*genai.Part) (T, error) {
	var out T
	a, err := llmagent.New(llmagent.Config{
		Name:  spec.name,
		Model: spec.llm,
		// A provider, so braces in the text are not treated as templates.
		InstructionProvider:      func(agent.ReadonlyContext) (string, error) { return spec.instruction, nil },
		OutputSchema:             spec.schema,
		Toolsets:                 spec.toolsets,
		BeforeToolCallbacks:      spec.before,
		AfterToolCallbacks:       spec.after,
		DisallowTransferToParent: true,
		DisallowTransferToPeers:  true,
	})
	if err != nil {
		return out, fmt.Errorf("%s: %w", spec.name, err)
	}
	sessions := session.InMemoryService()
	r, err := runner.New(runner.Config{AppName: "nagarsetu", Agent: a, SessionService: sessions})
	if err != nil {
		return out, fmt.Errorf("%s: %w", spec.name, err)
	}
	created, err := sessions.Create(ctx, &session.CreateRequest{AppName: "nagarsetu", UserID: "system"})
	if err != nil {
		return out, fmt.Errorf("%s: %w", spec.name, err)
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return out, fmt.Errorf("%s: %w", spec.name, err)
	}
	msg := &genai.Content{Role: genai.RoleUser, Parts: append([]*genai.Part{{Text: string(payload)}}, extra...)}

	var reply string
	for ev, err := range r.Run(ctx, "system", created.Session.ID(), msg, agent.RunConfig{}) {
		if err != nil {
			return out, fmt.Errorf("%s: %w", spec.name, err)
		}
		if ev.ErrorCode != "" {
			return out, fmt.Errorf("%s: %s: %s", spec.name, ev.ErrorCode, ev.ErrorMessage)
		}
		if ev.Content == nil || !ev.IsFinalResponse() {
			continue
		}
		var b strings.Builder
		for _, p := range ev.Content.Parts {
			if !p.Thought {
				b.WriteString(p.Text)
			}
		}
		if b.Len() > 0 {
			reply = b.String()
		}
	}
	// Tolerate code fences or stray prose around the JSON object.
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return out, fmt.Errorf("%s: reply is not JSON: %q", spec.name, reply)
	}
	if err := json.Unmarshal([]byte(reply[start:end+1]), &out); err != nil {
		return out, fmt.Errorf("%s: decode reply: %w", spec.name, err)
	}
	return out, nil
}

// caseInput is what each agent is given about the complaint.
type caseInput struct {
	Description string  `json:"description"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	WardID      int     `json:"ward_id,omitempty"`
	Category    string  `json:"category,omitempty"`
	Severity    string  `json:"severity,omitempty"`
	Challenge   string  `json:"supervisor_challenge,omitempty"`
	Findings    any     `json:"findings,omitempty"`
}
