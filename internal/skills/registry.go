package skills

import (
	"fmt"
	"sync"
)

// ============================================================================
// Skill Registry
// ============================================================================

// Registry manages all registered skills/commands
type Registry struct {
	mu       sync.RWMutex
	commands map[string]*Command
	disabled map[string]bool
}

// Global registry instance
var globalRegistry = &Registry{
	commands: make(map[string]*Command),
	disabled: make(map[string]bool),
}

// GetGlobalRegistry returns the global skill registry
func GetGlobalRegistry() *Registry {
	return globalRegistry
}

// RegisterCommand registers a raw command
func (r *Registry) RegisterCommand(cmd *Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	name := cmd.Prompt.CommandBase.Name
	if _, exists := r.commands[name]; exists {
		return fmt.Errorf("skill %q is already registered", name)
	}

	r.commands[name] = cmd

	// Register under aliases
	for _, alias := range cmd.Prompt.CommandBase.Aliases {
		r.commands[alias] = cmd
	}

	return nil
}

// Get retrieves a command by name
func (r *Registry) Get(name string) (*Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	cmd, ok := r.commands[name]
	return cmd, ok
}

// GetAll returns all registered commands
func (r *Registry) GetAll() []*Command {
	r.mu.RLock()
	defer r.mu.RUnlock()

	commands := make([]*Command, 0, len(r.commands))
	seen := make(map[*Command]bool)

	for _, cmd := range r.commands {
		if !seen[cmd] {
			commands = append(commands, cmd)
			seen[cmd] = true
		}
	}

	return commands
}

// Unregister removes a command and its aliases
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	cmd, exists := r.commands[name]
	if !exists {
		return
	}

	// Remove primary name
	delete(r.commands, name)

	// Remove aliases
	for _, alias := range cmd.Prompt.CommandBase.Aliases {
		delete(r.commands, alias)
	}
}

// Clear removes all commands
func (r *Registry) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands = make(map[string]*Command)
}

// SetDisabledSkills replaces the set of disabled skill names. Disabled skills
// remain registered (and visible in the UI) but are filtered out of the
// model's system prompt and blocked from invocation.
func (r *Registry) SetDisabledSkills(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.disabled = make(map[string]bool, len(names))
	for _, n := range names {
		r.disabled[n] = true
	}
}

// IsDisabled reports whether a skill has been turned off by the user.
func (r *Registry) IsDisabled(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.disabled[name]
}
