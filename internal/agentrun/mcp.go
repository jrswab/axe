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

// connectMCP connects every MCP server in order, registers their tools behind
// the request's built-in tools and appends them to req.Tools. It returns nil
// when there are no servers. On failure it closes the router itself; on
// success the caller closes it. Verbose lines never print header values.
func connectMCP(ctx context.Context, servers []agent.MCPServerConfig, req *provider.Request, verbose bool, stderr io.Writer) (*mcpclient.Router, *Failure) {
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
			if errors.Is(connErr, envinterp.ErrUnsetEnv) || strings.Contains(connErr.Error(), "environment variable") || strings.Contains(connErr.Error(), "unsupported MCP transport") {
				return nil, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("failed to connect MCP server %q", serverCfg.Name), Err: connErr}
			}
			return nil, &Failure{Cause: CauseRuntime, Msg: fmt.Sprintf("failed to connect MCP server %q", serverCfg.Name), Err: connErr}
		}

		mcpTools, listErr := client.ListTools(ctx)
		if listErr != nil {
			_ = client.Close()
			_ = mcpRouter.Close()
			return nil, &Failure{Cause: CauseRuntime, Msg: fmt.Sprintf("failed to list tools from MCP server %q", serverCfg.Name), Err: listErr}
		}

		filtered, registerErr := mcpRouter.Register(client, mcpTools, builtinNames)
		if registerErr != nil {
			_ = client.Close()
			_ = mcpRouter.Close()
			return nil, &Failure{Cause: CauseConfig, Msg: fmt.Sprintf("failed to register MCP tools from %q", serverCfg.Name), Err: registerErr}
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
