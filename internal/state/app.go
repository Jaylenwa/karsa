package state

import (
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
)

// FileStateCache represents cached file state to avoid repeated reads
type FileStateCache struct {
	Content     map[string][]byte
	ModTime     map[string]time.Time
	MaxSize     int64
	CurrentSize int64
}

// Settings represents application settings
type Settings struct {
	Model      string
	APIKey     string
	DataDir    string
	CustomData map[string]interface{}
}

// MCPConnection represents a connection to an MCP server
type MCPConnection struct {
	ID    string
	Name  string
	URL   string
	Tools []tools.Tool
}

// SpeculationState represents the state of speculative execution
type SpeculationState struct {
	Enabled            bool
	PendingSuggestions []*SpeculativeSuggestion
}

// SpeculativeSuggestion represents a speculative response
type SpeculativeSuggestion struct {
	ID       string
	Content  string
	Accepted bool
}

// PermissionContext represents permission information
type PermissionContext struct {
	UserID           string
	Roles            []string
	AllowedResources []string
	DeniedResources  []string
	AllowlistedTools []string
	BlocklistedTools []string
	CustomData       map[string]interface{}
}

// Chat represents a chat session
type Chat struct {
	ID           string                  `json:"id"`
	Title        string                  `json:"title"`
	Messages     []*message.AgentMessage `json:"messages"`
	CreatedAt    time.Time               `json:"created_at"`
	UpdatedAt    time.Time               `json:"updated_at"`
	SessionRules *sessions.SessionRules  `json:"sessionRules,omitempty"`
	SessionType  string                  `json:"sessionType,omitempty"` // "project" or "chat"
	ProjectID    string                  `json:"projectId,omitempty"`   // FK to projects index
	ProjectPath  string                  `json:"projectPath,omitempty"` // user-selected folder for project sessions
	SandboxPath  string                  `json:"sandboxPath,omitempty"` // auto-generated sandbox dir for chat sessions
	PinnedAt     time.Time               `json:"pinnedAt,omitempty"`    // time when the session was pinned
	ArchivedAt   time.Time               `json:"archivedAt,omitempty"`  // time when the session was archived
}

