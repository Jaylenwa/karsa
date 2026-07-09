import { useCallback, useEffect, useMemo, useState } from 'react'
import type { KeyboardEvent, MouseEvent, ReactNode } from 'react'
import {
  Activity,
  AlarmClock,
  AlertTriangle,
  ArrowLeft,
  CalendarClock,
  Check,
  ChevronRight,
  CirclePause,
  Clock3,
  FileText,
  Folder,
  History,
  Play,
  PlusCircle,
  RefreshCw,
  Save,
  Search,
  SquarePen,
  Trash2,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import type { Automation, AutomationChatStartedEvent, AutomationRun, CreateAutomationRequest, ProjectInfo, UpdateAutomationRequest } from '@/services/types'
import { createAutomation, deleteAutomation, listAutomations, runAutomationNow, setAutomationEnabled, updateAutomation } from '@/services/api'
import { cn } from '@/utils/cn'
import { displayPathLabel } from '@/utils/pathDisplay'
import { toggleTitlebarMaximise } from '@/utils/windowControls'
import { ConfirmDialog } from '../ui/confirm-dialog'

type FormState = {
  id?: string
  title: string
  description: string
  prompt: string
  cron: string
  schedulePreset: SchedulePreset
  scheduleTime: string
  scheduleWeekday: string
  scheduleMonthDay: string
  enabled: boolean
  projectId: string
  projectPath: string
}

type SchedulePreset = 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'custom'
type ViewMode = 'list' | 'detail' | 'edit'

const monthDayOptions = Array.from({ length: 31 }, (_, index) => String(index + 1))

const emptyForm: FormState = {
  title: '',
  description: '',
  prompt: '',
  cron: '0 9 * * *',
  schedulePreset: 'daily',
  scheduleTime: '09:00',
  scheduleWeekday: '1',
  scheduleMonthDay: '1',
  enabled: true,
  projectId: '',
  projectPath: '',
}

const fieldClass = 'h-10 w-full rounded-lg border border-border/45 bg-background px-3 text-sm text-foreground outline-none transition-colors placeholder:text-muted-foreground/45 focus:border-foreground/25'
const textareaClass = 'min-h-[160px] w-full resize-y rounded-lg border border-border/45 bg-background px-3 py-3 text-sm leading-6 text-foreground outline-none transition-colors placeholder:text-muted-foreground/45 focus:border-foreground/25'
const iconButtonClass = 'inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border/45 bg-background text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:cursor-not-allowed disabled:opacity-50'

function pad2(value: string | number) {
  return String(value).padStart(2, '0')
}

function isIntegerField(value: string, min: number, max: number) {
  if (!/^\d+$/.test(value)) return false
  const number = Number(value)
  return number >= min && number <= max
}

function parseTime(value: string) {
  const match = /^(\d{1,2}):(\d{2})$/.exec(value)
  if (!match) return { hour: '09', minute: '00' }
  const hour = Number(match[1])
  const minute = Number(match[2])
  if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return { hour: '09', minute: '00' }
  return { hour: pad2(hour), minute: pad2(minute) }
}

function scheduleFromCron(cron: string): Pick<FormState, 'schedulePreset' | 'scheduleTime' | 'scheduleWeekday' | 'scheduleMonthDay'> {
  const parts = cron.trim().split(/\s+/)
  if (parts.length !== 5) {
    return { schedulePreset: 'custom', scheduleTime: '09:00', scheduleWeekday: '1', scheduleMonthDay: '1' }
  }

  const [minute, hour, monthDay, month, weekday] = parts
  const canUseClock = isIntegerField(minute, 0, 59) && isIntegerField(hour, 0, 23)
  const scheduleTime = canUseClock ? `${pad2(hour)}:${pad2(minute)}` : '09:00'
  if (!canUseClock || month !== '*') {
    return { schedulePreset: 'custom', scheduleTime, scheduleWeekday: '1', scheduleMonthDay: '1' }
  }

  if (monthDay === '*' && weekday === '*') {
    return { schedulePreset: 'daily', scheduleTime, scheduleWeekday: '1', scheduleMonthDay: '1' }
  }
  if (monthDay === '*' && weekday === '1-5') {
    return { schedulePreset: 'weekdays', scheduleTime, scheduleWeekday: '1', scheduleMonthDay: '1' }
  }
  if (monthDay === '*' && isIntegerField(weekday, 0, 7)) {
    return { schedulePreset: 'weekly', scheduleTime, scheduleWeekday: weekday === '7' ? '0' : weekday, scheduleMonthDay: '1' }
  }
  if (weekday === '*' && isIntegerField(monthDay, 1, 31)) {
    return { schedulePreset: 'monthly', scheduleTime, scheduleWeekday: '1', scheduleMonthDay: monthDay }
  }

  return { schedulePreset: 'custom', scheduleTime, scheduleWeekday: '1', scheduleMonthDay: '1' }
}

function buildCron(form: Pick<FormState, 'schedulePreset' | 'scheduleTime' | 'scheduleWeekday' | 'scheduleMonthDay' | 'cron'>) {
  if (form.schedulePreset === 'custom') return form.cron
  const { hour, minute } = parseTime(form.scheduleTime)
  switch (form.schedulePreset) {
    case 'weekdays':
      return `${minute} ${hour} * * 1-5`
    case 'weekly':
      return `${minute} ${hour} * * ${form.scheduleWeekday || '1'}`
    case 'monthly':
      return `${minute} ${hour} ${form.scheduleMonthDay || '1'} * *`
    default:
      return `${minute} ${hour} * * *`
  }
}

function formFromAutomation(item: Automation): FormState {
  const schedule = scheduleFromCron(item.cron)
  return {
    id: item.id,
    title: item.title,
    description: item.description || '',
    prompt: item.prompt,
    cron: item.cron,
    ...schedule,
    enabled: item.enabled,
    projectId: item.projectId || '',
    projectPath: item.projectPath || '',
  }
}

function formatDate(value: string | undefined, fallback: string) {
  if (!value) return fallback
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const includeYear = date.getFullYear() !== new Date().getFullYear()
  return new Intl.DateTimeFormat(undefined, {
    year: includeYear ? 'numeric' : undefined,
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date)
}

function hasAttention(item: Automation) {
  return item.lastStatus === 'failed' || item.failureCount > 0 || item.missedCount > 0 || item.skippedOverlapCount > 0
}

interface AutomationPanelProps {
  projects: ProjectInfo[]
  onOpenChat?: (chatId: string) => void
  onRunChatStarted?: (event: AutomationChatStartedEvent) => void | Promise<void>
}

export function AutomationPanel({ projects, onOpenChat, onRunChatStarted }: AutomationPanelProps) {
  const { t } = useTranslation('automation')
  const [automations, setAutomations] = useState<Automation[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [mode, setMode] = useState<ViewMode>('list')
  const [form, setForm] = useState<FormState>(emptyForm)
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [startingId, setStartingId] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<Automation | null>(null)

  const selected = selectedId ? automations.find((item) => item.id === selectedId) : undefined
  const isEditing = Boolean(form.id)

  const projectById = useMemo(() => {
    return projects.reduce<Record<string, ProjectInfo>>((acc, project) => {
      acc[project.id] = project
      return acc
    }, {})
  }, [projects])

  const stats = useMemo(() => {
    return {
      total: automations.length,
      enabled: automations.filter((item) => item.enabled).length,
      running: automations.filter((item) => item.runningRunId || item.lastStatus === 'running').length,
      attention: automations.filter(hasAttention).length,
    }
  }, [automations])

  const schedulePresetOptions: Array<{ value: SchedulePreset; label: string }> = useMemo(() => [
    { value: 'daily', label: t('presetDaily') },
    { value: 'weekdays', label: t('presetWeekdays') },
    { value: 'weekly', label: t('presetWeekly') },
    { value: 'monthly', label: t('presetMonthly') },
    { value: 'custom', label: t('presetCustom') },
  ], [t])

  const weekdayOptions = useMemo(() => [
    { value: '1', label: t('weekdayMon') },
    { value: '2', label: t('weekdayTue') },
    { value: '3', label: t('weekdayWed') },
    { value: '4', label: t('weekdayThu') },
    { value: '5', label: t('weekdayFri') },
    { value: '6', label: t('weekdaySat') },
    { value: '0', label: t('weekdaySun') },
  ], [t])

  const scheduleLabelFromCron = useCallback((cron: string) => {
    const schedule = scheduleFromCron(cron)
    switch (schedule.schedulePreset) {
      case 'daily':
        return t('scheduleDaily', { time: schedule.scheduleTime })
      case 'weekdays':
        return t('scheduleWeekdays', { time: schedule.scheduleTime })
      case 'weekly':
        return t('scheduleWeekly', { weekday: weekdayOptions.find((option) => option.value === schedule.scheduleWeekday)?.label || t('weekdayMon'), time: schedule.scheduleTime })
      case 'monthly':
        return t('scheduleMonthly', { day: schedule.scheduleMonthDay, time: schedule.scheduleTime })
      default:
        return cron.trim() || t('scheduleCustom')
    }
  }, [t, weekdayOptions])

  const formatDuration = useCallback((startedAt?: string, finishedAt?: string) => {
    if (!startedAt || !finishedAt) return ''
    const started = new Date(startedAt).getTime()
    const finished = new Date(finishedAt).getTime()
    if (Number.isNaN(started) || Number.isNaN(finished) || finished < started) return ''
    const seconds = Math.max(1, Math.round((finished - started) / 1000))
    if (seconds < 60) return t('durationSeconds', { seconds })
    const minutes = Math.floor(seconds / 60)
    const rest = seconds % 60
    return rest > 0 ? t('durationMinutesSeconds', { minutes, seconds: rest }) : t('durationMinutes', { minutes })
  }, [t])

  const statusLabel = useCallback((status?: string) => {
    switch (status) {
      case 'running': return t('statusRunning')
      case 'completed': return t('statusCompleted')
      case 'failed': return t('statusFailed')
      case 'aborted': return t('statusAborted')
      case 'missed': return t('statusMissed')
      case 'skipped_overlap': return t('statusSkipped')
      default: return t('statusStandby')
    }
  }, [t])

  const filteredAutomations = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return automations
    return automations.filter((item) => `${item.title} ${item.description || ''} ${item.prompt} ${item.cron} ${scheduleLabelFromCron(item.cron)}`.toLowerCase().includes(q))
  }, [automations, query, scheduleLabelFromCron])

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const result = await listAutomations()
      const next = result.automations || []
      if (result.error) {
        setError(result.error)
      }
      setAutomations(next)
      setSelectedId((current) => {
        if (current && next.some((item) => item.id === current)) return current
        return null
      })
      if (next.length === 0) {
        setForm(emptyForm)
        setMode('list')
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
    const dispose = EventsOn('automations:changed', (payload: { automations?: Automation[] }) => {
      const next = Array.isArray(payload?.automations) ? payload.automations : []
      setAutomations(next)
      setSelectedId((current) => current && next.some((item) => item.id === current) ? current : null)
    })
    return () => dispose()
  }, [load])

  useEffect(() => {
    if (mode === 'edit' && selected && form.id !== selected.id) {
      setForm(formFromAutomation(selected))
    }
  }, [form.id, mode, selected])

  useEffect(() => {
    if ((mode === 'detail' || (mode === 'edit' && form.id)) && selectedId && !selected && !loading) {
      setMode('list')
      setSelectedId(null)
      setForm(emptyForm)
    }
  }, [form.id, loading, mode, selected, selectedId])

  const startNew = () => {
    setSelectedId(null)
    setForm(emptyForm)
    setMode('edit')
  }

  const openDetail = (item: Automation) => {
    setSelectedId(item.id)
    setMode('detail')
  }

  const openEdit = (item: Automation) => {
    setSelectedId(item.id)
    setForm(formFromAutomation(item))
    setMode('edit')
  }

  const backToList = () => {
    setSelectedId(null)
    setMode('list')
    setForm(emptyForm)
  }

  const updateField = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }))
  }

  const save = async () => {
    const title = form.title.trim()
    const prompt = form.prompt.trim()
    const cron = buildCron(form).trim()
    if (!title || !prompt) {
      setError(t('errorTitleAndPrompt'))
      return
    }
    if (!cron) {
      setError(t('errorCronRequired'))
      return
    }

    setSaving(true)
    setError('')
    try {
      const req: CreateAutomationRequest = {
        title,
        description: form.description.trim(),
        prompt,
        cron,
        enabled: form.enabled,
        projectId: form.projectId || undefined,
        projectPath: form.projectPath || undefined,
      }
      const result = isEditing
        ? await updateAutomation(form.id || '', req as UpdateAutomationRequest)
        : await createAutomation(req)
      if (!result.success || !result.automation) {
        setError(result.error || t('errorSaveFailed'))
        return
      }
      await load()
      setSelectedId(result.automation.id)
      setForm(formFromAutomation(result.automation))
      setMode('detail')
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const confirmDelete = async () => {
    const item = deleteTarget
    if (!item) return
    setDeleteTarget(null)
    setError('')
    const result = await deleteAutomation(item.id)
    if (!result.success) {
      setError(result.error || t('errorDeleteFailed'))
      return
    }
    setSelectedId(null)
    setForm(emptyForm)
    setMode('list')
    await load()
  }

  const toggleEnabled = async (item: Automation) => {
    setError('')
    const nextEnabled = !item.enabled
    const result = await setAutomationEnabled(item.id, nextEnabled)
    if (!result.success) {
      setError(result.error || t('errorToggleFailed'))
      return
    }
    setForm((prev) => prev.id === item.id ? { ...prev, enabled: nextEnabled } : prev)
    await load()
  }

  const runNow = async (item: Automation) => {
    setError('')
    setStartingId(item.id)
    try {
      const result = await runAutomationNow(item.id)
      if (!result.success) {
        setError(result.error || t('errorStartFailed'))
        return
      }
      const run = result.run
      if (!run?.chatId) {
        setError(t('errorNoChatId'))
        await load()
        return
      }
      await onRunChatStarted?.({
        automationId: item.id,
        chatId: run.chatId,
        runId: run.id,
        title: item.title,
        text: item.title.trim() ? `Automation: ${item.title}\n\n${item.prompt}` : item.prompt,
        projectId: item.projectId,
        projectPath: item.projectPath,
        isNewChat: !item.chatId,
      })
      if (!onRunChatStarted) {
        onOpenChat?.(run.chatId)
      }
      setSelectedId(item.id)
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setStartingId(null)
    }
  }

  const selectProject = (projectId: string) => {
    const project = projectById[projectId]
    setForm((prev) => ({
      ...prev,
      projectId: project?.id || '',
      projectPath: project?.path || '',
    }))
  }

  const updateSchedulePreset = (preset: SchedulePreset) => {
    setForm((prev) => {
      const next = { ...prev, schedulePreset: preset }
      return { ...next, cron: buildCron(next) }
    })
  }

  const updateScheduleField = <K extends 'scheduleTime' | 'scheduleWeekday' | 'scheduleMonthDay'>(key: K, value: FormState[K]) => {
    setForm((prev) => {
      const next = { ...prev, [key]: value }
      return { ...next, cron: buildCron(next) }
    })
  }

  const renderList = () => (
    <div className='mx-auto flex w-full min-h-0 max-w-6xl flex-1 flex-col px-6 py-4 lg:px-8'>
      <div className='mb-3 flex items-center gap-3'>
        <div className='flex h-10 min-w-0 flex-1 items-center gap-2 rounded-lg border border-border/45 bg-background px-3 shadow-sm shadow-black/[0.02]'>
          <Search className='h-4 w-4 shrink-0 text-muted-foreground/65' />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t('searchPlaceholder')}
            className='min-w-0 flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground/45'
          />
        </div>
      </div>

      <div className='min-h-0 flex-1 overflow-auto rounded-lg border border-border/40 bg-background shadow-sm shadow-black/[0.02]'>
        <div className='grid min-w-[900px] grid-cols-[minmax(0,1.45fr)_170px_130px_140px_204px] gap-3 border-b border-border/35 px-4 py-3 text-xs font-medium text-muted-foreground'>
          <span>{t('colTask')}</span>
          <span>{t('colSchedule')}</span>
          <span>{t('colNext')}</span>
          <span>{t('colLast')}</span>
          <span className='text-right'>{t('colActions')}</span>
        </div>

        {loading ? (
          <div className='px-4 py-14 text-center text-sm text-muted-foreground'>{t('loading')}</div>
        ) : filteredAutomations.length === 0 ? (
          <div className='px-4 py-16 text-center'>
            <AlarmClock className='mx-auto mb-3 h-7 w-7 text-muted-foreground/55' />
            <p className='text-sm font-medium text-foreground'>{query.trim() ? t('noMatching') : t('noTasksYet')}</p>
            {!query.trim() && (
              <button
                type='button'
                onClick={startNew}
                className='mt-4 inline-flex h-8 items-center gap-2 rounded-lg bg-foreground px-3 text-sm font-medium text-background transition-opacity hover:opacity-90'
              >
                <PlusCircle className='h-4 w-4' />
                {t('createTask')}
              </button>
            )}
          </div>
        ) : (
          <div className='min-w-[900px] divide-y divide-border/30'>
            {filteredAutomations.map((item) => (
              <AutomationRow
                key={item.id}
                item={item}
                active={selectedId === item.id && mode === 'detail'}
                starting={startingId === item.id}
                onClick={() => openDetail(item)}
                onEdit={() => openEdit(item)}
                onRun={() => runNow(item)}
                onToggle={() => toggleEnabled(item)}
                onDelete={() => setDeleteTarget(item)}
                t={t}
                scheduleLabelFromCron={scheduleLabelFromCron}
                statusLabel={statusLabel}
              />
            ))}
          </div>
        )}
      </div>
    </div>
  )

  const renderDetail = () => {
    if (!selected) {
      return (
        <div className='flex min-h-0 flex-1 items-center justify-center border-t border-border/35 px-6 text-sm text-muted-foreground'>
          {t('taskNotExist')}
        </div>
      )
    }

    const runActive = startingId === selected.id || Boolean(selected.runningRunId) || selected.lastStatus === 'running'
    const chatId = selected.chatId || selected.lastChatId
    const issueCount = selected.failureCount + selected.missedCount + selected.skippedOverlapCount

    return (
      <div className='min-h-0 flex-1 overflow-y-auto border-t border-border/35 lg:overflow-hidden'>
        <div className='mx-auto flex min-h-full max-w-5xl flex-col px-6 py-5 lg:h-full lg:min-h-0 lg:px-8'>
          <button
            type='button'
            onClick={backToList}
            className='mb-5 inline-flex h-8 items-center gap-2 rounded-lg px-2 text-sm font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
          >
            <ArrowLeft className='h-4 w-4' />
            {t('backToList')}
          </button>

          <div className='border-b border-border/35 pb-5'>
            <div className='flex flex-wrap items-start justify-between gap-4'>
              <div className='min-w-0 flex-1'>
                <div className='mb-2 flex flex-wrap items-center gap-2'>
                  <h2 className='min-w-0 truncate text-2xl font-semibold leading-8 text-foreground'>{selected.title}</h2>
                  <StatusBadge status={selected.lastStatus} statusLabel={statusLabel} />
                  <span className={cn('inline-flex h-6 items-center rounded-md border px-2 text-xs font-medium', selected.enabled ? 'border-emerald-500/20 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300' : 'border-border/45 bg-muted text-muted-foreground')}>
                    {selected.enabled ? t('enabled') : t('paused')}
                  </span>
                </div>
                {selected.description && (
                  <p className='max-w-3xl text-sm leading-6 text-muted-foreground'>{selected.description}</p>
                )}
              </div>

              <div className='flex shrink-0 flex-wrap items-center justify-end gap-2'>
                {chatId && (
                  <button
                    type='button'
                    onClick={() => onOpenChat?.(chatId)}
                    className='inline-flex h-8 items-center gap-2 rounded-lg border border-border/45 bg-background px-3 text-sm font-medium text-foreground transition-colors hover:bg-muted'
                  >
                    <FileText className='h-4 w-4' />
                    {t('openChat')}
                  </button>
                )}
                <button
                  type='button'
                  onClick={() => runNow(selected)}
                  disabled={runActive}
                  className='inline-flex h-8 items-center gap-2 rounded-lg bg-foreground px-3 text-sm font-medium text-background transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50'
                >
                  {runActive ? <Activity className='h-4 w-4 animate-pulse' /> : <Play className='h-4 w-4' />}
                  {runActive ? t('statusRunning') : t('runNow')}
                </button>
                <button
                  type='button'
                  onClick={() => openEdit(selected)}
                  className={iconButtonClass}
                  aria-label={t('editTask')}
                  title={t('edit')}
                >
                  <SquarePen className='h-4 w-4' />
                </button>
                <button
                  type='button'
                  onClick={() => toggleEnabled(selected)}
                  className={iconButtonClass}
                  aria-label={selected.enabled ? t('pauseTask') : t('enableTask')}
                  title={selected.enabled ? t('pause') : t('enable')}
                >
                  {selected.enabled ? <CirclePause className='h-4 w-4' /> : <Check className='h-4 w-4' />}
                </button>
              </div>
            </div>
          </div>

          <div className='grid gap-x-8 gap-y-4 border-b border-border/35 py-5 sm:grid-cols-2 lg:grid-cols-4'>
            <SummaryItem icon={<Clock3 className='h-4 w-4' />} label={t('summarySchedule')} value={scheduleLabelFromCron(selected.cron)} />
            <SummaryItem icon={<CalendarClock className='h-4 w-4' />} label={t('summaryNextRun')} value={formatDate(selected.nextRunAt, t('notScheduled'))} />
            <SummaryItem icon={<Activity className='h-4 w-4' />} label={t('summaryRunCount')} value={`${selected.runCount}`} />
            <SummaryItem icon={<AlertTriangle className='h-4 w-4' />} label={t('summaryIssues')} value={`${issueCount}`} attention={issueCount > 0} />
          </div>

          <div className='grid gap-8 py-5 lg:min-h-0 lg:flex-1 lg:grid-cols-[minmax(0,1fr)_330px]'>
            <div className='min-w-0 space-y-5'>
              <section>
                <SectionTitle>{t('sectionContent')}</SectionTitle>
                <div className='max-h-[220px] overflow-auto whitespace-pre-wrap rounded-lg border border-border/35 bg-sidebar/15 px-4 py-3 text-sm leading-6 text-foreground'>
                  {selected.prompt}
                </div>
              </section>

              <section>
                <SectionTitle>{t('sectionBinding')}</SectionTitle>
                <div className='space-y-2 text-sm leading-6 text-muted-foreground'>
                  <InfoLine label={t('chatSessionLabel')} value={chatId ? t('chatSessionFixed') : t('chatSessionNotCreated')} />
                  <InfoLine label={t('timezoneLabel')} value={selected.timezone || t('localTimezone')} />
                  {selected.projectPath ? (
                    <div className='flex min-w-0 items-start gap-2'>
                      <span className='w-16 shrink-0 text-muted-foreground/70'>{t('projectLabel')}</span>
                      <Folder className='mt-1 h-3.5 w-3.5 shrink-0 text-muted-foreground/65' />
                      <span className='min-w-0 truncate text-foreground'>{selected.projectPath}</span>
                    </div>
                  ) : (
                    <InfoLine label={t('projectLabel')} value={t('normalSandbox')} />
                  )}
                </div>
              </section>

              {selected.lastError && (
                <div className='rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-3 text-sm leading-5 text-red-700 dark:text-red-300'>
                  {selected.lastError}
                </div>
              )}
            </div>

            <section className='min-w-0 lg:flex lg:min-h-0 lg:flex-col'>
              <div className='mb-3 flex items-center gap-2 text-sm font-medium text-foreground'>
                <History className='h-4 w-4 text-muted-foreground' />
                {t('runHistory')}
              </div>
              {(selected.history || []).length === 0 ? (
                <div className='rounded-lg border border-dashed border-border/45 px-3 py-8 text-center text-sm text-muted-foreground'>
                  {t('noHistory')}
                </div>
              ) : (
                <div className='space-y-2 lg:min-h-0 lg:flex-1 lg:overflow-y-auto lg:overscroll-contain lg:pr-1'>
                  {(selected.history || []).map((run) => (
                    <HistoryItem key={run.id} run={run} onOpenChat={onOpenChat} statusLabel={statusLabel} formatDuration={formatDuration} />
                  ))}
                </div>
              )}
            </section>
          </div>
        </div>
      </div>
    )
  }

  const renderEditor = () => (
    <div className='min-h-0 flex-1 overflow-y-auto border-t border-border/35'>
      <div className='mx-auto max-w-3xl px-6 py-5 lg:px-8'>
        <div className='mb-6 flex items-start justify-between gap-4'>
          <div className='min-w-0'>
            <button
              type='button'
              onClick={isEditing && selected ? () => setMode('detail') : backToList}
              className='mb-4 inline-flex h-8 items-center gap-2 rounded-lg px-2 text-sm font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
            >
              <ArrowLeft className='h-4 w-4' />
              {isEditing ? t('backToDetail') : t('backToList')}
            </button>
            <h2 className='truncate text-2xl font-semibold leading-8 text-foreground'>{isEditing ? t('editTask') : t('newTask')}</h2>
          </div>
          <button
            type='button'
            onClick={save}
            disabled={saving}
            className='inline-flex h-9 shrink-0 items-center gap-2 rounded-lg bg-foreground px-4 text-sm font-medium text-background transition-opacity hover:opacity-90 disabled:opacity-50'
          >
            <Save className='h-4 w-4' />
            {saving ? t('saving') : t('save')}
          </button>
        </div>

        <div className='space-y-7'>
          <section className='border-b border-border/35 pb-7'>
            <SectionTitle>{t('sectionBasicInfo')}</SectionTitle>
            <div className='grid gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]'>
              <Field label={t('titleLabel')}>
                <input
                  value={form.title}
                  onChange={(event) => updateField('title', event.target.value)}
                  className={fieldClass}
                  placeholder={t('titlePlaceholder')}
                />
              </Field>
              <Field label={t('descriptionLabel')}>
                <input
                  value={form.description}
                  onChange={(event) => updateField('description', event.target.value)}
                  className={fieldClass}
                  placeholder={t('descriptionPlaceholder')}
                />
              </Field>
            </div>
          </section>

          <section className='border-b border-border/35 pb-7'>
            <SectionTitle>{t('sectionSchedule')}</SectionTitle>
            <div className='grid gap-4 md:grid-cols-[190px_minmax(0,1fr)]'>
              <Field label={t('frequencyLabel')}>
                <select
                  value={form.schedulePreset}
                  onChange={(event) => updateSchedulePreset(event.target.value as SchedulePreset)}
                  className={cn(fieldClass, 'appearance-none')}
                >
                  {schedulePresetOptions.map((option) => (
                    <option key={option.value} value={option.value}>{option.label}</option>
                  ))}
                </select>
              </Field>

              {form.schedulePreset === 'custom' ? (
                <Field label={t('cronExpression')}>
                  <input
                    value={form.cron}
                    onChange={(event) => updateField('cron', event.target.value)}
                    className={cn(fieldClass, 'font-mono')}
                    placeholder='0 9 * * *'
                  />
                </Field>
              ) : (
                <div className='grid gap-4 md:grid-cols-2'>
                  {form.schedulePreset === 'weekly' && (
                    <Field label={t('weekdayLabel')}>
                      <select
                        value={form.scheduleWeekday}
                        onChange={(event) => updateScheduleField('scheduleWeekday', event.target.value)}
                        className={cn(fieldClass, 'appearance-none')}
                      >
                        {weekdayOptions.map((option) => (
                          <option key={option.value} value={option.value}>{option.label}</option>
                        ))}
                      </select>
                    </Field>
                  )}

                  {form.schedulePreset === 'monthly' && (
                    <Field label={t('monthDayLabel')}>
                      <select
                        value={form.scheduleMonthDay}
                        onChange={(event) => updateScheduleField('scheduleMonthDay', event.target.value)}
                        className={cn(fieldClass, 'appearance-none')}
                      >
                        {monthDayOptions.map((day) => (
                          <option key={day} value={day}>{t('daySuffix', { day })}</option>
                        ))}
                      </select>
                    </Field>
                  )}

                  {form.schedulePreset === 'weekdays' && (
                    <div className='self-end rounded-lg border border-border/35 bg-sidebar/25 px-3 py-2.5 text-sm font-medium text-foreground'>
                      {t('weekdaysHint')}
                    </div>
                  )}

                  {form.schedulePreset === 'daily' && (
                    <div className='self-end rounded-lg border border-border/35 bg-sidebar/25 px-3 py-2.5 text-sm font-medium text-foreground'>
                      {t('dailyHint')}
                    </div>
                  )}

                  <Field label={t('timeLabel')}>
                    <input
                      type='time'
                      value={form.scheduleTime}
                      onChange={(event) => updateScheduleField('scheduleTime', event.target.value)}
                      className={fieldClass}
                    />
                  </Field>
                </div>
              )}
            </div>
          </section>

          <section className='border-b border-border/35 pb-7'>
            <SectionTitle>{t('sectionPrompt')}</SectionTitle>
            <textarea
              value={form.prompt}
              onChange={(event) => updateField('prompt', event.target.value)}
              className={textareaClass}
              placeholder={t('promptPlaceholder')}
            />
          </section>

          <section className='pb-2'>
            <SectionTitle>{t('sectionEnvironment')}</SectionTitle>
            <div className='grid gap-4 md:grid-cols-[minmax(0,1fr)_300px] md:items-end'>
              <Field label={t('projectSelectLabel')}>
                <select
                  value={form.projectId}
                  onChange={(event) => selectProject(event.target.value)}
                  className={cn(fieldClass, 'appearance-none')}
                >
                  <option value=''>{t('normalSandbox')}</option>
                  {form.projectId && !projectById[form.projectId] && (
                    <option value={form.projectId}>{t('boundProject')}</option>
                  )}
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>
                      {displayPathLabel(project.name, project.path)}
                    </option>
                  ))}
                </select>
              </Field>

              <Field label={t('statusLabel')}>
                <button
                  type='button'
                  role='switch'
                  aria-checked={form.enabled}
                  onClick={() => updateField('enabled', !form.enabled)}
                  className='flex h-10 w-full min-w-0 items-center gap-3 rounded-lg border border-border/45 bg-background px-3 text-sm font-medium text-foreground transition-colors hover:bg-muted'
                >
                  <span className='min-w-0 flex-1 text-left'>{form.enabled ? t('enabled') : t('paused')}</span>
                  <span className={cn('relative h-5 w-9 shrink-0 rounded-full transition-colors', form.enabled ? 'bg-emerald-500' : 'bg-muted-foreground/25')}>
                    <span className={cn('absolute left-0.5 top-0.5 h-4 w-4 rounded-full bg-white shadow-sm transition-transform', form.enabled ? 'translate-x-4' : 'translate-x-0')} />
                  </span>
                </button>
              </Field>
            </div>

            {form.projectPath && (
              <div className='mt-3 flex items-center gap-2 truncate rounded-lg border border-border/35 bg-sidebar/25 px-3 py-2 text-xs text-muted-foreground md:max-w-[calc(100%-316px)]'>
                <Folder className='h-3.5 w-3.5 shrink-0' />
                <span className='truncate'>{form.projectPath}</span>
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  )

  return (
    <div className='flex h-full min-h-0 flex-1 flex-col bg-background'>
      <div className='px-6 pb-3 pt-2 lg:px-8'>
        <div
          className='drag-region mb-3 flex h-[44px] items-center justify-between gap-4'
          onDoubleClick={() => void toggleTitlebarMaximise()}
        >
          <div className='no-drag flex min-w-0 items-center gap-3'>
            <div className='flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border/45 bg-sidebar-accent/55 text-sidebar-foreground/70'>
              <CalendarClock className='h-4 w-4' />
            </div>
            <div className='min-w-0'>
              <h1 className='truncate text-[15px] font-semibold leading-5 text-foreground'>{t('title')}</h1>
              <div className='mt-0.5 flex items-center gap-2 text-xs text-muted-foreground'>
                <span>{mode === 'list' ? t('taskCount', { count: stats.total }) : mode === 'detail' ? t('taskDetail') : isEditing ? t('editTask') : t('newTask')}</span>
                {mode === 'list' && stats.running > 0 && <span className='text-blue-600 dark:text-blue-300'>{t('runningCount', { count: stats.running })}</span>}
              </div>
            </div>
          </div>

          <div className='no-drag flex shrink-0 items-center gap-2' onDoubleClick={(event) => event.stopPropagation()}>
            {mode === 'list' && (
              <div className='hidden items-center gap-1 rounded-lg border border-border/35 bg-sidebar/60 p-1 xl:flex'>
                <StatPill label={t('statAll')} value={stats.total} />
                <StatPill label={t('statEnabled')} value={stats.enabled} />
                <StatPill label={t('statRunning')} value={stats.running} />
                <StatPill label={t('statAttention')} value={stats.attention} attention={stats.attention > 0} />
              </div>
            )}
            <button
              type='button'
              onClick={load}
              className='inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
              aria-label={t('refreshAutomation')}
              title={t('refresh')}
            >
              <RefreshCw className='h-4 w-4' />
            </button>
            {mode === 'list' && (
              <button
                type='button'
                onClick={startNew}
                className='inline-flex h-8 items-center gap-2 rounded-lg bg-sidebar-accent/70 px-3 text-sm font-medium text-sidebar-foreground/70 transition-all duration-200 hover:bg-sidebar-accent hover:text-sidebar-foreground'
              >
                <PlusCircle className='h-4 w-4' />
                {t('createNew')}
              </button>
            )}
          </div>
        </div>

        {error && (
          <div className='mb-3 flex items-center justify-between rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-sm text-red-700 dark:text-red-300'>
            <span className='min-w-0 truncate'>{error}</span>
            <button
              type='button'
              onClick={() => setError('')}
              className='ml-3 rounded-md p-1 transition-colors hover:bg-red-500/10'
              aria-label={t('closeError')}
              title={t('close')}
            >
              <X className='h-4 w-4' />
            </button>
          </div>
        )}
      </div>

      {mode === 'edit' ? renderEditor() : mode === 'detail' ? renderDetail() : renderList()}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('deleteTitle')}
        description={deleteTarget ? t('deleteDescription', { title: deleteTarget.title }) : ''}
        confirmLabel={t('deleteConfirm')}
        onConfirm={confirmDelete}
        onCancel={() => setDeleteTarget(null)}
      />
    </div>
  )
}

