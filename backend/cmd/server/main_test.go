package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nagarsetu/backend/internal/a2a"
	"nagarsetu/backend/internal/agents"
	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/metrics"
	"nagarsetu/backend/internal/mockcontractor"
	"nagarsetu/backend/internal/store"
)

const origin = "http://localhost:3000"

func newTestServer(t *testing.T, custom ...options) *httptest.Server {
	t.Helper()
	opts := options{workers: 2, queueLimit: 10}
	if len(custom) > 0 {
		opts = custom[0]
	}
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	contractor := httptest.NewServer(mockcontractor.NewHandler())
	url := contractor.URL + "/a2a/tasks"
	if err := db.Seed(ctx, url); err != nil {
		t.Fatal(err)
	}
	toolset, err := agents.NewInProcessToolset(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	a := newAPI(ctx, db, agents.New(agents.Config{
		Store: db, Models: agents.NewOfflineModels(), Toolset: toolset, Dispatcher: a2a.New(), ContractorURL: url,
	}), metrics.New(), "offline", origin, opts)
	if err := a.start(ctx); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.handler())
	t.Cleanup(func() {
		cancel()
		server.Close()
		a.wg.Wait()
		contractor.Close()
		db.Close()
	})
	return server
}

func post(t *testing.T, url, contentType, body string) (int, map[string]string) {
	t.Helper()
	res, err := http.Post(url, contentType, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]string{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// readUntil consumes the SSE stream up to the first event of the wanted type.
func readUntil(t *testing.T, scan *bufio.Scanner, want domain.EventType) []domain.Event {
	t.Helper()
	var seen []domain.Event
	for scan.Scan() {
		data, ok := strings.CutPrefix(scan.Text(), "data: ")
		if !ok {
			continue
		}
		var e domain.Event
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, e)
		if e.Type == want {
			return seen
		}
	}
	t.Fatalf("stream ended without %s: %v", want, scan.Err())
	return nil
}

func TestPauseApproveDispatch(t *testing.T) {
	server := newTestServer(t)
	status, created := post(t, server.URL+"/api/tickets", "application/json",
		`{"description":"Exposed transformer wire over an open drain","latitude":30.91,"longitude":75.85}`)
	if status != http.StatusAccepted || created["ticket_id"] == "" {
		t.Fatalf("create: %d %v", status, created)
	}
	ticketURL := server.URL + "/api/tickets/" + created["ticket_id"]

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ticketURL+"/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(nil, 1<<20)
	paused := readUntil(t, scan, domain.EventHITLRequired)
	if paused[0].Seq != 1 {
		t.Errorf("first seq = %d", paused[0].Seq)
	}

	if status, body := post(t, ticketURL+"/decision", "application/json", `{"approved":true,"override_dept":"PWD"}`); status != http.StatusAccepted {
		t.Fatalf("decide: %d %v", status, body)
	}
	readUntil(t, scan, domain.EventA2ADispatched)
	readUntil(t, scan, domain.EventWorkflowCompleted)

	if status, _ := post(t, ticketURL+"/decision", "application/json", `{"approved":true}`); status != http.StatusConflict {
		t.Errorf("second decision: %d", status)
	}
	list, err := http.Get(server.URL + "/api/tickets")
	if err != nil {
		t.Fatal(err)
	}
	defer list.Body.Close()
	var page struct{ Tickets []domain.Ticket }
	if err := json.NewDecoder(list.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	tickets := page.Tickets
	if len(tickets) != 1 || tickets[0].Status != domain.StatusDispatched || tickets[0].State.WorkOrder.Department != domain.DeptPWD {
		t.Errorf("tickets = %+v", tickets)
	}
}

func TestRequestValidation(t *testing.T) {
	server := newTestServer(t)
	url := server.URL + "/api/tickets"
	for _, tc := range []struct {
		name, path, contentType, body string
		want                          int
	}{
		{"missing location", url, "application/json", `{"description":"pothole"}`, 400},
		{"empty description", url, "application/json", `{"description":" ","latitude":1,"longitude":1}`, 400},
		{"bad image type", url, "application/json", `{"description":"x","latitude":1,"longitude":1,"image_base64":"aGk=","image_mime_type":"text/html"}`, 400},
		{"form post", url, "text/plain", `{}`, 415},
		{"unknown ticket", url + "/NS-NONE/decision", "application/json", `{"approved":true}`, 404},
		{"no verdict", url + "/NS-NONE/decision", "application/json", `{}`, 400},
	} {
		if status, _ := post(t, tc.path, tc.contentType, tc.body); status != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, status, tc.want)
		}
	}
}

