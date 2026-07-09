package channels

import "github.com/jaylen/karsa/internal/api"

// RunSpec is a platform-neutral request to run a single agent turn. It is the
// subset of api.ChatStreamRequest that IM-driven runs need; the app-side
// adapter fills in the rest (RunID, UserMessageID, ...).
type RunSpec struct {
	Text              string
	ChatID            string // "" starts a new session
	ProjectID         string
	ProjectPath       string
	PermissionProfile string
	StartInPlanMode   bool
	Attachments       []InboundAttachment // resolved inbound media (e.g. photos)
}

// RunHandle identifies a started run.
type RunHandle struct {
	ChatID string
}

// Runner starts agent turns on behalf of channels. The app implements this by
// wrapping startChatStream; channels never imports app. onEvent receives every
// stream event for the run (mirroring the frontend stream); onFinish fires once
// when the run reaches a terminal state.
//
// This mirrors the inversion already used by automation.Runner.
type Runner interface {
	StartRun(spec RunSpec, onEvent func(api.StreamEvent), onFinish func(status string, err error)) (RunHandle, error)
}
