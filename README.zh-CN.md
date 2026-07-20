<div align="center">

<img src="./frontend/public/logo.png" alt="Karsa logo" width="96" height="96" />

# Karsa

**开源、跨平台的桌面 AI 编程智能体。**

Karsa 将 Go/Wails 桌面内核、React 工作区界面和本地 Node.js LLM sidecar
组合在一起，提供一个有权限边界、可检查、可扩展的 AI 工作伙伴。它可以读代码、
改文件、跑命令、记住长期上下文、协调子智能体，也可以通过手机和自动化继续工作。

[English](./README.md) | 简体中文

![status](https://img.shields.io/badge/status-alpha-orange)
![version](https://img.shields.io/badge/version-0.0.1-informational)
![platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-blue)
[![license](https://img.shields.io/badge/license-MIT-green)](./LICENSE)

</div>

---

## Karsa 是什么

Karsa 是一个本地桌面应用，面向希望拥有强大 AI 编程智能体、但又不想失去可见性
和控制权的开发者。它可以检查项目、编辑文件、执行 shell 命令、预览文件、
维护长期记忆、启动子智能体，并通过 MCP 连接外部工具。它也支持手机输入和
周期性自动化，让智能体不只停留在一个聊天框里。

目前 Karsa 仍是 alpha 阶段，但已经覆盖了完整的开发者工作流：

- **编程工作区**：对话、工具输出、终端、文件树、预览、Markdown、Mermaid、
  KaTeX、diff、待办和 rewind。
- **手机操控**：连接 IM 渠道后，可以从手机给桌面智能体发送消息，进入同一个上下文。
- **自动化**：创建定时或周期任务，在固定会话 / 项目上下文中持续执行。
- **长期记忆**：把常用事实、偏好和项目经验保存在本地，未来会话可继续使用。
- **模型自由**：支持大量内置供应商，也支持自定义 OpenAI-compatible 供应商和模型。
- **Skills 与 MCP**：通过文件式 Skills 扩展工作流，通过 MCP 接入外部工具。
- **子智能体**：把探索、规划和结构化任务交给并行智能体处理，保留事件日志和校验结果。

> **状态：** Alpha（`v0.0.1`）。Karsa 已经可以用于真实开发，但仍在快速迭代中，
> 可能有粗糙边缘和破坏性变更。

## 亮点功能

| 领域 | Karsa 提供什么 |
| --- | --- |
| 智能体运行时 | 流式对话循环、工具编排、中止 / 回退、上下文压缩、输出预算、计划模式、子智能体生命周期管理。 |
| 内置工具 | 文件读写编辑、glob、grep、Bash、PowerShell、后台命令、Web 搜索 / 抓取、图片查看、待办、记忆、cron / 自动化、Skills、MCP、子智能体。 |
| 手机操控 | 独立的手机操控会话，把配对 IM 消息汇入同一个桌面上下文。 |
| 自动化 | 定时任务可复用同一个会话、项目、模型和权限配置。 |
| 模型供应商 | OpenAI、Anthropic、Google/Vertex、Azure、Bedrock、Groq、Mistral、Cohere、Perplexity、xAI、OpenRouter、DeepInfra、Cerebras、Together AI、Vercel Gateway、Venice、GitLab AI，以及自定义供应商。 |
| 安全 | 权限模式、allow/deny/ask 规则、工作区路径守卫、read-deny 搜索过滤、计划审批、追加式审计日志。 |
| 可扩展性 | `SKILL.md` Skills、`AGENT.md` 自定义智能体、stdio/HTTP/SSE MCP 服务器、自定义供应商、自定义模型。 |
| 界面 | 多语言桌面工作区，包含对话、终端、文件、模型设置、自动化、渠道、Skills、MCP、蜂群 / 子智能体视图。 |

## 核心工作流

### 1. 和本地智能体一起写代码

打开项目，选择模型，然后让 Karsa 调研、编辑、测试或解释。工具调用会流式显示在
对话中，文件修改会被记录；如果某一轮结果不理想，可以 rewind 对应变更。

### 2. 从手机交接任务

Karsa 可以把聊天平台作为输入渠道。完成配对后，手机消息会进入专用的
**手机操控**会话，共享桌面端上下文；如果智能体正在回复，消息也会安全排队。

![手机操控](./material/mobile_control.png)

### 3. 自动化重复工作

用 Automation 创建周期性任务，例如项目检查、日报摘要、提醒或维护任务。每次运行
都可以继续写入固定任务会话，方便回看和追踪。

![自动化](./material/automation.png)

### 4. 扩展智能体能力

Skills 是本地工作流包。MCP 服务器可以暴露外部工具和资源。自定义智能体则可以定义
自己的工具、模型偏好、权限、最大轮次和可选输出 schema。

![MCP 设置](./material/mcp.png)

## 架构

Karsa 是一个 [Wails](https://wails.io) 应用：Go 通过原生绑定连接
React/TypeScript 前端，本地 Node.js sidecar 通过 Vercel AI SDK 和模型目录处理
各类 LLM 供应商的流式调用。

```text
┌──────────────────────────────────────────────────────────┐
│ 前端：React 19 + TypeScript + Tailwind + Wails JS         │
│ 对话 · 终端 · 文件 · 设置 · 自动化 · 渠道                 │
└───────────────────────▲──────────────────────────────────┘
                        │ Wails bindings / events
┌───────────────────────┴──────────────────────────────────┐
│ Go 内核：internal/*                                       │
│ 智能体引擎 · 工具 · 权限 · MCP · 记忆 · 状态              │
│ 审计 · 文件历史 · 终端 · 文件监听                         │
└───────────────────────▲──────────────────────────────────┘
                        │ local HTTP / NDJSON streaming
┌───────────────────────┴──────────────────────────────────┐
│ LLM sidecar：sidecar/llm-runtime                          │
│ 供应商解析 · 模型目录 · 流式 adapter                      │
└──────────────────────────────────────────────────────────┘
```

## 快速开始

### 环境要求

- **Go 1.25+**
- **Node.js 18+**，开发时需要；打包后的发行版会为 sidecar 内置 Node。
- **Wails CLI v2.10+**

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.10.1
```

各平台构建依赖：

- macOS：Xcode Command Line Tools。
- Windows：WebView2、NSIS、PowerShell，以及原生 Windows 构建环境。
- Linux：GTK/WebKit 开发包，例如 `libgtk-3-dev` 和 `libwebkit2gtk-4.1-dev`。

### 从源码运行

```bash
git clone https://github.com/Jaylenwa/karsa.git
cd karsa
make install
make dev
```

`make install` 会安装前端和 sidecar 的 npm 依赖；`make dev` 会以热重载方式运行
`wails dev`。

### 配置模型

1. 打开 **Settings**。
2. 选择一个供应商并填写 API Key，或添加自定义 OpenAI-compatible 供应商。
3. 在模型选择器中选择当前模型。

Karsa 的配置保存在本地：

| 路径 | 用途 |
| --- | --- |
| `~/.karsa/config.json` | 应用设置，例如语言、权限模式、输出 token、记忆选项。 |
| `~/.karsa/models.json` | 供应商凭据、当前模型引用、自定义供应商、自定义模型。 |
| `~/.karsa/cache/models.dev.json` | sidecar 缓存的模型目录。 |
| `~/.karsa/projects/<project-key>/` | 按项目隔离的会话、对话记录、记忆和工作状态。 |
| `~/.karsa/audit/events.jsonl` | 追加式审计日志，记录权限和工具事件。 |

可以通过 `KARSA_CONFIG_DIR` 和 / 或 `KARSA_DATA_DIR` 覆盖这些位置。

## 常用命令

```bash
make install                 # 安装前端和 sidecar 依赖
make dev                     # 运行 Wails 开发应用
make build                   # 构建 macOS .app
make dmg                     # 构建带样式的 macOS .dmg
make dmg-ci                  # 构建适合 CI/headless 的 macOS .dmg
make build-windows           # 在 Windows 上调用 scripts/build-windows.ps1
make build-linux             # 在 Linux 上调用 scripts/build-linux.sh
make clean                   # 清理构建产物

go test ./...                # 运行 Go 测试
npm run build --prefix frontend
npm test --prefix sidecar/llm-runtime
```

如果要构建自包含发行包，可以直接使用平台脚本：

```bash
scripts/build-macos.sh arm64     # 或 amd64，在 macOS 上运行
scripts/build-linux.sh amd64     # 或 arm64，在 Linux 上运行
pwsh scripts/build-windows.ps1   # 在 Windows 上运行
```

原生安装包需要在目标平台构建，因为 webview 层很难可靠交叉编译。

### 打开 macOS 版本

目前社区版 macOS 构建没有 Apple Developer ID，也没有经过 Apple 公证。构建流程会
对完整 App Bundle 执行并校验 **ad-hoc 签名**，因此应用及其资源具有完整的签名封装，
但 Gatekeeper 无法识别发布者。这不等同于经过 Apple 公证的正式发行版。

把 `Karsa.app` 拖入 `/Applications` 后，请按顺序尝试：

1. 按住 Control 点击 `Karsa.app`，选择**打开**，然后再次确认。如果仍被拦截，进入
   **系统设置 → 隐私与安全性**，在 Karsa 的提示处选择**仍要打开**。
2. 如果 macOS 仍提示应用“已损坏”，并且你确认它来自 Karsa 官方 Release 页面且信任
   该下载，可只移除 Karsa 的隔离属性，然后再次打开：

   ```bash
   xattr -dr com.apple.quarantine /Applications/Karsa.app
   open /Applications/Karsa.app
   ```

移除隔离属性只会绕过 Gatekeeper 对下载文件的首次检查；它不会添加可信签名，也不能
证明文件的发布者身份。请勿对来源不可信的应用执行此命令。

本地执行 `make build`、`make dmg`、`make dmg-ci` 或
`scripts/build-macos.sh` 时，会在所有资源复制完成后对整个 App Bundle 签名，默认使用
ad-hoc 签名。以后取得 Developer ID 证书后，无需修改构建脚本，只需设置：

```bash
MACOS_SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" \
  scripts/build-macos.sh arm64
```

使用 Developer ID 构建后，公开分发前仍需提交 Apple 公证。

## 项目结构

```text
karsa/
├── main.go                         # Wails 入口
├── internal/                        # Go 应用内核
│   ├── agent/                       # 智能体引擎、计划模式、子智能体
│   ├── app/                         # 绑定给 Wails 前端的应用 API
│   ├── audit/                       # 追加式审计日志
│   ├── automation/                  # 定时任务服务
│   ├── channels/                    # 手机 / IM 渠道集成
│   ├── compact/                     # 上下文压缩
│   ├── filehistory/                 # 编辑历史与备份
│   ├── filewatch/                   # 文件树与预览监听
│   ├── llm/                         # 模型目录与 sidecar 客户端
│   ├── mcp/                         # MCP 客户端 / 运行时
│   ├── memory/                      # 长期记忆
│   ├── permission/                  # allow/deny/ask 规则匹配
│   ├── skills/                      # Skill 加载器、注册表、内置 Skills
│   ├── state/                       # 项目、会话、对话记录
│   ├── terminal/                    # PTY 终端集成
│   └── tools/                       # 内置工具实现
├── frontend/                        # React 界面与 Wails bindings
├── sidecar/llm-runtime/             # Node.js LLM 运行时
├── material/                        # 产品截图
├── scripts/                         # 平台打包脚本
├── build/                           # 图标与打包元数据
└── Makefile
```

## 扩展 Karsa

### Skills

Skills 是基于文件的提示词 / 工作流包。Karsa 会从内置、托管、用户、共享和项目目录
加载 `skill-name/SKILL.md`。内置 Skills 包括 code review、GitHub、记忆、
skill 创建、skill 安装和 Web 搜索等工作流。

### 自定义智能体

自定义子智能体写在用户或项目目录的 `AGENT.md` 中。frontmatter 可定义工具、模型、
权限、最大轮次和行为。可选的 `output_schema.json` 会启用结构化输出校验。

### MCP

Karsa 内置 Model Context Protocol 客户端，支持 stdio、HTTP 和 SSE 服务器。
MCP 工具、资源、提示词和 OAuth 流程会通过内置工具与设置 / API 层暴露给智能体。

## 安全模型

Karsa 的目标是让智能体动作可检查、可中断：

- **权限模式**控制工具运行的激进程度：
  - `default`：高风险或未信任动作前先询问。
  - `auto`：安全 / 已允许动作直接执行，需要时再询问。
  - `fullAccess`：尽量减少提示，直接执行。
- **规则**可以按匹配条件始终允许、拒绝或询问某类工具调用。
- **路径守卫**会解析并校验路径，确保写操作留在声明的工作区目录内。
- **搜索工具**遵守 read-deny 规则，会过滤被禁止读取的路径。
- **审计日志**记录权限决策和工具执行预览。
- **计划模式**允许智能体先生成只读实现计划，经你批准后再开始修改。

## 参与贡献

欢迎提交 Issue 和 Pull Request。Karsa 仍处于早期阶段，较大的架构调整请先开 Issue 讨论。

提交 PR 前建议运行相关检查：

```bash
gofmt -s -w .
go test ./...
npm run build --prefix frontend
npm test --prefix sidecar/llm-runtime
```

如果改动涉及界面，也建议运行 `make dev`，在桌面应用中验证对应流程。

## 许可证

[MIT](./LICENSE) © 2026 Jaylen Wang
