package channels

// Binding is the platform-neutral routing record for one IM conversation. It is
// kept minimal (plain strings, no internal/types or internal/im dependency) so
// the channels package stays a leaf the app injects into.
type Binding struct {
	KarsaChatID       string
	WorkspaceMode     string // "sandbox" | "project"
	ProjectID         string
	ProjectPath       string
	PermissionProfile string
}

// Store is the security + persistence backend the app injects into the manager.
// It owns the allowlist, conversation bindings, pairing redemption, and message
// dedup — all platform-neutral. Defined here (not in app) so the manager talks
// only to this interface and stays unit-testable with a fake.
//
// Security contract: IsAllowed is deny-by-default; a nil Store means the manager
// fails closed (processes nothing).
type Store interface {
	// IsAllowed reports whether a sender may drive runs.
	IsAllowed(channel, accountID, imUserID string) bool

	// Binding returns the binding for a conversation, if any.
	Binding(convKey string) (Binding, bool)
	// SaveBinding persists/updates a conversation binding.
	SaveBinding(convKey string, b Binding) error

	// RedeemPairing consumes a one-time pairing code from an un-allowed sender.
	// On success the sender is added to the allowlist and it returns true. All
	// failures must be indistinguishable to the caller (return false, no error
	// detail) to avoid a brute-force oracle.
	RedeemPairing(channel, accountID string, sender Identity, code string) (bool, error)

	// MarkSeen atomically claims a message id; true means it was already seen
	// (a duplicate to drop).
	MarkSeen(channel, rawID string) bool
	// UnmarkSeen releases a claim when the run failed to start, so a transport
	// redelivery is still processed.
	UnmarkSeen(channel, rawID string)
}
