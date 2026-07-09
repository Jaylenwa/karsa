import type { LucideIcon } from 'lucide-react'
import {
  Bot,
  CircleQuestionMark,
  ClipboardList,
  FilePenLine,
  FileText,
  FolderSearch,
  Globe,
  ListChecks,
  Search,
  Sparkles,
  SquareTerminal,
  Wrench,
} from 'lucide-react'

export type ToolIconKind =
  | 'edit'
  | 'read'
  | 'search'
  | 'web'
  | 'command'
  | 'plan'
  | 'question'
  | 'todo'
  | 'skill'
  | 'agent'
  | 'generic'

const toolIconMap: Record<ToolIconKind, LucideIcon> = {
  edit: FilePenLine,
  read: FileText,
  search: Search,
  web: Globe,
  command: SquareTerminal,
  plan: ClipboardList,
  question: CircleQuestionMark,
  todo: ListChecks,
  skill: Sparkles,
  agent: Bot,
  generic: Wrench,
}

export function getToolIconKind(toolName: string): ToolIconKind {
  switch (toolName) {
    case 'Write':
    case 'Edit':
      return 'edit'
    case 'Read':
      return 'read'
    case 'Grep':
      return 'search'
    case 'Glob':
      return 'search'
    case 'WebSearch':
    case 'WebFetch':
      return 'web'
    case 'Bash':
      return 'command'
    case 'PlanStart':
    case 'PlanSubmit':
      return 'plan'
    case 'AskUser':
      return 'question'
    case 'TodoWrite':
      return 'todo'
    case 'Skill':
      return 'skill'
    case 'Agent':
    case 'AgentResult':
    case 'AgentStop':
      return 'agent'
    default:
      return 'generic'
  }
}

export function getToolIcon(toolName: string): LucideIcon {
  return toolIconMap[getToolIconKind(toolName)]
}

export function getToolGroupIconKind(toolNames: string[]): ToolIconKind {
  const kinds = toolNames.map(getToolIconKind)
  const priority: ToolIconKind[] = [
    'edit',
    'command',
    'search',
    'web',
    'read',
    'question',
    'plan',
    'todo',
    'skill',
    'agent',
  ]

  return priority.find((kind) => kinds.includes(kind)) || 'generic'
}

export function getIconForKind(kind: ToolIconKind): LucideIcon {
  if (kind === 'search') return FolderSearch
  return toolIconMap[kind]
}
