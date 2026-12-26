// Command server is the NagarSetu HTTP and SSE API.
package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"google.golang.org/adk/tool"

	"nagarsetu/backend/internal/a2a"
	"nagarsetu/backend/internal/agents"
	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/store"
)

const (
	maxBodyBytes      = 8 << 20
	maxImageBytes     = 5 << 20
	maxDescriptionLen = 4000
	keepAlive         = 15 * time.Second
)

type config struct {
	addr, dbPath, origin, contractorURL, mcpBin string
	llmMode, apiKey, fastModel, supervisorModel string
}

func loadConfig() config {
	return config{
		addr:            cmp.Or(os.Getenv("API_ADDR"), "127.0.0.1:8080"),
		dbPath:          cmp.Or(os.Getenv("NAGARSETU_DB"), "data/nagarsetu.db"),
		origin:          cmp.Or(os.Getenv("CORS_ORIGIN"), "http://localhost:3000"),
		contractorURL:   cmp.Or(os.Getenv("CONTRACTOR_A2A_URL"), store.DefaultContractorURL),
		mcpBin:          os.Getenv("MCP_SERVER_BIN"),
		llmMode:         cmp.Or(os.Getenv("LLM_MODE"), "gemini"),
		apiKey:          os.Getenv("GEMINI_API_KEY"),
		fastModel:       cmp.Or(os.Getenv("GEMINI_FAST_MODEL"), "gemini-3.5-flash-lite"),
		supervisorModel: cmp.Or(os.Getenv("GEMINI_SUPERVISOR_MODEL"), "gemini-3.8-flash"),
	}
}

// loadDotEnv sets variables from a .env file without overriding the shell.
func loadDotEnv(paths ...string) {
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			key, value, ok := strings.Cut(strings.TrimSpace(scan.Text()), "=")
			if !ok || strings.HasPrefix(key, "#") {
				continue
			}
			key = strings.TrimSpace(key)
			if os.Getenv(key) == "" {
				_ = os.Setenv(key, strings.Trim(strings.TrimSpace(value), `"'`))
			}
		}
		f.Close()
	}
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	loadDotEnv(".env", "../.env")
	if err := run(loadConfig()); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Seed(ctx, cfg.contractorURL); err != nil {
		return err
	}

	var models agents.Models
	switch cfg.llmMode {
	case "offline":
		models = agents.NewOfflineModels()
		slog.Warn("offline mode: agents use keyword rules, not Gemini")
	case "gemini":
		if cfg.apiKey == "" {
			return errors.New("GEMINI_API_KEY is not set; add it to .env, or set LLM_MODE=offline for the rule-based demo")
		}
		if models, err = agents.NewGeminiModels(ctx, cfg.apiKey, cfg.fastModel, cfg.supervisorModel); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown LLM_MODE %q", cfg.llmMode)
	}

	var toolset tool.Toolset
	if cfg.mcpBin != "" {
		toolset, err = agents.NewCommandToolset(cfg.mcpBin, cfg.dbPath)
	} else {
		toolset, err = agents.NewInProcessToolset(ctx, db)
	}
	if err != nil {
		return err
	}

	api := newAPI(ctx, db, agents.New(agents.Config{
		Store: db, Models: models, Toolset: toolset, Dispatcher: a2a.New(), ContractorURL: cfg.contractorURL,
	}), models.Mode, cfg.origin)
	interrupted, err := api.agents.Interrupted(ctx)
	if err != nil {
		return err
	}
	api.background(func(ctx context.Context) { api.agents.Recover(ctx, interrupted) })

	server := &http.Server{Addr: cfg.addr, Handler: api.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("api listening", "addr", cfg.addr, "llm_mode", models.Mode)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = server.Shutdown(shutdown)
	api.wg.Wait()
	return err
}

type api struct {
	ctx    context.Context // cancelled on shutdown; bounds workflows and streams
	db     *store.Store
	agents *agents.Orchestrator
	mode   string
	origin string
	wg     sync.WaitGroup
}

func newAPI(ctx context.Context, db *store.Store, orchestrator *agents.Orchestrator, mode, origin string) *api {
	return &api{ctx: ctx, db: db, agents: orchestrator, mode: mode, origin: origin}
}

// background runs a workflow that outlives the request that started it.
func (a *api) background(fn func(context.Context)) {
	a.wg.Go(func() { fn(a.ctx) })
}

