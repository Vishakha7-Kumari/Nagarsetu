// Command mock-contractor runs the stand-in contractor agent on port 8082.
package main

import (
	"cmp"
	"log/slog"
	"net/http"
	"os"
	"time"

	"nagarsetu/backend/internal/mockcontractor"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	addr := cmp.Or(os.Getenv("CONTRACTOR_ADDR"), "127.0.0.1:8082")
	server := &http.Server{Addr: addr, Handler: mockcontractor.NewHandler(), ReadHeaderTimeout: 5 * time.Second}
	slog.Info("mock contractor listening", "addr", addr)
	if err := server.ListenAndServe(); err != nil {
		slog.Error("mock contractor stopped", "error", err)
		os.Exit(1)
	}
}
