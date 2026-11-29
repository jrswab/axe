package agentrun

import "fmt"

// Plan resolves a run's context without calling the provider. It never
// resolves credentials or calls Construct, creates no artifact directory,
// connects no MCP server and never calls the hook or observer. On failure the
// error is a non-nil *Failure.
// @anchor:agentrun:entry Resolve a Spec for a dry run without credentials, artifacts, MCP connections or hook calls.
func Plan(spec Spec) (DryRunInfo, error) {
	p, _, f := prepare(spec, false)
	if f != nil {
		return DryRunInfo{}, f
	}
	cfg := p.cfg

	filePaths := make([]string, len(p.files))
	for i, file := range p.files {
		filePaths[i] = file.Path
	}
	parallel := true
	if cfg.SubAgentsConf.Parallel != nil {
		parallel = *cfg.SubAgentsConf.Parallel
	}
	mcpServers := make([]string, len(p.effectiveMCP))
	for i, s := range p.effectiveMCP {
		mcpServers[i] = fmt.Sprintf("%s: %s (%s)", s.Name, s.URL, s.Transport)
	}
	userMessage := p.userMessage
	if len(spec.Messages) > 0 {
		userMessage = "(pre-built message history)"
	}
	return DryRunInfo{
		Model:           fmt.Sprintf("%s/%s", p.provName, p.modelName),
		Workdir:         p.workdir,
		Timeout:         p.timeout,
		Params:          paramsLine(cfg),
		Budget:          p.maxTokens,
		Stream:          spec.Stream || cfg.Stream,
		SystemPrompt:    p.systemPrompt,
		Skill:           p.skillContent,
		Files:           filePaths,
		UserMessage:     userMessage,
		Memory:          p.memoryEntries,
		MemoryEnabled:   cfg.Memory.Enabled,
		Tools:           p.effectiveTools,
		MCPServers:      mcpServers,
		SubAgents:       cfg.SubAgents,
		MaxDepth:        p.maxDepth,
		Parallel:        parallel,
		SubAgentTimeout: cfg.SubAgentsConf.Timeout,
		MessageCount:    len(spec.Messages),
	}, nil
}
