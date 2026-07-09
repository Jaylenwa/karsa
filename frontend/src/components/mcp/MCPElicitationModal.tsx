import { useEffect, useMemo, useState } from 'react'
import { AlertTriangle, ExternalLink, X } from 'lucide-react'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { ResolveMCPElicitation } from '@/wailsjs/go/app/App'
import { cn } from '@/utils/cn'
import { useToast } from '@/contexts/ToastContext'
import { useTranslation } from 'react-i18next'

interface MCPElicitationEvent {
  id: string
  server: string
  mode: 'form' | 'url'
  message: string
  url?: string
  host?: string
  elicitationId?: string
  requestedSchema?: Record<string, unknown> | number[] | string
}

interface NormalizedMCPElicitationEvent extends Omit<MCPElicitationEvent, 'requestedSchema'> {
  requestedSchema?: Record<string, unknown>
}

interface SchemaProperty {
  type?: string | string[]
  title?: string
  description?: string
  enum?: unknown[]
  default?: unknown
}

export function MCPElicitationModal() {
  const { t } = useTranslation('common')
  const toast = useToast()
  const [request, setRequest] = useState<NormalizedMCPElicitationEvent | null>(null)
  const [values, setValues] = useState<Record<string, unknown>>({})
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    const dispose = EventsOn('mcp:elicitation_request', (event: MCPElicitationEvent) => {
      const normalized = { ...event, requestedSchema: normalizeSchema(event?.requestedSchema) }
      setRequest(normalized)
      setValues(defaultValues(normalized.requestedSchema))
    })
    return () => dispose()
  }, [])

  const fields = useMemo(() => schemaFields(request?.requestedSchema), [request?.requestedSchema])

  const resolve = async (action: 'accept' | 'decline' | 'cancel') => {
    if (!request) return
    setSubmitting(true)
    try {
      const result = await ResolveMCPElicitation(request.id, action, action === 'accept' ? values : {})
      if (result?.success === false) {
        toast.error(String(result.error || t('mcp.resolveFailed')))
        return
      }
      setRequest(null)
      setValues({})
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('mcp.resolveFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  if (!request) return null

  const isURL = request.mode === 'url'

  return (
    <div className="fixed inset-0 z-[80] flex items-center justify-center bg-black/35 px-4">
      <div className="w-full max-w-lg overflow-hidden rounded-2xl border border-border/50 bg-background shadow-2xl">
        <div className="flex items-start justify-between gap-4 border-b border-border/35 px-5 py-4">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              {isURL ? <ExternalLink className="h-4 w-4 text-amber-500" /> : <AlertTriangle className="h-4 w-4 text-sidebar-foreground/50" />}
              <h2 className="truncate text-sm font-semibold text-sidebar-foreground">{t('mcp.requestFrom', { server: request.server })}</h2>
            </div>
            <p className="mt-1 text-xs leading-5 text-sidebar-foreground/50">{request.message || t('mcp.needsInput')}</p>
          </div>
          <button onClick={() => void resolve('cancel')} disabled={submitting} className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-sidebar-foreground/45 hover:bg-sidebar-accent hover:text-sidebar-foreground disabled:opacity-50">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="max-h-[60vh] overflow-y-auto px-5 py-4">
          {isURL ? (
            <div className="rounded-xl border border-amber-500/20 bg-amber-500/5 p-4">
              <div className="text-xs font-semibold uppercase tracking-wide text-amber-500/90">{t('mcp.externalAuthorization')}</div>
              <div className="mt-2 text-sm text-sidebar-foreground">{t('mcp.openSiteQuestion', { host: request.host || t('mcp.thisSite') })}</div>
              {request.url && <div className="mt-2 break-all font-mono text-xs leading-5 text-sidebar-foreground/45">{request.url}</div>}
            </div>
          ) : fields.length > 0 ? (
            <div className="space-y-3">
              {fields.map((field) => (
                <ElicitationField
                  key={field.name}
                  name={field.name}
                  property={field.property}
                  required={field.required}
                  value={values[field.name]}
                  onChange={(value) => setValues((prev) => ({ ...prev, [field.name]: value }))}
                />
              ))}
            </div>
          ) : (
            <div className="rounded-xl border border-border/35 bg-sidebar/35 p-4 text-sm text-sidebar-foreground/60">
              {t('mcp.confirmRequest')}
            </div>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-border/35 px-5 py-4">
          <button onClick={() => void resolve('decline')} disabled={submitting} className="h-9 px-3 rounded-xl border border-border/45 text-sm font-semibold text-sidebar-foreground/65 hover:bg-sidebar-accent/50 disabled:opacity-50">
            {t('mcp.decline')}
          </button>
          <button onClick={() => void resolve('accept')} disabled={submitting} className={cn('h-9 px-4 rounded-xl text-sm font-semibold disabled:opacity-50', isURL ? 'bg-amber-500 text-white hover:bg-amber-500/90' : 'bg-sidebar-accent text-sidebar-foreground hover:bg-sidebar-accent/80')}>
            {isURL ? t('mcp.openBrowser') : t('mcp.submit')}
          </button>
        </div>
      </div>
    </div>
  )
}

function ElicitationField({ name, property, required, value, onChange }: { name: string; property: SchemaProperty; required: boolean; value: unknown; onChange: (value: unknown) => void }) {
  const { t } = useTranslation('common')
  const label = property.title || name
  const type = normalizedType(property.type)

  return (
    <label className="block space-y-1.5">
      <span className="flex items-center gap-1 text-xs font-medium text-sidebar-foreground/65">
        {label}
        {required && <span className="text-amber-500">*</span>}
      </span>
      {property.description && <span className="block text-xs leading-5 text-sidebar-foreground/40">{property.description}</span>}
      {Array.isArray(property.enum) && property.enum.length > 0 ? (
        <select value={String(value ?? '')} onChange={(event) => onChange(coerceValue(event.target.value, type))} className="h-10 w-full rounded-xl border border-border/40 bg-sidebar px-3 text-sm text-sidebar-foreground focus:outline-none focus:border-border/70">
          <option value="">{t('mcp.select')}</option>
          {property.enum.map((item) => <option key={String(item)} value={String(item)}>{String(item)}</option>)}
        </select>
      ) : type === 'boolean' ? (
        <button type="button" onClick={() => onChange(!Boolean(value))} className={cn('h-9 rounded-xl px-3 text-sm font-semibold', value ? 'bg-emerald-500/10 text-emerald-500' : 'bg-sidebar-accent text-sidebar-foreground/55')}>
          {value ? t('mcp.enabled') : t('mcp.disabled')}
        </button>
      ) : (
        <input
          value={String(value ?? '')}
          type={type === 'number' || type === 'integer' ? 'number' : 'text'}
          onChange={(event) => onChange(coerceValue(event.target.value, type))}
          className="h-10 w-full rounded-xl border border-border/40 bg-sidebar px-3 text-sm text-sidebar-foreground focus:outline-none focus:border-border/70"
        />
      )}
    </label>
  )
}

function schemaFields(schema?: Record<string, unknown>) {
  const properties = (schema?.properties && typeof schema.properties === 'object' ? schema.properties : {}) as Record<string, SchemaProperty>
  const required = new Set(Array.isArray(schema?.required) ? schema.required.map(String) : [])
  return Object.entries(properties).map(([name, property]) => ({ name, property, required: required.has(name) }))
}

function normalizeSchema(schema: MCPElicitationEvent['requestedSchema']): Record<string, unknown> | undefined {
  if (!schema) return undefined
  if (typeof schema === 'string') {
    try {
      const parsed = JSON.parse(schema)
      return parsed && typeof parsed === 'object' ? parsed : undefined
    } catch {
      return undefined
    }
  }
  if (Array.isArray(schema)) {
    try {
      const text = new TextDecoder().decode(new Uint8Array(schema))
      const parsed = JSON.parse(text)
      return parsed && typeof parsed === 'object' ? parsed : undefined
    } catch {
      return undefined
    }
  }
  return schema
}

function defaultValues(schema?: Record<string, unknown>): Record<string, unknown> {
  const result: Record<string, unknown> = {}
  for (const field of schemaFields(schema)) {
    if (field.property.default !== undefined) {
      result[field.name] = field.property.default
    } else if (normalizedType(field.property.type) === 'boolean') {
      result[field.name] = false
    } else {
      result[field.name] = ''
    }
  }
  return result
}

function normalizedType(type?: string | string[]): string {
  if (Array.isArray(type)) return type.find((item) => item !== 'null') || 'string'
  return type || 'string'
}

function coerceValue(value: string, type: string): unknown {
  if (type === 'number') return value === '' ? undefined : Number(value)
  if (type === 'integer') return value === '' ? undefined : Math.trunc(Number(value))
  return value
}
