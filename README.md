# NagarSetu

Multi-agent civic grievance triage: Go (Google ADK, MCP, SQLite, SSE) and Next.js.
All wards, tenders, contractors and forecasts are fictional demo data.

## Run it

Three terminals, from this folder (on Windows use `.\run.ps1 <target>` instead of `make <target>`):

    make run-contractor    # mock A2A contractor on :8082
    make run-api           # API on :8080
    make run-web           # dashboard on http://localhost:3000

`make run-api` needs `GEMINI_API_KEY` in `.env` (see `.env.example`). Without a key,
use `.\run.ps1 run-api -Offline` or set `LLM_MODE=offline`.

`make test` runs the Go tests and the TypeScript check.

## Offline mode

A keyword-rule model stands in for Gemini. It runs through the same ADK agents and
MCP tools, but it cannot read photos and only understands the obvious wording.
The dashboard shows a badge while it is active.

## Deploy

The dashboard goes on Vercel and the backend on a container host.

1. **Backend (Render):** create a Blueprint from this repository; it reads
   `render.yaml`. `CORS_ORIGIN` can be any placeholder until step 3.
2. **Dashboard (Vercel):** import the repository, set the root directory to
   `frontend`, and set `NEXT_PUBLIC_API_URL` to the Render address.
3. Set `CORS_ORIGIN` on Render to the Vercel address, without a trailing slash.

Approving a ticket needs the `COMMISSIONER_KEY` that Render generated. On a free
plan the service sleeps when idle and tickets are lost when it restarts. Behind the
host's proxy the rate limit applies to all visitors together.

## Demo scenarios

| Preset | What happens |
|---|---|
| A, Station Road pothole | Contractor warranty applies, dispatched without approval |
| B, transformer wire at Model Town | Boundary dispute, two debate rounds, pauses for approval |
| C, blocked drain in Civil Lines | Heavy rain raises it to critical, pauses for approval |
| D, selfie | Filtered as spam |

## Architecture

```mermaid
flowchart LR
    UI[Next.js dashboard] -->|REST| API[Go API<br/>rate limit, commissioner key]
    API -->|SSE| UI
    API -->|enqueue ticket id| Q[Bounded queue]
    Q --> W[Worker pool]
    W --> O[Orchestrator<br/>retries, timeouts, checkpoints]
    O --> I[Intake]
    O --> R[Router]
    O --> A[Auditor]
    O --> S[Supervisor]
    I & R & A & S --> LLM[(Gemini)]
    R & A -->|MCP| T[Civic tools]
    T --> DB[(SQLite)]
    O -->|state and events| DB
    API --> DB
    O -->|A2A| C[Contractor]
```

A complaint is saved, then its id is queued. A worker runs the agents and saves a
checkpoint after each stage. Critical or debated cases stop at `AWAITING_HITL`
until a commissioner answers, which queues the ticket again.

### Failure handling

| Failure | Behaviour |
|---|---|
| Model or tool error | Three tries with backoff. Errors such as a bad API key are not retried |
| Hung call | Each try is cancelled after 45 seconds |
| All tries fail | Ticket becomes `FAILED`, not `REJECTED`. **Try again** resumes from the last checkpoint |
| Contractor unreachable | Ticket pauses for the commissioner to retry. The work order id stops duplicates |
| Server restart | Unfinished tickets are queued again and resume from their checkpoint |
| Too many complaints | `429` per client address, or `503` when the queue is full, both with `Retry-After` |
| Two approvals at once | One database update claims the ticket, so only one wins |

A step interrupted halfway runs again, so its events can appear twice in the log.

### Operations

- `GET /api/health` checks the database and reports queue depth.
- `GET /metrics` serves Prometheus counters: requests, workflow outcomes, step
  attempts, errors and time, queue depth and tickets by status.
- `GET /api/tickets?limit=&cursor=` pages through tickets; `GET /api/events` announces changes.

### Scaling beyond one server

This is a single-node design. To run several API servers:

| Part | Today | Replace with |
|---|---|---|
| Storage | SQLite file | PostgreSQL |
| Queue | In memory, rebuilt from the tickets table | A durable broker, or PostgreSQL `SKIP LOCKED` with leases |
| Live updates | In-process channels | Redis or PostgreSQL `LISTEN/NOTIFY` |
| Rate limit | Per process | A shared store or an API gateway |

Also needed for production: individual user accounts and roles instead of one
shared key, distributed tracing, and alert rules on the metrics.

## Limits

- The commissioner key is optional on localhost and shared by everyone who holds it.
- Reading tickets and metrics needs no key, so do not expose real citizen data.
- A2A here is a small REST subset (`POST /a2a/tasks`), not the full A2A protocol.
- Cost estimates come from a fixed rate card in `backend/internal/agents/auditor.go`.
- Tests use the offline model, so Gemini behaviour is not covered by them.