func TestCORS(t *testing.T) {
	server := newTestServer(t)
	for from, want := range map[string]int{origin: http.StatusNoContent, "http://evil.example": http.StatusForbidden} {
		req, _ := http.NewRequest(http.MethodOptions, server.URL+"/api/tickets", nil)
		req.Header.Set("Origin", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", from, res.StatusCode, want)
		}
	}
}

const complaint = `{"description":"Deep pothole on the road","latitude":30.89,"longitude":75.87}`

func TestCommissionerKey(t *testing.T) {
	server := newTestServer(t, options{workers: 1, queueLimit: 10, commissionerKey: "test-key"})
	for header, want := range map[string]int{
		"": http.StatusUnauthorized, "Bearer wrong": http.StatusUnauthorized, "test-key": http.StatusUnauthorized,
		"Bearer test-key": http.StatusNotFound, // authorised, but no such ticket
	} {
		for _, action := range []string{"/decision", "/retry"} {
			req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/tickets/NS-NONE"+action, strings.NewReader(`{"approved":true}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", header)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != want {
				t.Errorf("%q %s: %d, want %d", header, action, res.StatusCode, want)
			}
		}
	}
}

func TestBackpressure(t *testing.T) {
	limited := newTestServer(t, options{workers: 1, queueLimit: 10, perMinuteCap: 2})
	var got []int
	for range 3 {
		status, _ := post(t, limited.URL+"/api/tickets", "application/json", complaint)
		got = append(got, status)
	}
	if got[0] != 202 || got[1] != 202 || got[2] != http.StatusTooManyRequests {
		t.Errorf("rate limit: %v", got)
	}
	full := newTestServer(t, options{workers: 1, queueLimit: 0})
	if status, _ := post(t, full.URL+"/api/tickets", "application/json", complaint); status != http.StatusServiceUnavailable {
		t.Errorf("full queue: %d", status)
	}
}

func TestOperationalEndpoints(t *testing.T) {
	server := newTestServer(t)
	post(t, server.URL+"/api/tickets", "application/json", complaint)
	for path, want := range map[string]string{
		"/api/health": `"status":"ok"`, "/api/stats": `"by_status"`, "/metrics": "nagarsetu_queue_depth",
		"/api/tickets?limit=1": `"next_cursor"`,
	} {
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
	res, err := http.Get(server.URL + "/api/tickets?limit=1000")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("oversized page: %d", res.StatusCode)
	}
}

func TestChangeFeed(t *testing.T) {
	server := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scan := bufio.NewScanner(res.Body)
	messages := 0
	for scan.Scan() {
		if scan.Text() != "data: changed" {
			continue
		}
		if messages++; messages == 2 {
			return
		}
		post(t, server.URL+"/api/tickets", "application/json", complaint)
	}
	t.Fatalf("got %d change messages: %v", messages, scan.Err())
}

func TestLimiterRefills(t *testing.T) {
	now := time.Now()
	l := newLimiter(1)
	l.now = func() time.Time { return now }
	if !l.allow("a") || l.allow("a") || !l.allow("b") {
		t.Fatal("limit not applied per client")
	}
	now = now.Add(time.Minute)
	if !l.allow("a") {
		t.Error("bucket did not refill")
	}
}
