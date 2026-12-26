// Command mcp-civic serves the municipal tools over MCP, on stdio by default
// or over streamable HTTP with -http.
package main

import (
	"cmp"
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nagarsetu/backend/internal/civicmcp"
	"nagarsetu/backend/internal/store"
)

func main() {
	dbPath := flag.String("db", cmp.Or(os.Getenv("NAGARSETU_DB"), "data/nagarsetu.db"), "SQLite database path")
	httpAddr := flag.String("http", "", "serve streamable HTTP on this address instead of stdio")
	seedOnly := flag.Bool("seed", false, "seed the database and exit")
	flag.Parse()

	// stdout carries the protocol, so logs go to stderr.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(*dbPath, *httpAddr, *seedOnly); err != nil {
		slog.Error("mcp-civic failed", "error", err)
		os.Exit(1)
	}
}

func run(dbPath, httpAddr string, seedOnly bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Seed(ctx, os.Getenv("CONTRACTOR_A2A_URL")); err != nil {
		return err
	}
	if seedOnly {
		slog.Info("database seeded", "path", dbPath)
		return nil
	}

	server := civicmcp.New(db, nil)
	if httpAddr == "" {
		return server.Run(ctx, &mcp.StdioTransport{})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	hs := &http.Server{Addr: httpAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = hs.Close()
	}()
	slog.Info("mcp-civic listening", "addr", httpAddr)
	if err := hs.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