func (a *api) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "llm_mode": a.mode})
	})
	mux.HandleFunc("POST /api/tickets", a.createTicket)
	mux.HandleFunc("GET /api/tickets", a.listTickets)
	mux.HandleFunc("GET /api/tickets/{id}", a.getTicket)
	mux.HandleFunc("GET /api/tickets/{id}/stream", a.stream)
	mux.HandleFunc("POST /api/tickets/{id}/decision", a.decide)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" {
			if origin != a.origin {
				writeError(w, http.StatusForbidden, "origin not allowed")
				return
			}
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Last-Event-ID")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("response not written", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "ticket not found")
	case errors.Is(err, store.ErrStatusConflict):
		writeError(w, http.StatusConflict, "ticket is not awaiting a decision")
	case errors.Is(err, agents.ErrInvalidDecision):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// decodeJSON requires a JSON content type, which makes browsers preflight
// cross-origin posts.
func decodeJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or oversized JSON body")
		return false
	}
	return true
}

type newTicket struct {
	Description   string   `json:"description"`
	Latitude      *float64 `json:"latitude"`
	Longitude     *float64 `json:"longitude"`
	ImageBase64   string   `json:"image_base64"`
	ImageMIMEType string   `json:"image_mime_type"`
}

func (n newTicket) complaint() (domain.Complaint, error) {
	c := domain.Complaint{Description: strings.TrimSpace(n.Description), ImageBase64: n.ImageBase64, ImageMIMEType: n.ImageMIMEType}
	if c.Description == "" || len(c.Description) > maxDescriptionLen {
		return c, fmt.Errorf("description is required, up to %d bytes", maxDescriptionLen)
	}
	if n.Latitude == nil || n.Longitude == nil || *n.Latitude < -90 || *n.Latitude > 90 || *n.Longitude < -180 || *n.Longitude > 180 {
		return c, errors.New("a valid latitude and longitude are required")
	}
	c.Location = domain.GPS{Latitude: *n.Latitude, Longitude: *n.Longitude}
	if c.ImageBase64 == "" {
		c.ImageMIMEType = ""
		return c, nil
	}
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, c.ImageMIMEType) {
		return c, errors.New("image must be JPEG, PNG or WebP")
	}
	raw, err := base64.StdEncoding.DecodeString(c.ImageBase64)
	if err != nil || len(raw) > maxImageBytes {
		return c, errors.New("image must be valid base64, up to 5 MB")
	}
	return c, nil
}

func (a *api) createTicket(w http.ResponseWriter, r *http.Request) {
	var in newTicket
	if !decodeJSON(w, r, &in) {
		return
	}
	complaint, err := in.complaint()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ticket, err := a.db.CreateTicket(r.Context(), complaint)
	if err != nil {
		storeError(w, err)
		return
	}
	a.background(func(ctx context.Context) { a.agents.Process(ctx, ticket.TicketID) })
	writeJSON(w, http.StatusAccepted, map[string]string{"ticket_id": ticket.TicketID})
}

// Photos are only needed by the intake agent, so responses leave them out.
func (a *api) listTickets(w http.ResponseWriter, r *http.Request) {
	tickets, err := a.db.ListTickets(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	for i := range tickets {
		tickets[i].Complaint.ImageBase64 = ""
	}
	writeJSON(w, http.StatusOK, tickets)
}

func (a *api) getTicket(w http.ResponseWriter, r *http.Request) {
	ticket, err := a.db.GetTicket(r.Context(), r.PathValue("id"))
	if err != nil {
		storeError(w, err)
		return
	}
	ticket.Complaint.ImageBase64 = ""
	writeJSON(w, http.StatusOK, ticket)
}

func (a *api) decide(w http.ResponseWriter, r *http.Request) {
	var decision domain.HITLDecision
	if !decodeJSON(w, r, &decision) {
		return
	}
	id := r.PathValue("id")
	// Detached so that a client disconnect cannot strand a claimed ticket.
	if err := a.agents.Decide(context.WithoutCancel(r.Context()), id, decision); err != nil {
		storeError(w, err)
		return
	}
	a.background(func(ctx context.Context) { a.agents.Resume(ctx, id) })
	writeJSON(w, http.StatusAccepted, map[string]string{"ticket_id": id})
}

// stream replays a ticket's events and then follows new ones.
func (a *api) stream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.db.GetTicket(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	// Subscribe before reading so no event falls between the two.
	signalled, cancel := a.agents.Subscribe(id)
	defer cancel()

	last, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()

	for {
		events, err := a.db.EventsSince(r.Context(), id, last)
		if err != nil {
			return
		}
		for _, e := range events {
			data, err := json.Marshal(e)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, data); err != nil {
				return
			}
			last = e.Seq
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-a.ctx.Done():
			return
		case <-signalled:
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
		}
	}
}