function StatPill({ label, value, attention }: { label: string; value: number; attention?: boolean }) {
  return (
    <div className={cn('flex h-6 items-center gap-1.5 rounded-md px-2 text-xs font-medium', attention ? 'bg-amber-500/10 text-amber-700 dark:text-amber-300' : 'text-muted-foreground')}>
      <span>{label}</span>
      <span className='font-semibold text-foreground'>{value}</span>
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className='block'>
      <span className='mb-1.5 block text-xs font-medium text-muted-foreground'>{label}</span>
      {children}
    </div>
  )
}

function SectionTitle({ children }: { children: ReactNode }) {
  return <div className='mb-3 text-sm font-semibold text-foreground'>{children}</div>
}

function StatusBadge({ status, statusLabel }: { status?: string; statusLabel: (status?: string) => string }) {
  return (
    <span className={cn('inline-flex h-6 items-center gap-1.5 rounded-md border px-2 text-xs font-medium', statusClass(status))}>
      <span className={cn('h-1.5 w-1.5 rounded-full', statusDotClass(status))} />
      {statusLabel(status)}
    </span>
  )
}

function SummaryItem({ icon, label, value, attention }: { icon: ReactNode; label: string; value: string; attention?: boolean }) {
  return (
    <div className='min-w-0'>
      <div className='mb-1.5 flex items-center gap-2 text-xs text-muted-foreground'>
        {icon}
        <span>{label}</span>
      </div>
      <div className={cn('truncate text-sm font-semibold', attention ? 'text-amber-700 dark:text-amber-300' : 'text-foreground')}>{value}</div>
    </div>
  )
}

