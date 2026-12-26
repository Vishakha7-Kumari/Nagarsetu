.PHONY: seed run-contractor run-mcp run-api run-web test

# Create the database and load the demo data.
seed:
	cd backend && go run ./cmd/mcp-civic -seed

run-contractor:
	cd backend && go run ./cmd/mock-contractor

# The API embeds the MCP server; this target exposes it on its own over HTTP.
run-mcp:
	cd backend && go run ./cmd/mcp-civic -http 127.0.0.1:8081

run-api:
	cd backend && go run ./cmd/server

run-web:
	cd frontend && npm install && npm run dev

test:
	cd backend && go test ./...
	cd frontend && npm install && npm run typecheck
