package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/agent"
	"google.golang.org/adk/agent/llmagent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/mcptoolset"

	"nagarsetu/backend/internal/civicmcp"
	"nagarsetu/backend/internal/domain"
	"nagarsetu/backend/internal/store"
)

// NewInProcessToolset serves the civic MCP tools from this process over an
// in-memory transport.
func NewInProcessToolset(ctx context.Context, db *store.Store) (tool.Toolset, error) {
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := civicmcp.New(db, nil).Connect(ctx, serverSide, nil); err != nil {
		return nil, fmt.Errorf("agents: start MCP server: %w", err)
	}
	return mcptoolset.New(mcptoolset.Config{Transport: clientSide})
}

// NewCommandToolset runs the mcp-civic binary and talks to it over stdio.
func NewCommandToolset(bin, dbPath string) (tool.Toolset, error) {
	cmd := exec.Command(bin, "-db", dbPath)
	cmd.Stderr = os.Stderr
	return mcptoolset.New(mcptoolset.Config{Transport: &mcp.CommandTransport{Command: cmd}})
}

// toolRecorder pins tool arguments to the ticket's facts, keeps each result and
// publishes an mcp_tool_called event.
type toolRecorder struct {
	o        *Orchestrator
	ctx      context.Context
	ticketID string
	agent    string
	args     map[string]map[string]any

	mu      sync.Mutex
	results map[string]any
}

func (o *Orchestrator) newToolRecorder(ctx context.Context, ticketID, agentName string, args map[string]map[string]any) *toolRecorder {
	return &toolRecorder{o: o, ctx: ctx, ticketID: ticketID, agent: agentName, args: args, results: map[string]any{}}
}

// withTools gives an agent exactly the tools named in the recorder.
func (o *Orchestrator) withTools(spec agentSpec, r *toolRecorder) agentSpec {
	names := slices.Collect(maps.Keys(r.args))
	spec.toolsets = []tool.Toolset{tool.FilterToolset(o.toolset, tool.StringPredicate(names))}
	spec.before = []llmagent.BeforeToolCallback{r.before}
	spec.after = []llmagent.AfterToolCallback{r.after}
	return spec
}

// before overwrites whatever arguments the model chose, so a wrong or
// manipulated coordinate cannot reach the database.
func (r *toolRecorder) before(_ agent.ToolContext, t tool.Tool, args map[string]any) (map[string]any, error) {
	if fixed, ok := r.args[t.Name()]; ok && args != nil {
		clear(args)
		maps.Copy(args, fixed)
	}
	return nil, nil
}

func (r *toolRecorder) after(_ agent.ToolContext, t tool.Tool, args, result map[string]any, err error) (map[string]any, error) {
	if _, ok := r.args[t.Name()]; !ok {
		return nil, nil
	}
	data := map[string]any{"tool": t.Name(), "args": args}
	if err != nil {
		data["error"] = err.Error()
	} else {
		output, ok := result["output"]
		if !ok {
			output = result
		}
		data["result"] = output
		r.mu.Lock()
		r.results[t.Name()] = output
		r.mu.Unlock()
	}
	r.o.emit(r.ctx, r.ticketID, domain.EventMCPToolCalled, r.agent, data)
	return nil, nil
}

// result decodes a tool's output, failing if the agent never got one.
func (r *toolRecorder) result(name string, into any) error {
	r.mu.Lock()
	v, ok := r.results[name]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("no result from MCP tool %s", name)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}
