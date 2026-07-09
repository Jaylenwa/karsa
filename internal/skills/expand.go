package skills

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ExpansionResult contains the result of a skill expansion
type ExpansionResult struct {
	Expanded    string // Expanded content to send to LLM
	Original    string // Original user input (for history display)
	WasExpanded bool   // Whether expansion actually occurred
}

// SkillMention is an independent /skill token found in user input.
type SkillMention struct {
	Name  string
	Token string
	Start int
	End   int
}

// ParseSkillMentions scans input for independent /skill mentions.
// A mention starts at the beginning of input or after whitespace, and the skill
// name may contain ASCII letters, numbers, "_", ":", or "-".
func ParseSkillMentions(input string) []SkillMention {
	mentions := make([]SkillMention, 0)
	for i := 0; i < len(input); i++ {
		if input[i] != '/' {
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(input[:i])
			if !unicode.IsSpace(prev) {
				continue
			}
		}

		j := i + 1
		for j < len(input) && isSkillNameChar(input[j]) {
			j++
		}
		if j == i+1 {
			continue
		}
		// Treat path-like values such as /Users/foo as filesystem paths, not
		// skill mentions. URL/path cases that do not have whitespace before "/"
		// are already excluded by the prefix rule above.
		if j < len(input) && input[j] == '/' {
			continue
		}
		name := input[i+1 : j]
		mentions = append(mentions, SkillMention{
			Name:  name,
			Token: input[i:j],
			Start: i,
			End:   j,
		})
	}
	return mentions
}

func isSkillNameChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z') ||
		(ch >= '0' && ch <= '9') ||
		ch == '_' ||
		ch == ':' ||
		ch == '-'
}

// ExpandSkillMentions checks for /skill mentions anywhere in the input and
// expands them using the skills registry. If no known skill is found,
// returns nil (caller should use original input).
func ExpandSkillMentions(input string, workingDir string) *ExpansionResult {
	mentions := ParseSkillMentions(input)
	if len(mentions) == 0 {
		return nil
	}

	type invocation struct {
		mention SkillMention
		cmd     *Command
		name    string
	}
	invocations := make([]invocation, 0, len(mentions))
	seen := make(map[*Command]bool)
	registry := GetGlobalRegistry()
	for _, mention := range mentions {
		cmd, ok := registry.Get(mention.Name)
		if !ok || cmd == nil || cmd.Prompt == nil || cmd.Prompt.GetPromptForCommand == nil {
			continue
		}
		if seen[cmd] {
			continue
		}
		name := mention.Name
		if cmd.Prompt.CommandBase.Name != "" {
			name = cmd.Prompt.CommandBase.Name
		}
		if registry.IsDisabled(name) {
			continue
		}
		seen[cmd] = true
		invocations = append(invocations, invocation{
			mention: mention,
			cmd:     cmd,
			name:    name,
		})
	}
	if len(invocations) == 0 {
		return nil
	}

	legacySingleCommand := len(mentions) == 1 && len(invocations) == 1 && invocations[0].mention.Start == 0

	var expandedBlocks []struct {
		name string
		text string
	}
	for _, inv := range invocations {
		args := input
		if legacySingleCommand {
			args = strings.TrimSpace(input[inv.mention.End:])
		}
		text := expandCommand(inv.cmd, args, workingDir)
		if text == "" {
			continue
		}
		expandedBlocks = append(expandedBlocks, struct {
			name string
			text string
		}{name: inv.name, text: text})
	}
	if len(expandedBlocks) == 0 {
		return nil
	}

	if legacySingleCommand {
		return &ExpansionResult{
			Expanded:    expandedBlocks[0].text,
			Original:    input,
			WasExpanded: true,
		}
	}

	var sb strings.Builder
	sb.WriteString("Original user request:\n")
	sb.WriteString(input)
	sb.WriteString("\n\nUser explicitly invoked these skills:\n")
	for _, block := range expandedBlocks {
		sb.WriteString("\n<skill name=\"")
		sb.WriteString(block.name)
		sb.WriteString("\">\n")
		sb.WriteString(block.text)
		sb.WriteString("\n</skill>\n")
	}

	return &ExpansionResult{
		Expanded:    strings.TrimSpace(sb.String()),
		Original:    input,
		WasExpanded: true,
	}
}

func expandCommand(cmd *Command, args string, workingDir string) string {
	ctx := &ToolUseContext{
		CWD:       workingDir,
		ToolUseID: uuid.New().String(),
	}

	contentBlocks, err := cmd.Prompt.GetPromptForCommand(args, ctx)
	if err != nil || len(contentBlocks) == 0 {
		return ""
	}

	var sb strings.Builder
	for _, block := range contentBlocks {
		if block.Type == "text" && block.Text != "" {
			sb.WriteString(block.Text)
			sb.WriteString("\n")
		}
	}

	return strings.TrimSpace(sb.String())
}
