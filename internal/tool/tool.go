package tool

import (
	"fmt"
	"strings"

	"github.com/jrswab/axe/internal/provider"
	"github.com/jrswab/axe/internal/toolname"
)

// CallAgentToolName is the constant name for the sub-agent invocation tool.
const CallAgentToolName = toolname.CallAgent

// CallAgentTool returns the call_agent tool definition for LLM tool calling.
// The allowedAgents list is included in the description and parameter descriptions
// so the LLM knows which agent names are valid.
func CallAgentTool(allowedAgents []string) provider.Tool {
	agentList := strings.Join(allowedAgents, ", ")

	return provider.Tool{
		Name:        CallAgentToolName,
		Description: "Delegate a task to a sub-agent. The sub-agent runs independently with its own context and returns only its final result. Available agents: " + agentList,
		Parameters: map[string]provider.ToolParameter{
			"agent": {
				Type:        "string",
				Description: "Name of the sub-agent to invoke (must be one of: " + agentList + ")",
				Required:    true,
			},
			"task": {
				Type:        "string",
				Description: "What you need the sub-agent to do",
				Required:    true,
			},
			"context": {
				Type:        "string",
				Description: "Additional context from your conversation to pass along",
				Required:    false,
			},
		},
	}
}

// CallAgentArgs holds the validated arguments of a call_agent tool call.
type CallAgentArgs struct {
	Agent   string
	Task    string
	Context string
}

// @anchor:agent-run:validation Validate the call_agent arguments before a
// Nested Run starts: agent and task are required and the agent must be one of
// the parent's configured sub_agents. Messages are user-facing tool-result text.
func ValidateCallAgentArgs(call provider.ToolCall, allowedAgents []string) (CallAgentArgs, error) {
	args := CallAgentArgs{
		Agent:   call.Arguments["agent"],
		Task:    call.Arguments["task"],
		Context: call.Arguments["context"],
	}

	if args.Agent == "" {
		return CallAgentArgs{}, fmt.Errorf(`"agent" argument is required`)
	}
	if args.Task == "" {
		return CallAgentArgs{}, fmt.Errorf(`"task" argument is required`)
	}

	for _, allowed := range allowedAgents {
		if allowed == args.Agent {
			return args, nil
		}
	}
	return CallAgentArgs{}, fmt.Errorf("agent %q is not in this agent's sub_agents list", args.Agent)
}
