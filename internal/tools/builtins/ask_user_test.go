package builtins

import (
	"context"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func TestAskUserUnavailableForIMDrivenRuns(t *testing.T) {
	result, err := (&AskUserTool{}).Call(context.Background(), map[string]interface{}{
		"questions": []map[string]interface{}{
			{
				"question": "Continue?",
				"header":   "Choice",
				"options": []map[string]string{
					{"label": "Yes", "description": "Continue"},
					{"label": "No", "description": "Stop"},
				},
			},
		},
	}, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-im", "originIM": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError {
		t.Fatalf("AskUser IM result = %#v, want tool error", result)
	}
}
