package agent

import (
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/skills"
)

// TestBuildSkillsSection_ByteStable verifies the main agent's skills listing is
// rendered in a deterministic order. The skills come from a map
// (skills.Registry.GetAll ranges r.commands), so without sorting the
// "Available Skills" section reorders between turns and busts the prompt cache
// for the (large, long-lived) main system prompt.
func TestBuildSkillsSection_ByteStable(t *testing.T) {
	reg := skills.GetGlobalRegistry()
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

	first := buildSkillsSection()

	// Map iteration order varies per call; repeat enough to reliably catch
	// reordering of the skills section.
	for i := range 20 {
		got := buildSkillsSection()
		if got != first {
			t.Fatalf("skills section not byte-stable on build %d", i)
		}
	}

	ia := strings.Index(first, "- alpha-skill:")
	im := strings.Index(first, "- mike-skill:")
	iz := strings.Index(first, "- zeta-skill:")
	if ia < 0 || im < 0 || iz < 0 {
		t.Fatalf("expected all injected skills in section, got indices alpha=%d mike=%d zeta=%d", ia, im, iz)
	}
	if !(ia < im && im < iz) {
		t.Fatalf("skills not sorted: alpha=%d mike=%d zeta=%d", ia, im, iz)
	}
}

// TestBuildSkillsSection_ExcludesDisabled verifies a disabled skill is dropped
// from the main agent's listing without a restart.
func TestBuildSkillsSection_ExcludesDisabled(t *testing.T) {
	reg := skills.GetGlobalRegistry()
	names := []string{"on-skill", "off-skill"}
	for _, n := range names {
		cmd := &skills.Command{Prompt: &skills.PromptCommand{
			CommandBase: skills.CommandBase{Name: n, Description: "desc of " + n},
		}}
		if err := reg.RegisterCommand(cmd); err != nil {
			t.Fatalf("register %q: %v", n, err)
		}
		defer reg.Unregister(n)
	}
	reg.SetDisabledSkills([]string{"off-skill"})
	defer reg.SetDisabledSkills(nil)

	section := buildSkillsSection()
	if !strings.Contains(section, "- on-skill:") {
		t.Fatalf("expected enabled skill in section, got: %q", section)
	}
	if strings.Contains(section, "- off-skill:") {
		t.Fatalf("disabled skill should be excluded, got: %q", section)
	}
}
