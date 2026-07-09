package subagent

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/skills"
)

// TestBuildSystemPrompt_ByteStable verifies the system prompt is identical
// across repeated calls with the same inputs. The skills list is sourced from
// a map (non-deterministic iteration), so without sorting the "Available
// Skills" section would reorder between spawns and bust the prompt cache.
func TestBuildSystemPrompt_ByteStable(t *testing.T) {
	reg := skills.GetGlobalRegistry()
	// Register out of alphabetical order to exercise the sort.
	names := []string{"zeta-skill", "alpha-skill", "mike-skill"}
	for _, n := range names {
		cmd := &skills.Command{Prompt: &skills.PromptCommand{
			CommandBase: skills.CommandBase{Name: n, Description: "desc of " + n},
		}}
		if err := reg.RegisterCommand(cmd); err != nil {
			t.Fatalf("register %q: %v", n, err)
		}
		defer reg.Unregister(n)
	}

	def := GeneralPurposeAgent()
	ctx := context.Background()

	first, err := BuildSystemPrompt(ctx, def, "/tmp/work", nil)
	if err != nil {
		t.Fatalf("first build: %v", err)
	}

	// Rebuild several times; map iteration order varies per call, so a single
	// extra build is not enough to reliably catch reordering.
	for i := range 20 {
		got, err := BuildSystemPrompt(ctx, def, "/tmp/work", nil)
		if err != nil {
			t.Fatalf("build %d: %v", i, err)
		}
		if got != first {
			t.Fatalf("system prompt not byte-stable on build %d:\n--- first ---\n%s\n--- got ---\n%s", i, first, got)
		}
	}

	// The injected skills must appear in sorted order within the section.
	ia := strings.Index(first, "- alpha-skill:")
	im := strings.Index(first, "- mike-skill:")
	iz := strings.Index(first, "- zeta-skill:")
	if ia < 0 || im < 0 || iz < 0 {
		t.Fatalf("expected all injected skills in prompt, got indices alpha=%d mike=%d zeta=%d", ia, im, iz)
	}
	if !(ia < im && im < iz) {
		t.Fatalf("skills not sorted: alpha=%d mike=%d zeta=%d", ia, im, iz)
	}
}
