package subagent

import "github.com/jaylen/karsa/internal/agent"

// InteractiveStreamHook, when set by the App layer, routes a running sub-agent's
// user-facing interactive stream output (e.g. an AskUser) to the human
// watching rootChatID. It is the seam that lets a child agent reach the user:
// the subagent package never imports the App/Wails layer, so the App installs
// this hook at startup and re-emits the event on the root chat's stream.
//
// A nil hook means no UI is attached (e.g. headless/tests); sub-agent
// interactive events are simply not surfaced, and the agent's QuestionManager
// wait will block until aborted — exactly the pre-2c behavior.
var InteractiveStreamHook func(rootChatID, agentID string, output *agent.StreamOutput)

// emitInteractive forwards an interactive stream output to the hook if installed.
func emitInteractive(rootChatID, agentID string, output *agent.StreamOutput) {
	if InteractiveStreamHook != nil {
		InteractiveStreamHook(rootChatID, agentID, output)
	}
}

// TranscriptUpdateHook notifies the app layer that a sidechain transcript has
// changed. It is deliberately metadata-only: the frontend reloads the read-only
// transcript API instead of mixing child-agent content into the parent stream.
var TranscriptUpdateHook func(rootChatID, agentID string)

func emitTranscriptUpdate(rootChatID, agentID string) {
	if TranscriptUpdateHook != nil {
		TranscriptUpdateHook(rootChatID, agentID)
	}
}
