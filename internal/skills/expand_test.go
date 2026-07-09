package skills

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseSkillMentions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []SkillMention
	}{
		{
			name:  "start",
			input: "/abc do it",
			want:  []SkillMention{{Name: "abc", Token: "/abc", Start: 0, End: 4}},
		},
		{
			name:  "after space",
			input: "hello /abc do it",
			want:  []SkillMention{{Name: "abc", Token: "/abc", Start: 6, End: 10}},
		},
		{
			name:  "after newline",
			input: "hello\n/abc do it",
			want:  []SkillMention{{Name: "abc", Token: "/abc", Start: 6, End: 10}},
		},
		{
			name:  "multiple",
			input: "use /a and /b-c:2",
			want: []SkillMention{
				{Name: "a", Token: "/a", Start: 4, End: 6},
				{Name: "b-c:2", Token: "/b-c:2", Start: 11, End: 17},
			},
		},
		{name: "url", input: "open https://example.test/a", want: nil},
		{name: "absolute path", input: "/Users/jaylen/a", want: nil},
		{name: "relative path", input: "./src/a.go", want: nil},
		{name: "path segment", input: "foo/bar", want: nil},
		{name: "chinese punctuation", input: "用：/abc", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseSkillMentions(tt.input)
			if len(got) == 0 {
				got = nil
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseSkillMentions(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		})
	}
}

func TestExpandSkillMentionsLegacySingleCommand(t *testing.T) {
	registry := GetGlobalRegistry()
	registry.Clear()
	t.Cleanup(registry.Clear)

	if err := registry.RegisterCommand(testSkillCommand("skill", func(args string) string {
		if args != "do it" {
			t.Fatalf("args = %q, want legacy args only", args)
		}
		return "expanded legacy"
	})); err != nil {
		t.Fatalf("register skill: %v", err)
	}

	result := ExpandSkillMentions("/skill do it", "/tmp")
	if result == nil || !result.WasExpanded {
		t.Fatal("result was not expanded")
	}
	if result.Original != "/skill do it" {
		t.Fatalf("Original = %q", result.Original)
	}
	if result.Expanded != "expanded legacy" {
		t.Fatalf("Expanded = %q", result.Expanded)
	}
}

func TestExpandSkillMentionsInlineAndMultiple(t *testing.T) {
	registry := GetGlobalRegistry()
	registry.Clear()
	t.Cleanup(registry.Clear)

	input := "use /a and /b to do it"
	if err := registry.RegisterCommand(testSkillCommand("a", func(args string) string {
		if args != input {
			t.Fatalf("skill a args = %q, want full input", args)
		}
		return "expanded a"
	})); err != nil {
		t.Fatalf("register a: %v", err)
	}
	if err := registry.RegisterCommand(testSkillCommand("b", func(args string) string {
		if args != input {
			t.Fatalf("skill b args = %q, want full input", args)
		}
		return "expanded b"
	})); err != nil {
		t.Fatalf("register b: %v", err)
	}

	result := ExpandSkillMentions(input, "/tmp")
	if result == nil || !result.WasExpanded {
		t.Fatal("result was not expanded")
	}
	if result.Original != input {
		t.Fatalf("Original = %q", result.Original)
	}
	wantParts := []string{
		"Original user request:\nuse /a and /b to do it",
		`<skill name="a">`,
		"expanded a",
		`<skill name="b">`,
		"expanded b",
	}
	for _, part := range wantParts {
		if !strings.Contains(result.Expanded, part) {
			t.Fatalf("Expanded missing %q:\n%s", part, result.Expanded)
		}
	}
}

func TestExpandSkillMentionsDuplicateSkillUsesInlineSemantics(t *testing.T) {
	registry := GetGlobalRegistry()
	registry.Clear()
	t.Cleanup(registry.Clear)

	input := "/a then /a again"
	if err := registry.RegisterCommand(testSkillCommand("a", func(args string) string {
		if args != input {
			t.Fatalf("args = %q, want full input for duplicate inline mentions", args)
		}
		return "expanded a"
	})); err != nil {
		t.Fatalf("register a: %v", err)
	}

	result := ExpandSkillMentions(input, "/tmp")
	if result == nil || !result.WasExpanded {
		t.Fatal("result was not expanded")
	}
	if !strings.Contains(result.Expanded, "Original user request:\n/a then /a again") {
		t.Fatalf("Expanded = %q, want inline expansion wrapper", result.Expanded)
	}
}

func TestExpandSkillMentionsUnknownAndPathDoNotExpand(t *testing.T) {
	registry := GetGlobalRegistry()
	registry.Clear()
	t.Cleanup(registry.Clear)

	if err := registry.RegisterCommand(testSkillCommand("known", func(args string) string {
		return "expanded"
	})); err != nil {
		t.Fatalf("register known: %v", err)
	}

	for _, input := range []string{
		"use /unknown please",
		"open https://example.test/known",
		"/Users/known/file",
		"./known/file",
	} {
		if result := ExpandSkillMentions(input, "/tmp"); result != nil {
			t.Fatalf("ExpandSkillMentions(%q) = %#v, want nil", input, result)
		}
	}
}

func testSkillCommand(name string, expand func(args string) string) *Command {
	return &Command{
		Prompt: &PromptCommand{
			CommandBase: CommandBase{
				Name: name,
			},
			GetPromptForCommand: func(args string, ctx *ToolUseContext) ([]ContentBlock, error) {
				return []ContentBlock{{Type: "text", Text: expand(args)}}, nil
			},
		},
	}
}
