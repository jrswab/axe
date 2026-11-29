package tool

import (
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

// EffectiveAllowedHosts returns the effective allowed hosts for a sub-agent.
// If subAgent is non-nil (even if empty), it is used as-is.
// If subAgent is nil, parent is inherited.
func EffectiveAllowedHosts(subAgent, parent []string) []string {
	if subAgent == nil {
		return parent
	}
	return subAgent
}
