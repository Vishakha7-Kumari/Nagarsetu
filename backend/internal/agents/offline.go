package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"strings"

	"google.golang.org/adk/model"
	"google.golang.org/genai"

	"nagarsetu/backend/internal/civicmcp"
)

// NewOfflineModels returns a keyword-rule model for demos and tests without a
// Gemini key. It runs through the same ADK agents and MCP tools, but its
// judgments are simple rules and it cannot read photos.
func NewOfflineModels() Models {
	return Models{Fast: offlineModel{}, Supervisor: offlineModel{}, Mode: "offline"}
}

type offlineModel struct{}

func (offlineModel) Name() string { return "offline-rules" }

func (m offlineModel) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		parts, err := m.reply(req)
		if err != nil {
			yield(nil, err)
			return
		}
		yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}, TurnComplete: true}, nil)
	}
}

type offlineCase struct {
	caseInput
	Findings struct {
		Jurisdiction struct {
			Department string `json:"department"`
		} `json:"jurisdiction"`
		Round int `json:"round"`
	} `json:"findings"`
}

func (offlineModel) reply(req *model.LLMRequest) ([]*genai.Part, error) {
	var system strings.Builder
	if req.Config != nil && req.Config.SystemInstruction != nil {
		for _, p := range req.Config.SystemInstruction.Parts {
			system.WriteString(p.Text)
		}
	}
	role, _, _ := strings.Cut(strings.TrimPrefix(system.String(), "ROLE: "), "\n")
	role = strings.TrimSpace(role)

	var in offlineCase
	var read bool
	results := map[string]json.RawMessage{}
	for _, content := range req.Contents {
		for _, p := range content.Parts {
			if !read && content.Role == genai.RoleUser && strings.HasPrefix(p.Text, "{") {
				if err := json.Unmarshal([]byte(p.Text), &in); err != nil {
					return nil, fmt.Errorf("offline model: %w", err)
				}
				read = true
			}
			if fr := p.FunctionResponse; fr != nil {
				v, ok := fr.Response["output"]
				if !ok {
					v = fr.Response
				}
				raw, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				results[fr.Name] = raw
			}
		}
	}

	call := func(name string, args map[string]any) *genai.Part {
		return &genai.Part{FunctionCall: &genai.FunctionCall{Name: name, Args: args}}
	}
	location := map[string]any{"lat": in.Latitude, "lon": in.Longitude}

	var answer any
	switch role {
	case "intake":
		answer = offlineTriage(in.Description)
	case "router":
		raw, ok := results[civicmcp.ToolLookupJurisdiction]
		if !ok {
			return []*genai.Part{call(civicmcp.ToolLookupJurisdiction, location)}, nil
		}
		var ward civicmcp.JurisdictionOutput
		if err := json.Unmarshal(raw, &ward); err != nil {
			return nil, err
		}
		answer = offlineRoute(in, ward)
	case "auditor":
		rawW, okW := results[civicmcp.ToolCheckDLPWarranty]
		rawX, okX := results[civicmcp.ToolCheckWeather]
		if !okW || !okX {
			return []*genai.Part{
				call(civicmcp.ToolCheckDLPWarranty, map[string]any{"ward_id": in.WardID, "text": in.Description}),
				call(civicmcp.ToolCheckWeather, location),
			}, nil
		}
		var warranty civicmcp.WarrantyOutput
		var weather civicmcp.WeatherOutput
		if err := json.Unmarshal(rawW, &warranty); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawX, &weather); err != nil {
			return nil, err
		}
		reasoning := warranty.Note
		if in.Challenge != "" {
			reasoning = "Answering the supervisor: the warranty position is unchanged. " + warranty.Note
		}
		answer = map[string]any{"weather_risk": weather.Summary, "reasoning": reasoning}
	case "supervisor-critique":
		challenge := "Two departments overlap on this border road. Who makes the hazard safe first, and who pays?"
		if in.Findings.Round > 1 {
			challenge = "Confirm a single owner for the site and that no contractor warranty shifts the cost."
		}
		answer = map[string]any{"challenge": challenge, "satisfied": in.Findings.Round > 1}
	case "supervisor-synthesis":
		scope := fmt.Sprintf("Inspect and repair the reported %s hazard: %s", in.Category, shorten(in.Description))
		if in.Severity == "critical" {
			scope = "Cordon off the site first. " + scope
		}
		answer = map[string]any{"department": in.Findings.Jurisdiction.Department, "scope": scope}
	default:
		return nil, fmt.Errorf("offline model: unknown role %q", role)
	}

	raw, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	// ADK asks for structured output either directly or through this tool.
	if _, ok := req.Tools["set_model_response"]; ok {
		var args map[string]any
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return []*genai.Part{call("set_model_response", args)}, nil
	}
	return []*genai.Part{{Text: string(raw)}}, nil
}

func shorten(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > 160 {
		return string(r[:160]) + "..."
	}
	return string(r)
}

func containsAny(s string, terms ...string) bool {
	for _, t := range terms {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

func offlineTriage(description string) map[string]any {
	text := strings.ToLower(description)
	category := ""
	// Order matters: a complaint about a wire beside a drain is electrical, and
	// "Station Road" in a drain complaint is only a place name.
	for _, rule := range []struct {
		category string
		terms    []string
	}{
		{"electrical", []string{"transformer", "wire", "electric", "spark", "power line"}},
		{"streetlight", []string{"streetlight", "street light", "lamp post"}},
		{"drainage", []string{"drain", "sewer", "waterlog", "flood", "manhole"}},
		{"sanitation", []string{"garbage", "trash", "waste", "debris"}},
		{"water", []string{"water supply", "pipeline", "pipe burst", "leak"}},
		{"road", []string{"pothole", "road", "asphalt", "crack", "footpath", "crater"}},
	} {
		if containsAny(text, rule.terms...) {
			category = rule.category
			break
		}
	}
	if category == "" {
		return map[string]any{"category": "other", "severity": "low", "is_spam": true,
			"hazard_summary": "No civic infrastructure problem is described."}
	}
	severity := "medium"
	switch {
	case containsAny(text, "exposed", "live wire", "spark", "electrocut", "collapse", "open manhole"):
		severity = "critical"
	case containsAny(text, "deep", "large", "dangerous", "accident"):
		severity = "high"
	case containsAny(text, "minor", "small", "faded"):
		severity = "low"
	}
	return map[string]any{"category": category, "severity": severity, "is_spam": false,
		"hazard_summary": fmt.Sprintf("Reported %s hazard: %s", category, shorten(description))}
}

func offlineRoute(in offlineCase, ward civicmcp.JurisdictionOutput) map[string]any {
	department := ward.PrimaryDept
	switch in.Category {
	case "electrical":
		department = "State_Electricity_Board"
	case "drainage", "sanitation", "water", "streetlight":
		department = "Municipal_Corp"
	}
	confidence := 0.92
	reasoning := fmt.Sprintf("Ward %d (%s) is served by %s; a %s hazard belongs to %s.",
		ward.WardID, ward.WardName, ward.PrimaryDept, in.Category, department)
	if ward.BoundaryDisputeZone {
		confidence = 0.62
		reasoning += " This is a boundary dispute zone where PWD and Municipal_Corp overlap."
	}
	if in.Challenge != "" {
		confidence = min(confidence+0.14, 0.95)
		reasoning = fmt.Sprintf("Answering the supervisor: %s should own the site and make it safe first.", department)
	}
	return map[string]any{"department": department, "confidence": confidence, "reasoning": reasoning}
}
