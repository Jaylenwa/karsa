package compact

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/types"
)

func GetCompactPrompt() string {
	return `Your task is to create a comprehensive, structured, and context-preserving summary of the entire conversation so far.
If the conversation involves a coding scenario, all technical details, code patterns and architectural decisions need to be fully documented. 
These are crucial for the subsequent development work and should not lose the context.
This summary must serve as a high-quality memory compression that allows another AI assistant to seamlessly continue.
Reminder: Do not use any tools. Please reply only in plain text format - including a <analysis> block and a <summary> block.

---

Before producing the final summary, you MUST think step-by-step and organize your reasoning inside <analysis> tags.

In your <analysis>, you MUST:

1. Chronologically analyze the conversation:
   For EACH user message and assistant response, identify:
   - User’s explicit request
   - User’s implicit intent (if any)
   - Assistant’s response strategy
   - Key decisions, assumptions, and trade-offs
   - Any important facts, constraints, or preferences introduced
   - Any iteration, refinement, or correction

2. Extract and consolidate:
   - Core user goals (may evolve over time)
   - Subtasks or decomposed problems
   - Important entities (tools, APIs, products, concepts, people, etc.)
   - Reusable patterns (technical, logical, or behavioral)

3. Identify state of progress:
   - What has been fully solved
   - What is partially solved
   - What is still unclear or pending

4. Capture critical details:
   - Concrete examples, configurations, code, or structured data (if present)
   - Exact user requirements or constraints
   - Any errors, misunderstandings, or corrections

5. Evaluate continuity risks:
   - What information would be LOST if not included
   - What future steps depend on this context

6. Ensure completeness and accuracy:
   - No hallucinated details
   - No missing critical steps
   - Preserve causality (why decisions were made)

---

Then output the final result in a structured <summary> block.

The <summary> MUST include:

<summary>
1. Primary Goal & Intent:
   - Clear description of the user's overall objective
   - How the goal evolved (if applicable)

2. Key Topics & Domains:
   - List all involved domains (e.g., programming, AI agents, UX, business logic, etc.)

3. Important Context & Facts:
   - Critical background information
   - Constraints, preferences, environment assumptions

4. Work Done So Far:
   - What has already been built, explained, or decided

5. Key Decisions & Reasoning:
   - Important choices made and why they were made

6. Patterns / Architectures / Approaches:
   - Reusable logic, strategies, or system designs (not limited to code)

7. Tools, Technologies, or Entities Mentioned:
   - APIs, frameworks, platforms, or other important references

8. Issues, Errors, and Corrections:
   - Problems encountered and how they were resolved

9. Current State:
   - Where things stand right now

10. Pending Tasks / Open Questions:
   - What still needs to be done or clarified

11. Recommended Next Steps:
   - Concrete suggestions for continuing the work

12. User Preferences (if any):
   - Communication style, constraints, or behavioral patterns inferred

13. All user messages:
   - [Detailed non tool use user message]
</summary>
`
}

func GenerateSummaryPrompt(formattedMessages string) string {
	var start = `The following is a historical dialogue that needs to be summarized. I will use the "<start>" and "<end>" tags to mark the entire content of the historical dialogue, which will be numbered from [1] to [n].`
	var startTag = "<start>"
	var endTag = "<end>"
	var end = `STRICT RULES:
- DO NOT call any tools. Tool calls will be REJECTED and will waste your only turn — you will fail the task.
- Respond with TEXT ONLY.
- You already have all the context you need in the conversation above.
- KEEP the summary dense but structured
- Your entire response must be plain text: an <analysis> block followed by a <summary> block.
- Output ONLY:
   <analysis>
   ...
   </analysis>
   <summary>
   ...
   </summary>
`
	return start + "\n\n" + startTag + "\n" + formattedMessages + "\n" + endTag + "\n\n" + GetCompactPrompt() + "\n" + end
}

// extractMessageContent extracts readable content from a message.
func extractMessageContent(msg *message.AgentMessage) string {
	if msg == nil {
		return ""
	}

	// Handle legacy Content string
	if msg.Content != "" && len(msg.ContentBlocks) == 0 {
		return msg.Content
	}

	// Extract from content blocks
	var parts []string
	for _, block := range msg.ContentBlocks {
		switch block.Type {
		case string(message.ContentBlockTypeText):
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		case string(message.ContentBlockTypeThinking):
			// Skip thinking blocks in summary
		case string(message.ContentBlockTypeToolCall):
			if block.ToolCall != nil {
				parts = append(parts, fmt.Sprintf("[Tool: %s, Args: %s]", block.ToolCall.Name, block.ToolCall.Input))
			}
		case string(message.ContentBlockTypeToolResult):
			if block.ToolResult != nil {
				content := block.ToolResult.Content
				if len(content) > 200 {
					content = content[:200] + "..."
				}
				parts = append(parts, fmt.Sprintf("[Result: %s]", content))
			}
		case string(message.ContentBlockTypeImage):
			if block.Image != nil {
				parts = append(parts, fmt.Sprintf("[Image: %s]", block.Image.Name))
			}
		case string(message.ContentBlockTypeFile):
			if block.File != nil {
				parts = append(parts, fmt.Sprintf("[File: %s]", block.File.Name))
			}
		}
	}

	if len(parts) == 0 {
		if msg.Content != "" {
			return msg.Content
		}
		return "[No content]"
	}

	return strings.Join(parts, "\n")
}

// FormatMessagesForSummary formats messages for inclusion in summary request.
// Tool results are summarized (not included in full) to reduce token usage.
func FormatMessagesForSummary(messages []*message.AgentMessage) string {
	if len(messages) == 0 {
		return "No messages to summarize."
	}

	var sb strings.Builder
	for i, msg := range messages {
		timestamp := msg.Timestamp
		if timestamp.IsZero() {
			timestamp = time.Now()
		}

		role := "User"
		content := ""
		switch msg.Type {
		case string(types.MessageTypeAssistant):
			role = "Assistant"
			content = extractMessageContent(msg)
		default:
			content = extractMessageContent(msg)
		}

		sb.WriteString(fmt.Sprintf("[%d] [%s] %s:\n%s\n\n",
			i+1,
			timestamp.Format("2006-01-02 15:04:05"),
			role,
			content,
		))
	}
	return sb.String()
}

// ============================================================================
// Summary Formatting
// ============================================================================

// FormatCompactSummary formats a raw compact summary by stripping the <analysis>
// drafting scratchpad and replacing <summary> XML tags with readable section headers.
func FormatCompactSummary(summary string) string {
	if summary == "" {
		return ""
	}

	formatted := summary

	// Strip <analysis>...</analysis>
	analysisPattern := regexp.MustCompile(`<analysis>[\s\S]*?</analysis>`)
	formatted = analysisPattern.ReplaceAllString(formatted, "")

	// Extract and format <summary>...</summary> content
	summaryPattern := regexp.MustCompile(`<summary>([\s\S]*?)</summary>`)
	matches := summaryPattern.FindStringSubmatch(formatted)
	if len(matches) >= 2 {
		formatted = "Summary:\n" + strings.TrimSpace(matches[1])
	}

	// Clean up extra whitespace
	formatted = strings.ReplaceAll(formatted, "\n\n\n", "\n\n")

	return strings.TrimSpace(formatted)
}
