package builtins

import (
	"context"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func TestRegisterDefaultToolsUsesTodoWriteForTaskTracking(t *testing.T) {
	registry := tools.NewRegistry()
	if err := RegisterDefaultTools(context.Background(), registry, nil, nil, t.TempDir(), nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := registry.Get(context.Background(), "TodoWrite"); err != nil {
		t.Fatalf("TodoWrite not registered: %v", err)
	}
	for _, stale := range []string{"TaskCreate", "TaskList", "TaskGet", "TaskUpdate", "TaskStop"} {
		if _, err := registry.Get(context.Background(), stale); err == nil {
			t.Fatalf("%s should not be registered in the default tool set", stale)
		}
	}
}
