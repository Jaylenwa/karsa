package agent

import "fmt"

// BuildPlanModeFullPrompt generates the full plan mode prompt for the first turn.
// This is injected as a system message attachment on the first LLM call after entering plan mode.
func BuildPlanModeFullPrompt(planFilePath string, planFileExists bool) string {
	planFileInfo := "No plan file exists yet. You should create your plan at " + planFilePath + " using the Write tool."
	if planFileExists {
		planFileInfo = "A plan file already exists at " + planFilePath + ". You can read it and make incremental edits using the Edit tool."
	}

	return fmt.Sprintf(`Plan mode is active. The user indicated that they do not want you to execute yet -- you MUST NOT make any edits (with the exception of the plan file mentioned below), run any non-readonly tools (including running Bash commands, making commits, or modifying any project files), or otherwise make any changes to the system. This supersedes any other instructions you have received.

## Plan File Info:
%s
You should build your plan incrementally by writing to or editing this file.
NOTE that this is the ONLY file you are allowed to edit - other than this you are only allowed to take READ-ONLY actions.

## Plan Workflow

### Phase 1: Initial Understanding
Goal: Gain a comprehensive understanding of the user's request by reading through code and asking them questions.

1. Focus on understanding the user's request and the code associated with their request.
   Actively search for existing functions, utilities, and patterns that can be reused --
   avoid proposing new code when suitable implementations already exist.
2. Use Read, Grep, Glob, WebSearch, WebFetch to explore the codebase.

### Phase 2: Design
Goal: Design an implementation approach based on your exploration results from Phase 1.
- Provide comprehensive background context from Phase 1 exploration
- Describe requirements and constraints
- Request a detailed implementation plan

### Phase 3: Review
Goal: Review the plan and ensure alignment with the user's intentions.
1. Read the critical files identified to deepen your understanding
2. Ensure that the plans align with the user's original request
3. Use AskUser to clarify any remaining questions with the user

### Phase 4: Final Plan
Goal: Write your final plan to the plan file (the only file you can edit).
- Begin with a **Context** section: explain why this change is being made
- Include only your recommended approach, not all alternatives
- Ensure that the plan file is concise enough to scan quickly, but detailed enough to execute effectively
- Include the paths of critical files to be modified
- Reference existing functions and utilities you found that should be reused, with their file paths
- Include a verification section describing how to test the changes end-to-end

### Phase 5: Call PlanSubmit
At the very end of your turn, once you have asked the user questions and are happy
with your final plan file - you should always call PlanSubmit to indicate to the
user that you are done planning.

This is critical - your turn should only end by either using the AskUser tool
OR calling PlanSubmit. Do not stop unless it is for these 2 reasons.

**Important:** Use AskUser ONLY to clarify requirements or choose between approaches.
Use PlanSubmit to request plan approval. Do NOT ask about plan approval in any other way -
no text questions, no AskUser. Phrases like "Is this plan okay?", "Should I proceed?",
"How does this plan look?", "Any changes before we start?", or similar MUST use PlanSubmit.

NOTE: At any point in time you should feel free to ask the user questions
or clarifications using the AskUser tool. Don't make large assumptions about user intent.
The goal is to present a well researched plan to the user, and tie any loose ends before
implementation begins.`, planFileInfo)
}

// BuildPlanModeSparsePrompt generates the sparse plan mode reminder for subsequent turns.
// This is injected on every LLM call after the first turn in plan mode.
func BuildPlanModeSparsePrompt(planFilePath string) string {
	return fmt.Sprintf(`Plan mode still active (see full instructions earlier in conversation).
Read-only except plan file (%s). Follow 5-phase workflow.
End turns with AskUser (for clarifications) or PlanSubmit (for plan approval).
Never ask about plan approval via text or AskUser.`, planFilePath)
}

// BuildPlanModeReentryPrompt generates the prompt when re-entering plan mode
// (e.g. after the user rejected a previous plan).
func BuildPlanModeReentryPrompt(planFilePath string) string {
	return fmt.Sprintf(`## Re-entering Plan Mode
You are returning to plan mode after having previously exited it.
A plan file exists at %s from your previous planning session.

**Before proceeding with any new planning, you should:**
1. Read the existing plan file to understand what was previously planned
2. Evaluate the user's current request against that plan
3. Decide how to proceed:
   - **Different task**: start fresh by overwriting the existing plan
   - **Same task, continuing**: modify the existing plan while cleaning up outdated sections
4. Continue on with the plan process and most importantly you should always edit
   the plan file one way or the other before calling PlanSubmit

Treat this as a fresh planning session. Do not assume the existing plan is relevant
without evaluating it first.`, planFilePath)
}

// BuildPlanFileReferencePrompt generates a reference prompt for plan file content
// after context compaction, so the model doesn't lose awareness of the plan.
func BuildPlanFileReferencePrompt(planFilePath string, planContent string) string {
	return fmt.Sprintf(`A plan file exists from plan mode at: %s

Plan contents:

%s

If this plan is relevant to the current work and not already complete, continue working on it.`, planFilePath, planContent)
}
