package subagent

import "encoding/json"

// StructuredType discriminates the semantic intent of a structured mailbox
// message (Message.Kind == MessageKindStructured). Only the engine-interpreted
// types here trigger special handling; anything else — or an absent type — is
// treated as an opaque note surfaced to the recipient model verbatim.
type StructuredType string

const (
	// StructuredTypeNote is generic structured data with no special engine
	// handling. The JSON payload is echoed to the recipient as context.
	StructuredTypeNote StructuredType = "note"
	// StructuredTypeShutdown asks the recipient to gracefully wind down: it gets
	// one final turn to wrap up and return a result, then its run is aborted at
	// the next turn checkpoint.
	StructuredTypeShutdown StructuredType = "shutdown"
)

// StructuredEnvelope is the discriminated wrapper carried (JSON-encoded) in
// Message.Structured. Type selects engine behavior; Reason is optional
// human/agent-supplied context surfaced to the recipient.
type StructuredEnvelope struct {
	Type   StructuredType `json:"type"`
	Reason string         `json:"reason,omitempty"`
}

// structuredType extracts the discriminator from a structured payload,
// defaulting to StructuredTypeNote when the payload is empty, unparseable, or
// carries no type.
func structuredType(raw json.RawMessage) StructuredType {
	if env := parseEnvelope(raw); env.Type != "" {
		return env.Type
	}
	return StructuredTypeNote
}

// structuredReason returns the optional reason from a structured payload, or "".
func structuredReason(raw json.RawMessage) string {
	return parseEnvelope(raw).Reason
}

func parseEnvelope(raw json.RawMessage) StructuredEnvelope {
	var env StructuredEnvelope
	if len(raw) == 0 {
		return env
	}
	_ = json.Unmarshal(raw, &env)
	return env
}
