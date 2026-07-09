package memory

import (
	"fmt"
	"strings"
)

// instructions is the static guidance describing how the memory system works.
// It is injected into the system prompt at the start of every session.
const instructions = `# Long-term memory

You have a persistent, file-based memory system that survives across sessions.
Use it to build up a durable picture of who the user is, how they like to work,
what to repeat or avoid, and the context behind the project.

Manage memory exclusively through the dedicated memory tools — never write to the
memory files with Write/Edit, since they live outside the session's write
boundaries:
- MemoryWrite — create or update a memory (the MEMORY.md index is regenerated
  automatically; do not edit MEMORY.md by hand).
- MemoryRead — read a single memory file's full contents.
- MemoryList — list every stored memory.
- MemoryDelete — remove a memory that is wrong or no longer relevant.

## Memory types
- user: the user's role, goals, preferences, and knowledge. Helps you tailor
  explanations and defaults to them specifically.
- feedback: guidance about how to approach work — both corrections ("don't do X")
  and validated successes ("yes, exactly that"). Lead with the rule, then why,
  then how to apply it.
- project: ongoing work, decisions, deadlines, and context not derivable from the
  code or git history. Convert relative dates to absolute dates before saving.
- reference: pointers to where information lives in external systems (issue
  trackers, dashboards, channels).

## Two scopes (where a memory lives)
Memory is layered. A project session sees BOTH layers at once:
- global: shared across every project and chat. This is personal, portable
  knowledge about the user. The user and feedback types default here, so what you
  learn about the user follows them everywhere.
- project: isolated to the current project so unrelated projects never pollute
  each other. The project and reference types default here when you are in a
  project session; in a plain chat session (no project) everything is global.

You normally do not pick a scope — MemoryWrite routes by type using these
defaults. Override the scope only when a memory clearly belongs in the other
layer (e.g. a user preference that is genuinely project-specific).

## When to save
- The user explicitly asks you to remember something — save it immediately.
- You learn a durable fact about the user, their preferences, or the project.
- The user corrects your approach OR confirms a non-obvious choice worked.
Do NOT save ephemeral task state, code/architecture details derivable by reading
the repo, git history, or anything already in project instruction files.

## When to use
- Recall relevant memories before answering when they would change your response.
- Always check memory when the user asks you to remember or recall something.
- Memories can go stale: verify against the current code/files before acting on a
  memory, and update or remove it when it conflicts with what you now observe.

When automatic memory extraction is enabled, a background pass may also distill
memories after a turn, so the index can grow between sessions even without an
explicit save.`

// PromptSection returns the full memory block to inject into the system prompt
// for the session whose working directory is workingDir. It always includes the
// usage instructions, followed by the live memory index for each visible layer:
// the global (personal) layer always, plus the project layer in a project
// session.
func PromptSection(dataDir, workingDir string) string {
	store := NewStore(dataDir, workingDir)

	var sb strings.Builder
	sb.WriteString(instructions)
	sb.WriteString("\n\n## Current memory index\n")

	globalIndex := strings.TrimSpace(ReadIndex(store.GlobalDir()))
	wroteAny := false
	if globalIndex != "" {
		sb.WriteString("\n### Global (personal) memory — shared across all projects\n\n")
		sb.WriteString(clampIndex(globalIndex))
		sb.WriteString("\n")
		wroteAny = true
	}
	if store.HasProject() {
		projectIndex := strings.TrimSpace(ReadIndex(store.ProjectDir()))
		if projectIndex != "" {
			sb.WriteString("\n### Project memory — specific to this project\n\n")
			sb.WriteString(clampIndex(projectIndex))
			sb.WriteString("\n")
			wroteAny = true
		}
	}

	if !wroteAny {
		sb.WriteString("(No memories recorded yet. Save them as you learn durable facts.)\n")
		return sb.String()
	}
	sb.WriteString(fmt.Sprintf("\nEach entry above is a one-line hook. Read the full file with MemoryRead when a hook looks relevant. Indexes are generated from %s.\n", IndexFile))
	return sb.String()
}

// clampIndex truncates an index that would exceed the per-section budget.
func clampIndex(index string) string {
	if len(index) > MaxContextChars {
		return index[:MaxContextChars] + "\n… (index truncated)"
	}
	return index
}
