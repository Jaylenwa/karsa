package tools

import (
	"context"
	"errors"
	"sync"
)

var (
	ErrToolAlreadyRegistered = errors.New("tool already registered")
	ErrToolNotFound          = errors.New("tool not found")
)

// Registry is a tool registry that supports registration and lookup.
type Registry interface {
	Register(ctx context.Context, tool Tool) error
	Unregister(ctx context.Context, name string) error
	Get(ctx context.Context, name string) (Tool, error)
	List(ctx context.Context) ([]Tool, error)
	ListByCategory(ctx context.Context, category ToolCategory) ([]Tool, error)
}

// toolRegistry is a simple in-memory registry implementation.
type toolRegistry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry creates a new tool registry.
func NewRegistry() Registry {
	return &toolRegistry{
		tools: make(map[string]Tool),
	}
}

// Register adds a tool to the registry.
func (r *toolRegistry) Register(ctx context.Context, tool Tool) error {
	if tool == nil {
		return errors.New("tool cannot be nil")
	}
	name := tool.Name()
	if name == "" {
		return errors.New("tool name cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; ok {
		return ErrToolAlreadyRegistered
	}
	r.tools[name] = tool
	return nil
}

// Unregister removes a tool from the registry.
func (r *toolRegistry) Unregister(ctx context.Context, name string) error {
	if name == "" {
		return errors.New("tool name cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; !ok {
		return ErrToolNotFound
	}
	delete(r.tools, name)
	return nil
}

// Get returns a tool by name.
func (r *toolRegistry) Get(ctx context.Context, name string) (Tool, error) {
	if name == "" {
		return nil, errors.New("tool name cannot be empty")
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	tool, ok := r.tools[name]
	if !ok {
		return nil, ErrToolNotFound
	}
	return tool, nil
}

// List returns all registered tools.
func (r *toolRegistry) List(ctx context.Context) ([]Tool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tools := make([]Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		tools = append(tools, tool)
	}
	return tools, nil
}

// ListByCategory returns all tools in a category.
func (r *toolRegistry) ListByCategory(ctx context.Context, category ToolCategory) ([]Tool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	results := make([]Tool, 0)
	for _, tool := range r.tools {
		if tool.Category() == category {
			results = append(results, tool)
		}
	}
	return results, nil
}
