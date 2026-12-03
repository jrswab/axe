package agentrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jrswab/axe/internal/agent"
	"github.com/jrswab/axe/internal/envinterp"
	"github.com/jrswab/axe/internal/mcpclient"
	"github.com/jrswab/axe/internal/provider"
)

// mcpStep names the MCP setup step that failed.
type mcpStep int

const (
	mcpStepConnect mcpStep = iota
	mcpStepList
	mcpStepRegister
)

// mcpSetupError records which MCP setup step failed for which server, so each
// adapter can render its own text from one connect path. It is deliberately
// not an error: callers must pick mainFailure or nestedDetail, so neither
// adapter's text leaks into the other.
type mcpSetupError struct {
	step   mcpStep
	server string
	err    error
}

// mainFailure renders the setup error as a top-level Failure: connect failures
// are classified by classifyConnectError, list failures are runtime and
// register failures are config.
func (e *mcpSetupError) mainFailure() *Failure {
	switch e.step {
	case mcpStepList:
		return &Failure{Cause: CauseRuntime, Msg: fmt.Sprintf("failed to list tools from MCP server %q", e.server), Err: e.err}
	case mcpStepRegister:
		return &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("failed to register MCP tools from %q", e.server), Err: e.err}
	default:
		return &Failure{Cause: classifyConnectError(e.err), Msg: fmt.Sprintf("failed to connect MCP server %q", e.server), Err: e.err}
	}
}

// nestedDetail renders the setup error as the detail of a Nested Run's
// wrapped call_agent failure.
func (e *mcpSetupError) nestedDetail() string {
	switch e.step {
	case mcpStepList:
		return fmt.Sprintf("failed to list MCP tools from %q: %s", e.server, e.err)
	case mcpStepRegister:
		return fmt.Sprintf("failed to register MCP tools from %q: %s", e.server, e.err)
	default:
		return fmt.Sprintf("failed to connect MCP server %q: %s", e.server, e.err)
	}
}

// connectMCP connects every MCP server in order, registers their tools behind
// the request's built-in tools and appends them to req.Tools. It returns nil
// when there are no servers. On failure it closes the router itself; on
// success the caller closes it. Verbose lines never print header values.
func connectMCP(ctx context.Context, servers []agent.MCPServerConfig, req *provider.Request, verbose bool, stderr io.Writer) (*mcpclient.Router, *mcpSetupError) {
	if len(servers) == 0 {
		return nil, nil
	}
	mcpRouter := mcpclient.NewRouter()

	builtinNames := make(map[string]bool, len(req.Tools))
	for _, t := range req.Tools {
		builtinNames[t.Name] = true
	}

	for _, serverCfg := range servers {
		if verbose {
			_, _ = fmt.Fprintf(stderr, "[mcp] Connecting to %q at %s (%s)\n", serverCfg.Name, serverCfg.URL, serverCfg.Transport)
		}
		client, connErr := mcpclient.Connect(ctx, serverCfg)
		if connErr != nil {
			_ = mcpRouter.Close()
			return nil, &mcpSetupError{step: mcpStepConnect, server: serverCfg.Name, err: connErr}
		}

		mcpTools, listErr := client.ListTools(ctx)
		if listErr != nil {
			_ = client.Close()
			_ = mcpRouter.Close()
			return nil, &mcpSetupError{step: mcpStepList, server: serverCfg.Name, err: listErr}
		}

		filtered, registerErr := mcpRouter.Register(client, mcpTools, builtinNames)
		if registerErr != nil {
			_ = client.Close()
			_ = mcpRouter.Close()
			return nil, &mcpSetupError{step: mcpStepRegister, server: serverCfg.Name, err: registerErr}
		}

		if verbose {
			_, _ = fmt.Fprintf(stderr, "[mcp] %q discovered %d tool(s), registered %d\n", serverCfg.Name, len(mcpTools), len(filtered))
			for _, discovered := range mcpTools {
				if builtinNames[discovered.Name] {
					_, _ = fmt.Fprintf(stderr, "[mcp] Skipping %q from %q (conflicts with built-in tool)\n", discovered.Name, serverCfg.Name)
				}
			}
		}

		req.Tools = append(req.Tools, filtered...)
	}
	return mcpRouter, nil
}

// classifyConnectError maps an MCP connect error to its Outcome cause. Typed
// checks run first; the text match is a compatibility fallback for errors that
// carry no type.
//
// @anchor:agentrun:policy Classify MCP connect errors as config (unset env, unsupported transport) or runtime.
func classifyConnectError(err error) Cause {
	if errors.Is(err, envinterp.ErrUnsetEnv) {
		return CauseConfig
	}
	var transportErr *mcpclient.UnsupportedTransportError
	if errors.As(err, &transportErr) {
		return CauseConfig
	}
	if msg := err.Error(); strings.Contains(msg, "environment variable") || strings.Contains(msg, "unsupported MCP transport") {
		return CauseConfig
	}
	return CauseRuntime
}
