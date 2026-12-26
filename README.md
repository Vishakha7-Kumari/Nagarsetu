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

## Demo scenarios

| Preset | What happens |
|---|---|
| A, Station Road pothole | Contractor warranty applies, dispatched without approval |
| B, transformer wire at Model Town | Boundary dispute, two debate rounds, pauses for approval |
| C, blocked drain in Civil Lines | Heavy rain raises it to critical, pauses for approval |
| D, selfie | Filtered as spam |

## Limits

- No login: anyone who can reach the API can approve tickets. It listens on localhost only.
- A2A here is a small REST subset (`POST /a2a/tasks`), not the full A2A protocol.
- Cost estimates come from a fixed rate card in `backend/internal/agents/auditor.go`.
- Tests use the offline model, so Gemini behaviour is not covered by them.
