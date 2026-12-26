package a2a

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/mockcontractor"
)

func TestDispatch(t *testing.T) {
	contractor := httptest.NewServer(mockcontractor.NewHandler())
	defer contractor.Close()
	order := domain.WorkOrder{
		WorkOrderID: "WO-1", Scope: "Fill pothole", BillingMode: domain.BillingDLPWarrantyFree,
		ContractorURL: contractor.URL + "/a2a/tasks",
	}
	first, err := New().Dispatch(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Accepted || first.CrewETAMinutes == 0 || first.TaskID == "" {
		t.Errorf("receipt = %+v", first)
	}
	again, err := New().Dispatch(context.Background(), order)
	if err != nil || again.TaskID != first.TaskID {
		t.Errorf("repeat dispatch created a new task: %+v %v", again, err)
	}
}

func TestDispatchFailures(t *testing.T) {
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer broken.Close()
	contractor := httptest.NewServer(mockcontractor.NewHandler())
	defer contractor.Close()

	for name, order := range map[string]domain.WorkOrder{
		"bad endpoint":   {WorkOrderID: "WO", ContractorURL: "file:///etc"},
		"server error":   {WorkOrderID: "WO", ContractorURL: broken.URL},
		"rejected input": {WorkOrderID: "WO", ContractorURL: contractor.URL + "/a2a/tasks"},
	} {
		if _, err := New().Dispatch(context.Background(), order); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
