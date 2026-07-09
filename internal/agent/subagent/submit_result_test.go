package subagent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/agent"
)

// testSchema requires a string "summary" and a string array "steps".
const testSchema = `{
	"type": "object",
	"properties": {
		"summary": {"type": "string"},
		"steps": {"type": "array", "items": {"type": "string"}}
	},
	"required": ["summary", "steps"],
	"additionalProperties": false
}`

func TestSubmitResultToolValidInput(t *testing.T) {
	tool, err := NewSubmitResultTool(json.RawMessage(testSchema))
	if err != nil {
		t.Fatalf("NewSubmitResultTool: %v", err)
	}

	input := map[string]interface{}{
		"summary": "do the thing",
		"steps":   []interface{}{"step one", "step two"},
	}
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if res.IsError {
		t.Fatalf("valid input flagged as error: %s", res.ErrorMessage)
	}
	if res.Metadata[agent.MetadataKeyAgentFinal] != true {
		t.Fatalf("expected Metadata[%s]=true, got %#v", agent.MetadataKeyAgentFinal, res.Metadata[agent.MetadataKeyAgentFinal])
	}
}

func TestSubmitResultToolInvalidInput(t *testing.T) {
	tool, err := NewSubmitResultTool(json.RawMessage(testSchema))
	if err != nil {
		t.Fatalf("NewSubmitResultTool: %v", err)
	}

	// Missing required "steps".
	input := map[string]interface{}{
		"summary": "incomplete",
	}
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if !res.IsError {
		t.Fatal("invalid input should be flagged as error")
	}
	if !strings.Contains(res.ErrorMessage, "submit_result rejected") {
		t.Fatalf("error message missing validation context: %q", res.ErrorMessage)
	}
	if res.Metadata[agent.MetadataKeyAgentFinal] == true {
		t.Fatal("invalid input must not set the agent-final signal")
	}
}

func TestNewSubmitResultToolBadSchema(t *testing.T) {
	if _, err := NewSubmitResultTool(json.RawMessage(`{not valid json`)); err == nil {
		t.Fatal("expected error for invalid schema JSON")
	}
	if _, err := NewSubmitResultTool(nil); err == nil {
		t.Fatal("expected error for empty schema")
	}
}