function InfoLine({ label, value }: { label: string; value: string }) {
  return (
    <div className='flex min-w-0 gap-2'>
      <span className='w-16 shrink-0 text-muted-foreground/70'>{label}</span>
      <span className='min-w-0 text-foreground'>{value}</span>
    </div>
  )
}

function HistoryItem({ run, onOpenChat, statusLabel, formatDuration }: { run: AutomationRun; onOpenChat?: (chatId: string) => void; statusLabel: (status?: string) => string; formatDuration: (startedAt?: string, finishedAt?: string) => string }) {
  const duration = formatDuration(run.startedAt, run.finishedAt)
  const body = (
    <>
      <div className='flex min-w-0 items-center gap-2'>
        <span className={cn('h-2 w-2 shrink-0 rounded-full', statusDotClass(run.status))} />
        <span className='truncate text-sm font-medium text-foreground'>{statusLabel(run.status)}</span>
      </div>
      <div className='mt-1 flex items-center justify-between gap-3 text-xs text-muted-foreground'>
        <span>{formatDate(run.startedAt, '—')}</span>
        {duration && <span>{duration}</span>}
      </div>
      {(run.error || run.skipReason) && (
        <div className='mt-2 line-clamp-2 text-xs leading-5 text-muted-foreground'>{run.error || run.skipReason}</div>
      )}
    </>
  )

  if (run.chatId && onOpenChat) {
    return (
      <button
        type='button'
        onClick={() => onOpenChat(run.chatId || '')}
        className='group w-full rounded-lg border border-border/35 bg-background px-3 py-2.5 text-left transition-colors hover:bg-muted/45'
      >
        <div className='flex items-center justify-between gap-3'>
          <div className='min-w-0 flex-1'>{body}</div>
          <ChevronRight className='h-4 w-4 shrink-0 text-muted-foreground/55 transition-transform group-hover:translate-x-0.5' />
        </div>
      </button>
    )
  }

  return (
    <div className='rounded-lg border border-border/35 bg-background px-3 py-2.5'>
      {body}
    </div>
  )
}

