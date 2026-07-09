// Package im holds the platform-neutral security state for the IM integration:
// the allowlist and conversation bindings (persisted), plus pairing codes, a
// redeem rate-limiter, and a message-dedup set (in-memory only).
//
// It is a leaf package: it imports neither internal/channels nor internal/app,
// so it stays independently testable and free of import cycles. The app wraps it
// to satisfy channels.Store.
//
// Security posture: IM-driven runs default to auto-review because phone control
// cannot wait for desktop approval prompts. The allowlist remains the primary
// remote-execution gate. It is deny-by-default (empty = nobody) and fail-closed
// (a corrupt/unreadable state file yields an empty allowlist, never an open one).
package im

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	pairingCodeLen = 8
	// Crockford base32 alphabet (no I/L/O/U) — typeable, unambiguous. len 32
	// divides 256, so a uniform byte maps to a uniform symbol.
	pairingAlphabet            = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	DefaultPairingTTL          = 5 * time.Minute
	maxRedeemFailuresPerSender = 5
	redeemWindow               = time.Minute
	maxSeenEntries             = 4096
)

// Binding is the persisted routing record for one IM conversation.
type Binding struct {
	ConvKey           string `json:"convKey"`
	KarsaChatID       string `json:"karsaChatId"`
	WorkspaceMode     string `json:"workspaceMode"`
	ProjectID         string `json:"projectId,omitempty"`
	ProjectPath       string `json:"projectPath,omitempty"`
	PermissionProfile string `json:"permissionProfile,omitempty"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
}

type allowEntry struct {
	Channel     string `json:"channel"`
	AccountID   string `json:"accountId"`
	IMUserID    string `json:"imUserId"`
	DisplayName string `json:"displayName,omitempty"`
	AddedAt     int64  `json:"addedAt"`
}

// persisted is the on-disk shape of im-state.json.
type persisted struct {
	Allow    map[string]allowEntry `json:"allow"`
	Bindings map[string]Binding    `json:"bindings"`
}

type pairingCode struct {
	code      string
	expiresAt time.Time
}

// Store is the IM security state. Methods are safe for concurrent use.
type Store struct {
	mu   sync.Mutex
	path string
	now  func() time.Time // injectable clock for tests

	// persisted
	allow    map[string]allowEntry
	bindings map[string]Binding

	// ephemeral (in-memory only) — losing these on restart is the safe failure
	pairing   *pairingCode           // at most one outstanding code
	limiter   map[string][]time.Time // senderKey -> recent failed redeem times
	seen      map[string]struct{}    // dedup set
	seenOrder []string               // FIFO for bounded eviction
}

// New creates a store backed by <dataDir>/im-state.json. Call Load before use.
func New(dataDir string) *Store {
	return &Store{
		path:     filepath.Join(dataDir, "im-state.json"),
		now:      time.Now,
		allow:    map[string]allowEntry{},
		bindings: map[string]Binding{},
		limiter:  map[string][]time.Time{},
		seen:     map[string]struct{}{},
	}
}

// Load reads persisted allowlist + bindings. On any read/parse failure it leaves
// the store empty (deny-all) and returns the error for the caller to log — it
// never proceeds with a partial allowlist.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		slog.Error("im: cannot read state, using empty allowlist (deny-all)", "path", s.path, "err", err)
		return err
	}
	var p persisted
	if err := json.Unmarshal(data, &p); err != nil {
		slog.Error("im: state file is corrupt, using empty allowlist (deny-all)", "path", s.path, "err", err)
		return err
	}
	if p.Allow != nil {
		s.allow = p.Allow
	}
	if p.Bindings != nil {
		s.bindings = p.Bindings
	}
	return nil
}

// saveLocked writes state atomically (temp file + rename) with 0600 perms.
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(persisted{Allow: s.allow, Bindings: s.bindings}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func allowKey(channel, accountID, imUserID string) string {
	return channel + "/" + accountID + "/" + imUserID
}

// IsAllowed reports whether a sender is on the allowlist. Empty user id is never
// allowed.
func (s *Store) IsAllowed(channel, accountID, imUserID string) bool {
	if imUserID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.allow[allowKey(channel, accountID, imUserID)]
	return ok
}

// Binding returns the binding for a conversation, if any.
func (s *Store) Binding(convKey string) (Binding, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bindings[convKey]
	return b, ok
}

// SaveBinding persists/updates a conversation binding (atomic).
func (s *Store) SaveBinding(b Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UnixMilli()
	if existing, ok := s.bindings[b.ConvKey]; ok {
		b.CreatedAt = existing.CreatedAt
	} else {
		b.CreatedAt = now
	}
	b.UpdatedAt = now
	s.bindings[b.ConvKey] = b
	return s.saveLocked()
}

// GeneratePairingCode creates a fresh one-time code, invalidating any prior one
// (so the live keyspace is always exactly one value). The code is ephemeral.
func (s *Store) GeneratePairingCode(ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = DefaultPairingTTL
	}
	code, err := randomCode(pairingCodeLen)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairing = &pairingCode{code: code, expiresAt: s.now().Add(ttl)}
	return code, nil
}

// RedeemPairing validates a code from an un-allowed sender. On success it adds
// the sender to the allowlist (persisted atomically before returning) and
// consumes the code. Failures are rate-limited per sender. The bool is the only
// observable signal — callers must treat all failures identically (silence).
func (s *Store) RedeemPairing(channel, accountID, imUserID, displayName, code string) (bool, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	limiterKey := allowKey(channel, accountID, imUserID)
	if s.rateLimitedLocked(limiterKey) {
		return false, nil
	}

	now := s.now()
	if s.pairing == nil || now.After(s.pairing.expiresAt) {
		s.pairing = nil
		s.recordFailureLocked(limiterKey, now)
		return false, nil
	}
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.pairing.code)) != 1 {
		s.recordFailureLocked(limiterKey, now)
		return false, nil
	}

	// Success: consume the code and grant access. Persist the grant durably
	// before reporting success so a crash can't claim a phantom pairing.
	s.pairing = nil
	s.allow[limiterKey] = allowEntry{
		Channel:     channel,
		AccountID:   accountID,
		IMUserID:    imUserID,
		DisplayName: displayName,
		AddedAt:     now.UnixMilli(),
	}
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

// rateLimitedLocked prunes the sender's failure window and reports whether it is
// at/over the limit. Caller must hold s.mu.
func (s *Store) rateLimitedLocked(key string) bool {
	cutoff := s.now().Add(-redeemWindow)
	times := s.limiter[key]
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.limiter[key] = kept
	return len(kept) >= maxRedeemFailuresPerSender
}

func (s *Store) recordFailureLocked(key string, now time.Time) {
	s.limiter[key] = append(s.limiter[key], now)
}

// MarkSeen atomically claims a message id for processing. It returns true if the
// id was already claimed (a duplicate to drop). On a failed run the caller
// should UnmarkSeen so a transport redelivery is still processed.
func (s *Store) MarkSeen(channel, rawID string) bool {
	if rawID == "" {
		return false // cannot dedup without an id; process it
	}
	key := channel + "/" + rawID
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[key]; ok {
		return true
	}
	s.seen[key] = struct{}{}
	s.seenOrder = append(s.seenOrder, key)
	if len(s.seenOrder) > maxSeenEntries {
		oldest := s.seenOrder[0]
		s.seenOrder = s.seenOrder[1:]
		delete(s.seen, oldest)
	}
	return false
}

// UnmarkSeen releases a previously claimed message id (used when the run failed
// to start, so the sender can retry).
func (s *Store) UnmarkSeen(channel, rawID string) {
	if rawID == "" {
		return
	}
	key := channel + "/" + rawID
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[key]; !ok {
		return
	}
	delete(s.seen, key)
	for i, k := range s.seenOrder {
		if k == key {
			s.seenOrder = append(s.seenOrder[:i], s.seenOrder[i+1:]...)
			break
		}
	}
}

// AllowedPeer is an exported view of one allowlist entry (for the settings UI).
type AllowedPeer struct {
	Channel     string `json:"channel"`
	AccountID   string `json:"accountId"`
	IMUserID    string `json:"imUserId"`
	DisplayName string `json:"displayName,omitempty"`
	AddedAt     int64  `json:"addedAt"`
}

// ListAllowed returns all allowlist entries, sorted by AddedAt (oldest first).
func (s *Store) ListAllowed() []AllowedPeer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AllowedPeer, 0, len(s.allow))
	for _, e := range s.allow {
		out = append(out, AllowedPeer{
			Channel:     e.Channel,
			AccountID:   e.AccountID,
			IMUserID:    e.IMUserID,
			DisplayName: e.DisplayName,
			AddedAt:     e.AddedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AddedAt < out[j].AddedAt })
	return out
}

// Revoke removes a peer from the allowlist and persists atomically. Removing a
// peer does not terminate an in-flight run; it only blocks future messages.
func (s *Store) Revoke(channel, accountID, imUserID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := allowKey(channel, accountID, imUserID)
	if _, ok := s.allow[key]; !ok {
		return nil
	}
	delete(s.allow, key)
	return s.saveLocked()
}

// RevokeChannel removes every allowlist entry for a channel and persists once,
// returning the number removed. Called when a channel is unbound so its paired
// users don't linger (and silently regain access if it's later re-bound).
func (s *Store) RevokeChannel(channel string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key, e := range s.allow {
		if e.Channel == channel {
			delete(s.allow, key)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}

func randomCode(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = pairingAlphabet[int(b)%len(pairingAlphabet)]
	}
	return string(out), nil
}
