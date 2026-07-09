package channels

// Connection-status plumbing. This is deliberately kept off the core Channel
// interface: not every platform has a long-lived connection whose state is worth
// surfacing, so reporting is an *optional* capability a channel opts into by
// implementing StatusAware. The manager auto-injects a reporter (tagged with the
// channel ID) into any channel that supports it.

// Connection state values reported by a channel. Kept as plain strings so they
// cross the Wails boundary to the frontend without a shared enum.
const (
	StatusConnected    = "connected"
	StatusConnecting   = "connecting"
	StatusReconnecting = "reconnecting"
	StatusDisconnected = "disconnected"
	StatusError        = "error"
)

// StatusReporter receives connection-state transitions for one channel. detail
// is an optional human-readable note (e.g. an error message); it may be empty.
type StatusReporter func(channelID, state, detail string)

// StatusAware is implemented by channels that can report connection state. The
// manager calls SetStatusReporter before Start, so the channel can fire the
// reporter from its connection lifecycle callbacks.
type StatusAware interface {
	SetStatusReporter(StatusReporter)
}
