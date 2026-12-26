// Package a2a dispatches work orders to contractor agents.
package a2a

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nagarsetu/backend/internal/domain"
)

// Client sends tasks over HTTP.
type Client struct {
	HTTP *http.Client
}

// New returns a client with a 10 second timeout.
func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Dispatch sends the work order to its contractor and returns the receipt.
func (c *Client) Dispatch(ctx context.Context, order domain.WorkOrder) (domain.A2AReceipt, error) {
	var receipt domain.A2AReceipt
	u, err := url.Parse(order.ContractorURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return receipt, fmt.Errorf("a2a: invalid contractor endpoint %q", order.ContractorURL)
	}
	body, err := json.Marshal(domain.A2ATask{
		WorkOrderID: order.WorkOrderID,
		Location:    order.Location,
		Scope:       order.Scope,
		BillingMode: order.BillingMode,
	})
	if err != nil {
		return receipt, fmt.Errorf("a2a: encode task: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return receipt, fmt.Errorf("a2a: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return receipt, fmt.Errorf("a2a: contractor unreachable: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return receipt, fmt.Errorf("a2a: contractor returned %s: %s", res.Status, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&receipt); err != nil {
		return receipt, fmt.Errorf("a2a: decode receipt: %w", err)
	}
	if !receipt.Accepted || receipt.WorkOrderID != order.WorkOrderID {
		return receipt, fmt.Errorf("a2a: contractor did not accept work order %s", order.WorkOrderID)
	}
	return receipt, nil
}
