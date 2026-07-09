package subagent

import "testing"

func TestEffectiveDefaultMaxTurnsDefaultsUnlimited(t *testing.T) {
	t.Setenv(SubAgentMaxTurnsEnv, "")
	if got := EffectiveDefaultMaxTurns(); got != 0 {
		t.Fatalf("EffectiveDefaultMaxTurns = %d, want unlimited 0", got)
	}
}

func TestEffectiveDefaultMaxTurnsUsesEnvironment(t *testing.T) {
	t.Setenv(SubAgentMaxTurnsEnv, "75")
	if got := EffectiveDefaultMaxTurns(); got != 75 {
		t.Fatalf("EffectiveDefaultMaxTurns = %d, want 75", got)
	}
}

func TestEffectiveDefaultMaxTurnsIgnoresInvalidEnvironment(t *testing.T) {
	for _, value := range []string{"nope", "0", "-1"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(SubAgentMaxTurnsEnv, value)
			if got := EffectiveDefaultMaxTurns(); got != 0 {
				t.Fatalf("EffectiveDefaultMaxTurns = %d, want unlimited 0", got)
			}
		})
	}
}

func TestResolveMaxTurnsPrecedence(t *testing.T) {
	t.Setenv(SubAgentMaxTurnsEnv, "50")
	if got := ResolveMaxTurns(12, 30); got != 12 {
		t.Fatalf("ResolveMaxTurns request = %d, want 12", got)
	}
	if got := ResolveMaxTurns(0, 30); got != 30 {
		t.Fatalf("ResolveMaxTurns definition = %d, want 30", got)
	}
	if got := ResolveMaxTurns(0, 0); got != 50 {
		t.Fatalf("ResolveMaxTurns env = %d, want 50", got)
	}
}

func TestBuiltinAgentsDefaultToUnlimitedTurns(t *testing.T) {
	for _, def := range []*AgentDefinition{
		GeneralPurposeAgent(),
		ExploreAgent(),
		PlanAgent(),
	} {
		if def.MaxTurns != 0 {
			t.Fatalf("%s MaxTurns = %d, want default unlimited 0", def.AgentType, def.MaxTurns)
		}
	}
}