function AutomationRow({
  item,
  active,
  starting,
  onClick,
  onEdit,
  onRun,
  onToggle,
  onDelete,
  t,
  scheduleLabelFromCron,
  statusLabel,
}: {
  item: Automation
  active: boolean
  starting: boolean
  onClick: () => void
  onEdit: () => void
  onRun: () => void
  onToggle: () => void
  onDelete: () => void
  t: (key: string, params?: Record<string, unknown>) => string
  scheduleLabelFromCron: (cron: string) => string
  statusLabel: (status?: string) => string
}) {
  const attention = hasAttention(item)
  const scheduleText = scheduleLabelFromCron(item.cron)
  const runActive = starting || Boolean(item.runningRunId) || item.lastStatus === 'running'
  const issueCount = item.failureCount + item.missedCount + item.skippedOverlapCount
  const stopClick = (handler: () => void) => (event: MouseEvent<HTMLButtonElement>) => {
    event.stopPropagation()
    handler()
  }
  const onRowKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget) return
    if (event.key !== 'Enter' && event.key !== ' ') return
    event.preventDefault()
    onClick()
  }

  return (
    <div
      role='button'
      tabIndex={0}
      onClick={onClick}
      onKeyDown={onRowKeyDown}
      className={cn(
        'group grid w-full cursor-pointer grid-cols-[minmax(0,1.45fr)_170px_130px_140px_204px] items-center gap-3 px-4 py-3 text-left outline-none transition-colors focus-visible:bg-sidebar-accent/55',
        active
          ? 'bg-sidebar-accent/60'
          : 'hover:bg-sidebar-accent/35'
      )}
    >
      <div className='flex min-w-0 items-center gap-3'>
        <span className={cn('h-2.5 w-2.5 shrink-0 rounded-full', item.enabled ? statusDotClass(item.lastStatus) : 'bg-muted-foreground/30')} />
        <div className='min-w-0 flex-1'>
          <div className='flex min-w-0 items-center gap-2'>
            <div className='truncate text-sm font-semibold text-foreground'>{item.title}</div>
            {!item.enabled && <span className='shrink-0 text-xs text-muted-foreground'>{t('paused')}</span>}
          </div>
          <div className='mt-1 line-clamp-1 text-xs leading-5 text-muted-foreground'>{item.description || item.prompt}</div>
        </div>
      </div>

      <span className='inline-flex min-w-0 items-center gap-1 truncate text-xs text-muted-foreground'>
        <Clock3 className='h-3.5 w-3.5 shrink-0' />
        {scheduleText}
      </span>

      <span className='truncate text-xs text-muted-foreground'>{formatDate(item.nextRunAt, t('notScheduled'))}</span>

      <span className='flex min-w-0 items-center gap-2'>
        <StatusBadge status={item.lastStatus} statusLabel={statusLabel} />
        {attention && (
          <span className='inline-flex h-6 items-center rounded-md bg-amber-500/10 px-2 text-xs font-medium text-amber-700 dark:text-amber-300'>
            {issueCount}
          </span>
        )}
      </span>

      <span className='flex items-center justify-end gap-1.5'>
        <button
          type='button'
          onClick={stopClick(onRun)}
          disabled={runActive}
          className='inline-flex h-8 items-center gap-1.5 rounded-lg border border-border/45 bg-background px-2.5 text-xs font-medium text-foreground transition-colors hover:bg-muted disabled:cursor-not-allowed disabled:opacity-55'
        >
          {runActive ? <Activity className='h-3.5 w-3.5 animate-pulse' /> : <Play className='h-3.5 w-3.5' />}
          {starting ? t('starting') : runActive ? t('statusRunning') : t('run')}
        </button>
        <button
          type='button'
          onClick={stopClick(onEdit)}
          className={iconButtonClass}
          aria-label={t('editTask')}
          title={t('edit')}
        >
          <SquarePen className='h-3.5 w-3.5' />
        </button>
        <button
          type='button'
          onClick={stopClick(onToggle)}
          className={iconButtonClass}
          aria-label={item.enabled ? t('pauseTask') : t('enableTask')}
          title={item.enabled ? t('pause') : t('enable')}
        >
          {item.enabled ? <CirclePause className='h-3.5 w-3.5' /> : <Check className='h-3.5 w-3.5' />}
        </button>
        <button
          type='button'
          onClick={stopClick(onDelete)}
          className='inline-flex h-8 w-8 items-center justify-center rounded-lg text-red-600 transition-colors hover:bg-red-500/10 dark:text-red-300'
          aria-label={t('deleteTitle')}
          title={t('deleteConfirm')}
        >
          <Trash2 className='h-3.5 w-3.5' />
        </button>
      </span>
    </div>
  )
}

function statusClass(status?: string) {
  switch (status) {
    case 'running': return 'border-blue-500/20 bg-blue-500/10 text-blue-700 dark:text-blue-300'
    case 'completed': return 'border-emerald-500/20 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
    case 'failed': return 'border-red-500/20 bg-red-500/10 text-red-700 dark:text-red-300'
    case 'aborted':
    case 'missed':
    case 'skipped_overlap':
      return 'border-amber-500/20 bg-amber-500/10 text-amber-700 dark:text-amber-300'
    default:
      return 'border-border/45 bg-sidebar-accent/45 text-muted-foreground'
  }
}

function statusDotClass(status?: string) {
  switch (status) {
    case 'running': return 'bg-blue-500'
    case 'completed': return 'bg-emerald-500'
    case 'failed': return 'bg-red-500'
    case 'aborted':
    case 'missed':
    case 'skipped_overlap':
      return 'bg-amber-500'
    default:
      return 'bg-muted-foreground/35'
  }
}
