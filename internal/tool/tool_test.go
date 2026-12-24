package tool

import (
	"strings"
	"testing"

	"github.com/jrswab/axe/internal/provider"
)

func TestCallAgentTool_Definition(t *testing.T) {
	tool := CallAgentTool([]string{"helper", "runner"})

	if tool.Name != CallAgentToolName {
		t.Errorf("Name = %q, want %q", tool.Name, CallAgentToolName)
	}
	if tool.Name != "call_agent" {
		t.Errorf("Name = %q, want %q", tool.Name, "call_agent")
	}

	// Description must contain available agent names
	if !strings.Contains(tool.Description, "helper") {
		t.Errorf("Description missing agent name 'helper': %q", tool.Description)
	}
	if !strings.Contains(tool.Description, "runner") {
		t.Errorf("Description missing agent name 'runner': %q", tool.Description)
	}

	// Must have exactly three parameters
	if len(tool.Parameters) != 3 {
		t.Fatalf("Parameters count = %d, want 3", len(tool.Parameters))
	}

	// Check "agent" parameter
	agentParam, ok := tool.Parameters["agent"]
	if !ok {
		t.Fatal("missing 'agent' parameter")
	}
	if agentParam.Type != "string" {
		t.Errorf("agent.Type = %q, want %q", agentParam.Type, "string")
	}
	if !agentParam.Required {
		t.Error("agent.Required = false, want true")
	}
	if !strings.Contains(agentParam.Description, "helper") {
		t.Errorf("agent.Description missing agent name 'helper': %q", agentParam.Description)
	}

	// Check "task" parameter
	taskParam, ok := tool.Parameters["task"]
	if !ok {
		t.Fatal("missing 'task' parameter")
	}
	if taskParam.Type != "string" {
		t.Errorf("task.Type = %q, want %q", taskParam.Type, "string")
	}
	if !taskParam.Required {
		t.Error("task.Required = false, want true")
	}

	// Check "context" parameter
	contextParam, ok := tool.Parameters["context"]
	if !ok {
		t.Fatal("missing 'context' parameter")
	}
	if contextParam.Type != "string" {
		t.Errorf("context.Type = %q, want %q", contextParam.Type, "string")
	}
	if contextParam.Required {
		t.Error("context.Required = true, want false")
	}
}

func TestCallAgentTool_EmptyAgents(t *testing.T) {
	tool := CallAgentTool([]string{})

	if tool.Name != CallAgentToolName {
		t.Errorf("Name = %q, want %q", tool.Name, CallAgentToolName)
	}

	// Must still have valid structure with 3 parameters
	if len(tool.Parameters) != 3 {
		t.Fatalf("Parameters count = %d, want 3", len(tool.Parameters))
	}

	if _, ok := tool.Parameters["agent"]; !ok {
		t.Error("missing 'agent' parameter")
	}
	if _, ok := tool.Parameters["task"]; !ok {
		t.Error("missing 'task' parameter")
	}
	if _, ok := tool.Parameters["context"]; !ok {
		t.Error("missing 'context' parameter")
	}
}

// --- call_agent argument validation ---

func TestValidateCallAgentArgs(t *testing.T) {
	tests := []struct {
		name          string
		arguments     map[string]string
		allowedAgents []string
		want          CallAgentArgs
		wantErr       string
	}{
		{
			name:          "empty agent name",
			arguments:     map[string]string{"agent": "", "task": "do something"},
			allowedAgents: []string{"helper"},
			wantErr:       `"agent" argument is required`,
		},
		{
			name:          "empty task",
			arguments:     map[string]string{"agent": "helper", "task": ""},
			allowedAgents: []string{"helper"},
			wantErr:       `"task" argument is required`,
		},
		{
			name:          "agent not allowed",
			arguments:     map[string]string{"agent": "unknown", "task": "do something"},
			allowedAgents: []string{"helper", "runner"},
			wantErr:       `agent "unknown" is not in this agent's sub_agents list`,
		},
		{
			name:          "valid without context",
			arguments:     map[string]string{"agent": "helper", "task": "do something"},
			allowedAgents: []string{"helper"},
			want:          CallAgentArgs{Agent: "helper", Task: "do something"},
		},
		{
			name:          "valid with context",
			arguments:     map[string]string{"agent": "helper", "task": "do something", "context": "the code is in main.go"},
			allowedAgents: []string{"helper"},
			want:          CallAgentArgs{Agent: "helper", Task: "do something", Context: "the code is in main.go"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			call := provider.ToolCall{ID: "test-1", Name: CallAgentToolName, Arguments: tt.arguments}
			got, err := ValidateCallAgentArgs(call, tt.allowedAgents)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("ValidateCallAgentArgs() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateCallAgentArgs() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Errorf("ValidateCallAgentArgs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
