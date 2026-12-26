package agents

import (
	"context"
	"errors"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/adk/model"
	"google.golang.org/genai"

	"nagarsetu/backend/internal/domain"
)

// unreliable fails the supervisor model a set number of times, or hangs.
type unreliable struct {
	failures atomic.Int32
	calls    atomic.Int32
	hang     atomic.Bool
}

func (u *unreliable) Name() string { return "unreliable" }

func (u *unreliable) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		u.calls.Add(1)
		if u.hang.Load() {
			<-ctx.Done()
			yield(nil, ctx.Err())
			return
		}
		if u.failures.Add(-1) >= 0 {
			yield(nil, genai.APIError{Code: 503, Message: "unavailable"})
			return
		}
		offlineModel{}.GenerateContent(ctx, req, stream)(yield)
	}
}

func TestTransientModelErrorIsRetried(t *testing.T) {
	o, db, _ := newHarness(t)
	flakyModel := &unreliable{}
	flakyModel.failures.Store(2)
	o.models.Supervisor = flakyModel
	got := submit(t, o, db, scenarioA, 30.89, 75.87)
	if got.Status != domain.StatusDispatched {
		t.Fatalf("status = %s, error = %q", got.Status, got.State.Error)
	}
	if n := flakyModel.calls.Load(); n != 3 {
		t.Errorf("supervisor calls = %d, want 3", n)
	}
}

func TestOutageFailsThenRetryResumes(t *testing.T) {
	ctx := context.Background()
	o, db, _ := newHarness(t)
	down := &unreliable{}
	down.failures.Store(1000)
	o.models.Supervisor = down

	got := submit(t, o, db, scenarioA, 30.89, 75.87)
	if got.Status != domain.StatusFailed || !strings.Contains(got.State.Error, "after 3 attempt") {
		t.Fatalf("status = %s, error = %q", got.Status, got.State.Error)
	}
	if got.State.Audit == nil {
		t.Fatal("completed steps were not checkpointed")
	}
	toolCalls := count(t, db, got.TicketID, domain.EventMCPToolCalled)

	down.failures.Store(0)
	if err := o.Retry(ctx, got.TicketID); err != nil {
		t.Fatal(err)
	}
	o.Handle(ctx, got.TicketID)
	after := reload(t, db, got.TicketID)
	if after.Status != domain.StatusDispatched || after.State.Error != "" {
		t.Fatalf("status = %s, error = %q", after.Status, after.State.Error)
	}
	if n := count(t, db, got.TicketID, domain.EventMCPToolCalled); n != toolCalls {
		t.Errorf("resume repeated finished steps: %d tool calls, had %d", n, toolCalls)
	}
	if err := o.Retry(ctx, got.TicketID); err == nil {
		t.Error("a dispatched ticket was retried")
	}
}

func TestHungModelTimesOut(t *testing.T) {
	o, db, _ := newHarness(t)
	o.policy = Policy{Attempts: 2, Timeout: 300 * time.Millisecond, Backoff: time.Millisecond}
	hung := &unreliable{}
	hung.hang.Store(true)
	o.models.Supervisor = hung
	got := submit(t, o, db, scenarioA, 30.89, 75.87)
	if got.Status != domain.StatusFailed {
		t.Fatalf("status = %s", got.Status)
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	o, _, _ := newHarness(t)
	calls := 0
	_, err := retry(context.Background(), o, "x", func(context.Context) (int, error) {
		calls++
		return 0, genai.APIError{Code: 401}
	})
	var api genai.APIError
	if calls != 1 || !errors.As(err, &api) {
		t.Errorf("calls = %d, err = %v", calls, err)
	}
}
