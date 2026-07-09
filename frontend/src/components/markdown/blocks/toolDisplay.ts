import type { TFunction } from 'i18next'
import { pathBasename } from '@/utils/pathDisplay'

function compact(value?: string, maxLength = 44) {
  if (!value) return undefined
  return value.length > maxLength ? `${value.slice(0, maxLength)}...` : value
}

// Keys checked, in priority order, when summarizing the arguments of an
// otherwise-unrecognized tool. The first one present is used as the hint.
const GENERIC_ARG_HINT_KEYS = [
  'operation',
  'subject',
  'title',
  'name',
  'query',
  'prompt',
  'cron',
  'command',
  'pattern',
  'url',
  'skill',
  'target',
  'description',
  'id',
]

function getGenericArgHint(args: Record<string, unknown>) {
  for (const key of GENERIC_ARG_HINT_KEYS) {
    const value = args[key]
    if (typeof value === 'string' && value.trim()) {
      return compact(value.trim())
    }
  }
  // Fall back to the first short string-valued argument.
  for (const value of Object.values(args)) {
    if (typeof value === 'string' && value.trim()) {
      return compact(value.trim())
    }
  }
  return undefined
}

// getTodoHint surfaces the task currently being worked on (or the next pending
// one) so the collapsed TodoWrite row shows what is happening at a glance.
function getTodoHint(args: Record<string, unknown>) {
  const todos = Array.isArray(args.todos) ? args.todos : []
  const contentOf = (status: string) => {
    for (const entry of todos) {
      if (entry && typeof entry === 'object') {
        const obj = entry as Record<string, unknown>
        if (obj.status === status && typeof obj.content === 'string' && obj.content.trim()) {
          return compact(obj.content.trim())
        }
      }
    }
    return undefined
  }
  const inProgress = contentOf('in_progress')
  if (inProgress) return { content: inProgress, status: 'in_progress' as const }
  const pending = contentOf('pending')
  if (pending) return { content: pending, status: 'pending' as const }
  return undefined
}

export function getToolDisplayLabel(
  t: TFunction<'markdown'>,
  name: string,
  args: Record<string, unknown>,
) {
  const filePath = (args.file_path || args.filePath || args.path) as string | undefined
  const fileName = pathBasename(filePath) || undefined
  const command = compact(args.command as string | undefined, 120)
  const pattern = compact(args.pattern as string | undefined, 90)
  const query = compact(args.query as string | undefined, 100)
  const url = compact(args.url as string | undefined)
  const skillName = compact(args.skill as string | undefined)
  const agentDescription = compact(args.description as string | undefined)

  switch (name) {
    case 'Read':
      return t('toolDisplayRead', { target: fileName || t('toolDisplayFile') })
    case 'Write':
    case 'Edit':
      return t('toolDisplayEdit', { target: fileName || t('toolDisplayFile') })
    case 'Grep':
    case 'Glob':
      return t('toolDisplaySearch', { target: pattern || fileName || t('toolDisplayFiles') })
    case 'Bash':
      return t('toolDisplayRunCommand', { target: command || t('toolDisplayCommand') })
    case 'WebSearch':
      return t('toolDisplaySearchWeb', { target: query || t('toolDisplayWeb') })
    case 'WebFetch':
      return t('toolDisplayOpenUrl', { target: url || t('toolDisplayWeb') })
    case 'TodoWrite': {
      const base = t('toolDisplayUpdateTodos')
      const hint = getTodoHint(args)
      if (!hint) return base
      const text = hint.status === 'in_progress'
        ? t('toolDisplayTodoInProgress', { target: hint.content })
        : hint.content
      return `${base} · ${text}`
    }
    case 'AskUser':
      return t('toolDisplayAskQuestion')
    case 'Skill':
      return t('toolDisplayUseSkill', { target: skillName || t('toolDisplaySkill') })
    case 'Agent':
      return t('toolDisplayRunAgent', { target: agentDescription || t('toolDisplayAgent') })
    case 'PlanStart':
      return t('toolDisplayPlanStart')
    case 'PlanSubmit':
      return t('toolDisplayPlanSubmit')
    default: {
      if (!name) return t('toolDisplayUseTool')
      const base = t('toolDisplayUseToolNamed', { name })
      const hint = getGenericArgHint(args)
      return hint ? `${base} · ${hint}` : base
    }
  }
}
