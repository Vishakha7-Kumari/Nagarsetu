package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"google.golang.org/genai"
)

// Policy bounds each external step of the workflow.
type Policy struct {
	Attempts int           // total tries
	Timeout  time.Duration // per try
	Backoff  time.Duration // before the second try, doubling after that
}

// DefaultPolicy suits calls to a hosted model.
var DefaultPolicy = Policy{Attempts: 3, Timeout: 45 * time.Second, Backoff: time.Second}

// permanent reports errors that another try cannot fix.
func permanent(err error) bool {
	var api genai.APIError
	return errors.As(err, &api) && slices.Contains([]int{400, 401, 403, 404}, api.Code)
}

// retry runs fn with a deadline on every try, backing off between failures.
func retry[T any](ctx context.Context, o *Orchestrator, step string, fn func(context.Context) (T, error)) (T, error) {
	var out T
	var err error
	wait := o.policy.Backoff
	for attempt := 1; ; attempt++ {
		started := time.Now()
		tryCtx, cancel := context.WithTimeout(ctx, o.policy.Timeout)
		out, err = fn(tryCtx)
		cancel()
		o.metrics.Add(fmt.Sprintf("nagarsetu_step_attempts_total{step=%q}", step), 1)
		o.metrics.Add(fmt.Sprintf("nagarsetu_step_seconds_total{step=%q}", step), time.Since(started).Seconds())
		if err == nil {
			return out, nil
		}
		o.metrics.Add(fmt.Sprintf("nagarsetu_step_errors_total{step=%q}", step), 1)
		if ctx.Err() != nil || permanent(err) || attempt >= o.policy.Attempts {
			return out, fmt.Errorf("%s failed after %d attempt(s): %w", step, attempt, err)
		}
		o.log.Warn("step failed, retrying", "step", step, "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(wait):
		}
		wait *= 2
	}
}
