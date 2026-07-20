<div align="center">

<img src="./frontend/public/logo.png" alt="Karsa logo" width="96" height="96" />

# Karsa

**An open-source desktop AI agent for coding, automation, and phone-driven workflows.**

Karsa combines a Go/Wails desktop core, a React workspace, and a local Node.js
LLM sidecar into a permissioned AI teammate that can read code, edit files, run
commands, remember context, coordinate sub-agents, and keep working when you
step away.

English | [简体中文](./README.zh-CN.md)

![status](https://img.shields.io/badge/status-alpha-orange)
![version](https://img.shields.io/badge/version-0.0.1-informational)
![platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-blue)
[![license](https://img.shields.io/badge/license-MIT-green)](./LICENSE)

</div>

---

## What Karsa Does

Karsa is a local desktop app for developers who want a powerful coding agent
without losing visibility or control. It can inspect a project, make edits,
run shell commands, preview files, maintain long-term memory, launch sub-agents,
and connect to external tools through MCP. It also supports phone-driven input
and recurring automations, so the agent can be useful outside a single chat box.

The current app is alpha-quality but already covers a broad developer workflow:

- **Coding workspace**: chat, tool output, terminal, file tree, previews,
  Markdown, Mermaid, KaTeX, diffs, todos, and rewind.
- **Phone control**: pair an IM channel and send messages from your phone into
  the same desktop agent context.
- **Automation**: create scheduled or recurring tasks that run against a fixed
  chat/project context.
- **Long-term memory**: store reusable facts and preferences locally so future
  sessions can pick up more context.
- **Model freedom**: use many built-in providers or define custom
  OpenAI-compatible providers and custom models.
- **Skills and MCP**: extend the agent with file-based skills and external MCP
  servers.
- **Sub-agents**: delegate exploration, planning, and structured tasks to
  parallel agents with event logs and validated outputs.

> **Status:** Alpha (`v0.0.1`). Karsa is usable for real development, but it is
> still moving quickly. Expect rough edges and breaking changes.

## Highlights

| Area | What Karsa provides |
| --- | --- |
| Agent runtime | Streaming chat loop, tool orchestration, abort/rewind, context compaction, output budgets, plan mode, and sub-agent lifecycle management. |
| Tools | File read/write/edit, glob, grep, Bash, PowerShell, background commands, web search/fetch, image viewing, todos, memory, cron/automation, skills, MCP, and sub-agents. |
| Mobile control | A first-class phone-control chat that funnels paired IM messages into one desktop context. |
| Automation | Scheduled jobs that can keep using the same chat, project, model, and permission profile. |
| Models | OpenAI, Anthropic, Google/Vertex, Azure, Bedrock, Groq, Mistral, Cohere, Perplexity, xAI, OpenRouter, DeepInfra, Cerebras, Together AI, Vercel Gateway, Venice, GitLab AI, and custom providers. |
| Safety | Permission modes, allow/deny/ask rules, workspace path guard, read-deny filtering, plan approvals, and append-only audit logs. |
| Extensibility | `SKILL.md` skills, `AGENT.md` custom agents, MCP servers over stdio/HTTP/SSE, custom providers, and custom model entries. |
| UI | Multilingual desktop workspace with chat, terminal, files, model settings, automation, channels, skills, MCP, and swarm/sub-agent views. |

## Core Workflows

### 1. Code With a Local Agent

Open a project, choose a model, and ask Karsa to investigate, edit, test, or
explain. Tool calls are streamed into the conversation, edits are tracked, and
you can rewind selected changes when a turn goes the wrong way.

### 2. Hand Off From Your Phone

Karsa can connect chat platforms as an input channel. Once paired, messages from
your phone enter the dedicated **Mobile Control** conversation, sharing the same
desktop context and queueing safely while the agent is busy.

![Mobile control](./material/mobile_control.png)

### 3. Automate Repeated Work

Use Automation to create recurring runs for project checks, summaries, reminders,
or maintenance tasks. Each run can continue writing to a fixed task chat so the
history stays inspectable.

![Automation](./material/automation.png)

### 4. Extend the Agent

Skills are local workflow packages. MCP servers expose external tools and
resources. Custom agents let you define specialized sub-agents with their own
tools, model preferences, permissions, max turns, and optional output schemas.

![MCP settings](./material/mcp.png)

## Architecture

Karsa is a [Wails](https://wails.io) application: Go exposes native bindings to a
React/TypeScript frontend, while a local Node.js sidecar handles provider
streaming through the Vercel AI SDK and a model catalog.

```text
┌──────────────────────────────────────────────────────────┐
│ Frontend: React 19 + TypeScript + Tailwind + Wails JS     │
│ chat · terminal · files · settings · automation · channels│
└───────────────────────▲──────────────────────────────────┘
                        │ Wails bindings / events
┌───────────────────────┴──────────────────────────────────┐
│ Go core: internal/*                                       │
│ agent engine · tools · permissions · MCP · memory · state │
│ audit · file history · terminal · file watchers           │
└───────────────────────▲──────────────────────────────────┘
                        │ local HTTP / NDJSON streaming
┌───────────────────────┴──────────────────────────────────┐
│ LLM sidecar: sidecar/llm-runtime                          │
│ provider resolution · model catalog · streaming adapters   │
└──────────────────────────────────────────────────────────┘
```

## Getting Started

### Prerequisites

- **Go 1.25+**
- **Node.js 18+** for development. Packaged releases bundle Node for the sidecar.
- **Wails CLI v2.10+**

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.10.1
```

Platform build requirements:

- macOS: Xcode Command Line Tools.
- Windows: WebView2, NSIS, PowerShell, and a native Windows host.
- Linux: GTK/WebKit development packages such as `libgtk-3-dev` and
  `libwebkit2gtk-4.1-dev`.

### Run From Source

```bash
git clone https://github.com/Jaylenwa/karsa.git
cd karsa
make install
make dev
```

`make install` installs frontend and sidecar npm dependencies. `make dev` runs
`wails dev` with hot reload.

### Configure a Model

1. Open **Settings**.
2. Choose a provider and add an API key, or add a custom OpenAI-compatible
   provider.
3. Pick the active model from the model selector.

Karsa stores configuration locally:

| Path | Purpose |
| --- | --- |
| `~/.karsa/config.json` | App settings such as language, permission mode, output tokens, and memory options. |
| `~/.karsa/models.json` | Provider credentials, active model reference, custom providers, and custom models. |
| `~/.karsa/cache/models.dev.json` | Cached model catalog fetched by the sidecar. |
| `~/.karsa/projects/<project-key>/` | Per-project sessions, transcripts, memory, and working state. |
| `~/.karsa/audit/events.jsonl` | Append-only audit log for permission and tool events. |

Set `KARSA_CONFIG_DIR` and/or `KARSA_DATA_DIR` to override these locations.

## Common Commands

```bash
make install                 # install frontend and sidecar dependencies
make dev                     # run the Wails dev app
make build                   # build a macOS .app bundle
make dmg                     # build a styled macOS .dmg
make dmg-ci                  # build a headless-safe macOS .dmg
make build-windows           # dispatch to scripts/build-windows.ps1 on Windows
make build-linux             # dispatch to scripts/build-linux.sh on Linux
make clean                   # remove build artifacts

go test ./...                # run Go tests
npm run build --prefix frontend
npm test --prefix sidecar/llm-runtime
```

For self-contained release packages, use the platform scripts directly:

```bash
scripts/build-macos.sh arm64     # or amd64, on macOS
scripts/build-linux.sh amd64     # or arm64, on Linux
pwsh scripts/build-windows.ps1   # on Windows
```

Native packages must be built on their target OS because the webview layer is not
cross-compiled reliably.

### Opening the macOS Build

The current community macOS builds do not have an Apple Developer ID or Apple
notarization. The build process applies and verifies a complete **ad-hoc
signature**, so the application bundle and its resources are sealed correctly,
but Gatekeeper cannot identify the publisher. This is not equivalent to an
Apple-notarized release.

After dragging `Karsa.app` to `/Applications`, try these steps in order:

1. Control-click `Karsa.app`, choose **Open**, then confirm **Open**. If macOS
   blocks it, open **System Settings → Privacy & Security** and choose
   **Open Anyway** for Karsa.
2. If macOS still reports that the app is damaged, and you downloaded it from
   the official Karsa release page and trust that download, remove only its
   quarantine attribute and open it again:

   ```bash
   xattr -dr com.apple.quarantine /Applications/Karsa.app
   open /Applications/Karsa.app
   ```

Removing quarantine bypasses Gatekeeper's first-download check; it does not add
a trusted signature or verify who published the file. Do not run this command
on an app obtained from an untrusted source.

For local builds, `make build`, `make dmg`, `make dmg-ci`, and
`scripts/build-macos.sh` sign the completed bundle after all resources are
copied. The default is ad-hoc signing. A Developer ID certificate can be used
later without changing the build scripts:

```bash
MACOS_SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" \
  scripts/build-macos.sh arm64
```

Developer ID builds must still be submitted to Apple's notarization service
before public distribution.

## Project Layout

```text
karsa/
├── main.go                         # Wails entry point
├── internal/                        # Go application core
│   ├── agent/                       # agent engine, plan mode, sub-agents
│   ├── app/                         # Wails-bound app API
│   ├── audit/                       # append-only audit logger
│   ├── automation/                  # scheduled task service
│   ├── channels/                    # phone/IM channel integrations
│   ├── compact/                     # context compaction
│   ├── filehistory/                 # edit history and backups
│   ├── filewatch/                   # tree and preview watchers
│   ├── llm/                         # model catalog and sidecar client
│   ├── mcp/                         # MCP client/runtime
│   ├── memory/                      # long-term memory
│   ├── permission/                  # allow/deny/ask rule matching
│   ├── skills/                      # skill loader, registry, bundled skills
│   ├── state/                       # projects, sessions, transcripts
│   ├── terminal/                    # PTY terminal integration
│   └── tools/                       # built-in tool implementations
├── frontend/                        # React UI and Wails bindings
├── sidecar/llm-runtime/             # Node.js LLM runtime
├── material/                        # product screenshots
├── scripts/                         # platform packaging scripts
├── build/                           # icons and packaging metadata
└── Makefile
```

## Extending Karsa

### Skills

Skills are file-based prompt/workflow packages. Karsa loads `skill-name/SKILL.md`
from bundled, managed, user, shared, and project skill directories. Bundled
skills include code review, GitHub, memory, skill creation, skill installation,
and web search workflows.

### Custom Agents

Custom sub-agents live in `AGENT.md` files under user or project agent
directories. Frontmatter can define tools, model, permissions, max turns, and
behavior. An optional `output_schema.json` enables structured-output validation.

### MCP

Karsa includes a Model Context Protocol client for stdio, HTTP, and SSE servers.
MCP tools, resources, prompts, and OAuth flows are exposed to the agent through
built-in tools and the settings/API layer.

## Safety Model

Karsa is designed to make agent actions inspectable and interruptible:

- **Permission modes** control how aggressively tools run:
  - `default`: ask before risky or untrusted actions.
  - `auto`: allow safe/approved actions and ask when needed.
  - `fullAccess`: run with minimal prompting.
- **Rules** can always allow, deny, or ask for matching tool calls.
- **Path guards** resolve and validate paths so writes stay inside declared
  workspace directories.
- **Search tools** honor read-deny rules by filtering ignored paths.
- **Audit logs** record permission decisions and tool execution previews.
- **Plan mode** lets the agent produce a read-only implementation plan for
  approval before edits begin.

## Contributing

Issues and pull requests are welcome. Because Karsa is still young, please open
an issue before large architecture changes.

Before submitting a PR, run the relevant checks:

```bash
gofmt -s -w .
go test ./...
npm run build --prefix frontend
npm test --prefix sidecar/llm-runtime
```

For UI changes, also run `make dev` and verify the affected flow in the desktop
app.

## License

[MIT](./LICENSE) © 2026 Jaylen Wang
