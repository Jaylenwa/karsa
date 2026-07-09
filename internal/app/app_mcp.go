package app

import (
	"context"

	karsamcp "github.com/jaylen/karsa/internal/mcp"
)

func (a *App) mcpScope(chatID string, workingDir string) karsamcp.Scope {
	if workingDir == "" && chatID != "" {
		workingDir = a.resolveSessionWorkingDir(chatID)
	}
	if workingDir == "" {
		workingDir = a.workingDir
	}
	return karsamcp.Scope{
		ChatID:     chatID,
		WorkingDir: workingDir,
		DataDir:    a.dataDir,
	}
}

func (a *App) ListMCPServers(chatID string, workingDir string) ([]karsamcp.ServerStatus, error) {
	return a.mcpManager.ListServers(context.Background(), a.mcpScope(chatID, workingDir))
}

func (a *App) GetMCPServerConfig(chatID string, workingDir string, name string) (karsamcp.ServerConfig, error) {
	return a.mcpManager.GetServerConfig(context.Background(), a.mcpScope(chatID, workingDir), name)
}

func (a *App) UpsertMCPServer(config karsamcp.ServerConfig) map[string]interface{} {
	if err := a.mcpManager.UpsertServer(context.Background(), config); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) DeleteMCPServer(name string) map[string]interface{} {
	if err := a.mcpManager.DeleteServer(context.Background(), name); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) ConnectMCPServer(chatID string, workingDir string, name string) map[string]interface{} {
	if err := a.mcpManager.Connect(context.Background(), a.mcpScope(chatID, workingDir), name); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) DisconnectMCPServer(chatID string, workingDir string, name string) map[string]interface{} {
	if err := a.mcpManager.Disconnect(a.mcpScope(chatID, workingDir), name); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) RestartMCPServer(chatID string, workingDir string, name string) map[string]interface{} {
	if err := a.mcpManager.Restart(context.Background(), a.mcpScope(chatID, workingDir), name); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) StartMCPAuth(chatID string, workingDir string, name string) (karsamcp.AuthResult, error) {
	return a.mcpManager.StartAuth(a.mcpScope(chatID, workingDir), name)
}

func (a *App) LogoutMCPServer(chatID string, workingDir string, name string) (karsamcp.AuthResult, error) {
	return a.mcpManager.Logout(a.mcpScope(chatID, workingDir), name)
}

func (a *App) ListMCPTools(chatID string, workingDir string, includeDeferred bool) ([]karsamcp.ToolInfo, error) {
	return a.mcpManager.ListToolInfos(context.Background(), a.mcpScope(chatID, workingDir), includeDeferred, nil)
}

func (a *App) ListMCPServerTools(chatID string, workingDir string, server string, includeDeferred bool) ([]karsamcp.ToolInfo, error) {
	return a.mcpManager.ListServerToolInfos(context.Background(), a.mcpScope(chatID, workingDir), server, includeDeferred, nil)
}

func (a *App) SearchMCPTools(chatID string, workingDir string, query string, maxResults int) (karsamcp.SearchResult, error) {
	return a.mcpManager.SearchTools(context.Background(), a.mcpScope(chatID, workingDir), query, maxResults)
}

func (a *App) ListMCPResources(chatID string, workingDir string) ([]karsamcp.ResourceInfo, error) {
	return a.mcpManager.ListResources(context.Background(), a.mcpScope(chatID, workingDir))
}

func (a *App) ListMCPServerResources(chatID string, workingDir string, server string) ([]karsamcp.ResourceInfo, error) {
	return a.mcpManager.ListServerResources(context.Background(), a.mcpScope(chatID, workingDir), server)
}

func (a *App) ReadMCPResource(chatID string, workingDir string, server string, uri string) (karsamcp.ReadResourceResult, error) {
	return a.mcpManager.ReadResource(context.Background(), a.mcpScope(chatID, workingDir), server, uri)
}

func (a *App) ListMCPPrompts(chatID string, workingDir string) ([]karsamcp.PromptInfo, error) {
	return a.mcpManager.ListPrompts(context.Background(), a.mcpScope(chatID, workingDir))
}

func (a *App) ListMCPServerPrompts(chatID string, workingDir string, server string) ([]karsamcp.PromptInfo, error) {
	return a.mcpManager.ListServerPrompts(context.Background(), a.mcpScope(chatID, workingDir), server)
}

func (a *App) RenderMCPPrompt(chatID string, workingDir string, server string, name string, args map[string]string) (karsamcp.RenderPromptResult, error) {
	return a.mcpManager.RenderPrompt(context.Background(), a.mcpScope(chatID, workingDir), server, name, args)
}

func (a *App) ResolveMCPElicitation(id string, action string, content map[string]interface{}) map[string]interface{} {
	if err := a.mcpManager.ResolveElicitation(karsamcp.ElicitationResolveRequest{
		ID:      id,
		Action:  action,
		Content: content,
	}); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}
