// Package mockcontractor is a local stand-in for an external contractor agent.
// It speaks a small REST subset of agent-to-agent messaging: an agent card for
// discovery and POST /a2a/tasks to hand over work.
package mockcontractor

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"nagarsetu/backend/internal/domain"
)

// Server accepts tasks and remembers them, so a repeated work order gets the
// original receipt instead of a second crew.
type Server struct {
	mu       sync.Mutex
	receipts map[string]domain.A2AReceipt
}

// NewHandler returns the contractor's HTTP handler.
func NewHandler() http.Handler {
	s := &Server{receipts: map[string]domain.A2AReceipt{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/agent-card.json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"name":        "NagarSetu Mock Contractor",
			"description": "Accepts civic repair work orders and returns a crew ETA.",
			"skills":      []string{"road-repair", "drainage", "electrical"},
			"endpoint":    "/a2a/tasks",
		})
	})
	mux.HandleFunc("POST /a2a/tasks", s.createTask)
	return mux
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var task domain.A2ATask
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&task); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if task.WorkOrderID == "" || task.Scope == "" ||
		(task.BillingMode != domain.BillingDLPWarrantyFree && task.BillingMode != domain.BillingMunicipalBudget) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "work_order_id, scope and a valid billing_mode are required"})
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	receipt, seen := s.receipts[task.WorkOrderID]
	if !seen {
		eta, name := 120, "Municipal Rapid Response Crew"
		if task.BillingMode == domain.BillingDLPWarrantyFree {
			eta, name = 240, "Warranty Maintenance Crew"
		}
		receipt = domain.A2AReceipt{
			TaskID:         fmt.Sprintf("TASK-%04d", len(s.receipts)+1),
			WorkOrderID:    task.WorkOrderID,
			Accepted:       true,
			ContractorName: name,
			CrewETAMinutes: eta,
			Message:        fmt.Sprintf("Work order accepted. Crew ETA %d minutes.", eta),
			ReceivedAt:     time.Now().UTC(),
		}
		s.receipts[task.WorkOrderID] = receipt
		slog.Info("task accepted", "work_order_id", task.WorkOrderID, "billing_mode", task.BillingMode, "scope", task.Scope)
	}
	writeJSON(w, http.StatusOK, receipt)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
