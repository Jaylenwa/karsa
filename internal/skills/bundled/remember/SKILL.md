---
name: remember
description: Review the current conversation and save durable facts to long-term memory. Use when the user says "remember this", "save that for next time", or wants you to capture preferences, project context, or feedback that should persist across sessions.
version: 1.0
---

# Remember

The user has asked you to capture something to long-term memory so it persists
across future sessions. Work through the steps below.

## Steps

1. Look at the recent conversation (and the user's argument to this command, if
   any) and identify what is worth remembering. Good candidates:
   - **user**: the user's role, goals, preferences, or knowledge.
   - **feedback**: how they want you to work — corrections, or non-obvious
     choices they confirmed. Lead with the rule, then a "Why:" line, then a
     "How to apply:" line.
   - **project**: ongoing work, decisions, deadlines, or context not derivable
     from the code or git history. Convert relative dates to absolute dates.
   - **reference**: pointers to where information lives in external systems.

2. Skip anything that is ephemeral task state, or derivable by reading the repo
   or git history. If the user explicitly asked you to save such a thing, ask
   what was *surprising* or *non-obvious* about it and save only that.

3. Before creating a new memory, call `MemoryList` (and `MemoryRead` when a hook
   looks related) to check whether an existing memory should be updated instead
   of duplicated.

4. Save each item with `MemoryWrite`, choosing a stable `filename`, a specific
   one-line `description`, the right `type`, and well-structured `content`.
   Memory is layered into two scopes and `MemoryWrite` routes by type
   automatically: **user**/**feedback** go to the shared global (personal) store
   that follows the user across all projects, while **project**/**reference** go
   to this project's isolated store. Only pass an explicit `scope` to override
   that default when an item clearly belongs in the other layer.

5. Briefly confirm to the user what you saved (filename + one-line summary). If
   you decided something was not worth saving, say so and why.

If the user's request was to *forget* something instead, use `MemoryList` to find
the relevant memory and `MemoryDelete` to remove it.