// Project represents a project with its own sessions and settings
type Project struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Path              string    `json:"path"`
	DefaultModel      string    `json:"defaultModel,omitempty"`
	PermissionProfile string    `json:"permissionProfile,omitempty"`
	GitURL            string    `json:"gitUrl,omitempty"`
	DefaultBranch     string    `json:"defaultBranch,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// AppState represents the complete application state
type AppState struct {
	Chats            map[string]*Chat
	Projects         map[string]*Project
	ActiveChatID     string
	Messages         []*message.AgentMessage // Legacy single-chat messages
	Tools            map[string]tools.Tool
	Cache            FileStateCache
	Settings         Settings
	Permissions      PermissionContext
	Plugins          map[string]interface{}
	MCPServers       []MCPConnection
	SpeculationState SpeculationState
	FileHistory      map[string]*filehistory.State `json:"fileHistory,omitempty"` // per-chat file history for rewind
	LastModified     time.Time
}

// NewAppState creates a new AppState
func NewAppState() *AppState {
	return &AppState{
		Chats:    make(map[string]*Chat),
		Projects: make(map[string]*Project),
		Messages: make([]*message.AgentMessage, 0),
		Tools:    make(map[string]tools.Tool),
		Cache: FileStateCache{
			Content:     make(map[string][]byte),
			ModTime:     make(map[string]time.Time),
			MaxSize:     100 * 1024 * 1024,
			CurrentSize: 0,
		},
		Settings: Settings{
			CustomData: make(map[string]interface{}),
		},
		Permissions: PermissionContext{
			Roles:            make([]string, 0),
			AllowedResources: make([]string, 0),
			DeniedResources:  make([]string, 0),
			AllowlistedTools: make([]string, 0),
			BlocklistedTools: make([]string, 0),
			CustomData:       make(map[string]interface{}),
		},
		Plugins:    make(map[string]interface{}),
		MCPServers: make([]MCPConnection, 0),
		SpeculationState: SpeculationState{
			Enabled:            false,
			PendingSuggestions: make([]*SpeculativeSuggestion, 0),
		},
		LastModified: time.Now(),
	}
}

// Copy creates a deep copy of the AppState
func (as *AppState) Copy() *AppState {
	stateCopy := *as

	stateCopy.Chats = make(map[string]*Chat, len(as.Chats))
	for k, v := range as.Chats {
		chatCopy := *v
		chatCopy.Messages = make([]*message.AgentMessage, len(v.Messages))
		for i, msg := range v.Messages {
			msgCopy := *msg
			msgCopy.Usage = msg.Usage.Clone()
			chatCopy.Messages[i] = &msgCopy
		}
		stateCopy.Chats[k] = &chatCopy
	}

	stateCopy.Projects = make(map[string]*Project, len(as.Projects))
	for k, v := range as.Projects {
		projectCopy := *v
		stateCopy.Projects[k] = &projectCopy
	}

	stateCopy.Messages = make([]*message.AgentMessage, len(as.Messages))
	for i, msg := range as.Messages {
		msgCopy := *msg
		msgCopy.Usage = msg.Usage.Clone()
		stateCopy.Messages[i] = &msgCopy
	}

	stateCopy.Tools = make(map[string]tools.Tool, len(as.Tools))
	for k, v := range as.Tools {
		stateCopy.Tools[k] = v
	}

	stateCopy.Cache = FileStateCache{
		Content:     make(map[string][]byte, len(as.Cache.Content)),
		ModTime:     make(map[string]time.Time, len(as.Cache.ModTime)),
		MaxSize:     as.Cache.MaxSize,
		CurrentSize: as.Cache.CurrentSize,
	}
	for k, v := range as.Cache.Content {
		contentCopy := make([]byte, len(v))
		copy(contentCopy, v)
		stateCopy.Cache.Content[k] = contentCopy
	}
	for k, v := range as.Cache.ModTime {
		stateCopy.Cache.ModTime[k] = v
	}

	stateCopy.MCPServers = make([]MCPConnection, len(as.MCPServers))
	copy(stateCopy.MCPServers, as.MCPServers)

	stateCopy.Plugins = make(map[string]interface{}, len(as.Plugins))
	for k, v := range as.Plugins {
		stateCopy.Plugins[k] = v
	}

	stateCopy.Permissions = PermissionContext{
		UserID:           as.Permissions.UserID,
		Roles:            append([]string{}, as.Permissions.Roles...),
		AllowedResources: append([]string{}, as.Permissions.AllowedResources...),
		DeniedResources:  append([]string{}, as.Permissions.DeniedResources...),
		AllowlistedTools: append([]string{}, as.Permissions.AllowlistedTools...),
		BlocklistedTools: append([]string{}, as.Permissions.BlocklistedTools...),
		CustomData:       make(map[string]interface{}, len(as.Permissions.CustomData)),
	}
	for k, v := range as.Permissions.CustomData {
		stateCopy.Permissions.CustomData[k] = v
	}

	stateCopy.Settings = Settings{
		Model:      as.Settings.Model,
		APIKey:     as.Settings.APIKey,
		DataDir:    as.Settings.DataDir,
		CustomData: make(map[string]interface{}, len(as.Settings.CustomData)),
	}
	for k, v := range as.Settings.CustomData {
		stateCopy.Settings.CustomData[k] = v
	}

	stateCopy.SpeculationState = SpeculationState{
		Enabled:            as.SpeculationState.Enabled,
		PendingSuggestions: make([]*SpeculativeSuggestion, len(as.SpeculationState.PendingSuggestions)),
	}
	for i, suggestion := range as.SpeculationState.PendingSuggestions {
		suggestionCopy := *suggestion
		stateCopy.SpeculationState.PendingSuggestions[i] = &suggestionCopy
	}

	// Deep-copy FileHistory (map of pointers to complex structs)
	stateCopy.FileHistory = make(map[string]*filehistory.State, len(as.FileHistory))
	for k, v := range as.FileHistory {
		if v == nil {
			continue
		}
		fhCopy := *v
		fhCopy.ScanCache = make(map[string]filehistory.ScanCacheEntry, len(v.ScanCache))
		for ck, cv := range v.ScanCache {
			fhCopy.ScanCache[ck] = cv
		}
		fhCopy.Snapshots = make([]filehistory.Snapshot, len(v.Snapshots))
		for i := range v.Snapshots {
			snap := v.Snapshots[i]
			snap.Files = make(map[string]filehistory.FileEntry, len(snap.Files))
			for fk, fb := range v.Snapshots[i].Files {
				snap.Files[fk] = fb
			}
			if len(v.Snapshots[i].Baseline) > 0 {
				snap.Baseline = make(map[string]filehistory.FileEntry, len(v.Snapshots[i].Baseline))
				for bk, bv := range v.Snapshots[i].Baseline {
					snap.Baseline[bk] = bv
				}
			}
			fhCopy.Snapshots[i] = snap
		}
		stateCopy.FileHistory[k] = &fhCopy
	}

	stateCopy.LastModified = as.LastModified
	return &stateCopy
}

// StateStore provides thread-safe access to application state
type StateStore interface {
	GetState() (*AppState, error)
	SetState(update func(*AppState) *AppState) error
	GetChatLock(chatID string) *sync.Mutex
}

// MessagePersistence provides independent message persistence operations
// This interface decouples message storage from in-memory state management
type MessagePersistence interface {
	// AppendMessages appends messages to a chat's persistent storage
	AppendMessages(chatID string, messages []*message.AgentMessage) error
	// ReplaceMessages replaces a chat's persistent storage with messages
	ReplaceMessages(chatID string, messages []*message.AgentMessage) error
	// GetMessages reads all messages for a chat from persistent storage
	GetMessages(chatID string) ([]*message.AgentMessage, error)
	// UpdateMessage updates a single message in persistent storage by ID
	UpdateMessage(chatID string, messageID string, msg *message.AgentMessage) error
}

// FileHistorySnapshotPersistence provides persistence operations for workspace journal snapshots.
type FileHistorySnapshotPersistence interface {
	// RemoveFileHistorySnapshots removes persisted file-history snapshot entries for the given messages.
	RemoveFileHistorySnapshots(chatID string, messageIDs []string) error
}

// InMemoryStore is an in-memory implementation of StateStore
type InMemoryStore struct {
	mu         sync.RWMutex
	state      *AppState
	chatLocks  map[string]*sync.Mutex // per-chat locks for concurrent safety
	chatLockMu sync.Mutex             // protects chatLocks map
}

// NewInMemoryStore creates a new in-memory state store
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{
		state:     NewAppState(),
		chatLocks: make(map[string]*sync.Mutex),
	}
}

// GetChatLock returns the mutex for a specific chat, creating it if needed.
// This ensures that concurrent requests to the same chat are serialized.
func (s *InMemoryStore) GetChatLock(chatID string) *sync.Mutex {
	s.chatLockMu.Lock()
	defer s.chatLockMu.Unlock()
	if s.chatLocks[chatID] == nil {
		s.chatLocks[chatID] = &sync.Mutex{}
	}
	return s.chatLocks[chatID]
}

// GetOrCreateChatLock atomically gets or creates a lock for the given chat.
// Returns the lock and a boolean indicating if it was newly created.
func (s *InMemoryStore) GetOrCreateChatLock(chatID string) (*sync.Mutex, bool) {
	s.chatLockMu.Lock()
	defer s.chatLockMu.Unlock()
	if s.chatLocks[chatID] == nil {
		s.chatLocks[chatID] = &sync.Mutex{}
		return s.chatLocks[chatID], true
	}
	return s.chatLocks[chatID], false
}

// RemoveChatLock removes the lock for a chat when it's no longer needed.
// This is called when a chat is deleted to prevent memory leaks.
func (s *InMemoryStore) RemoveChatLock(chatID string) {
	s.chatLockMu.Lock()
	defer s.chatLockMu.Unlock()
	delete(s.chatLocks, chatID)
}

// GetState returns a copy of the current state
func (s *InMemoryStore) GetState() (*AppState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Copy(), nil
}

// SetState atomically updates the state
func (s *InMemoryStore) SetState(update func(*AppState) *AppState) error {
	s.mu.Lock()
	oldState := s.state.Copy()
	s.state = update(oldState)
	s.mu.Unlock()

	return nil
}
