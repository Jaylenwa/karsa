package builtins

import (
	"context"
	"fmt"
	"runtime"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/llm"
	karsamcp "github.com/jaylen/karsa/internal/mcp"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
)

// RegisterDefaultTools registers the builtin tools into the provided registry.
func RegisterDefaultTools(ctx context.Context, registry tools.Registry, catalog *llm.ModelCatalog, store state.StateStore, dataDir string, approval *agent.ApprovalManager, mcpManager *karsamcp.Manager, configStore ConfigStore, configApply ConfigApplyFunc, automationStore AutomationStore) error {
	if registry == nil {
		return fmt.Errorf("registry cannot be nil")
	}

	toolsToRegister := []tools.Tool{
		&BashOutputTool{},
		&KillBashTool{},
		&BashListTool{},
		&FileReadTool{},
		&ViewImageTool{},
		&FileWriteTool{},
		&FileEditTool{},
		&FileDeleteTool{},
		&GlobTool{},
		&GrepTool{},
		&WebSearchTool{},
		&WebFetchTool{},
		&AgentStopTool{},
		NewAgentTool(catalog, registry, store, dataDir, approval),
		&SkillTool{},
		&PlanStartTool{},
		&PlanSubmitTool{},
		NewConfigTool(configStore, configApply),
		&MemoryWriteTool{},
		&MemoryReadTool{},
		&MemoryListTool{},
		&MemoryDeleteTool{},
		&TodoWriteTool{},
		&AskUserTool{},
		&SendAgentMessageTool{},
		NewCronCreateTool(automationStore),
		NewCronDeleteTool(automationStore),
		NewCronListTool(automationStore),
		&AgentResultTool{},
		NewMcpAuthTool(mcpManager),
		&PowerShellTool{},
		NewToolSearchTool(mcpManager),
		NewListMcpResourcesTool(mcpManager),
		NewReadMcpResourceTool(mcpManager),
		NewListMcpPromptsTool(mcpManager),
		NewRenderMcpPromptTool(mcpManager),
	}

	// The Bash tool is Unix-shell oriented. On Windows the agent uses the
	// PowerShell tool instead; the Bash* management tools above stay registered
	// because PowerShell's background processes share that machinery.
	if runtime.GOOS != "windows" {
		toolsToRegister = append(toolsToRegister, &BashTool{})
	}

	for _, tool := range toolsToRegister {
		if err := registry.Register(ctx, tool); err != nil {
			return fmt.Errorf("register %s tool: %w", tool.Name(), err)
		}
	}

	return nil
}
