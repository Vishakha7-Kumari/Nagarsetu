package agents

import (
	"context"
	"encoding/base64"
	"fmt"

	"google.golang.org/genai"

	"nagarsetu/backend/internal/domain"
)

// intake is Agent 1: multimodal field intake, spam filter and severity triage.
func (o *Orchestrator) intake(ctx context.Context, c domain.Complaint) (domain.TriageAssessment, error) {
	var images []*genai.Part
	if c.ImageBase64 != "" {
		raw, err := base64.StdEncoding.DecodeString(c.ImageBase64)
		if err != nil {
			return domain.TriageAssessment{}, fmt.Errorf("intake: image is not valid base64: %w", err)
		}
		images = append(images, &genai.Part{InlineData: &genai.Blob{MIMEType: c.ImageMIMEType, Data: raw}})
	}
	out, err := runAgent[domain.TriageAssessment](ctx, agentSpec{
		name: "field_intake", llm: o.models.Fast, instruction: intakeInstruction, schema: triageSchema,
	}, caseInput{Description: c.Description, Latitude: c.Location.Latitude, Longitude: c.Location.Longitude}, images...)
	if err != nil {
		return out, err
	}
	if !out.IsSpam && !out.Severity.Valid() {
		return out, fmt.Errorf("intake: unknown severity %q", out.Severity)
	}
	return out, nil
}
