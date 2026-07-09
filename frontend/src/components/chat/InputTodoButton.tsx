import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import { Circle, CircleCheck, ListChecks, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { getFloatingMenuPosition } from '@/utils/floatingMenuPosition'
import type { TodoItem } from '@/services/types'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'

interface InputTodoButtonProps {
  todos: TodoItem[]
}

export function InputTodoButton({ todos }: InputTodoButtonProps) {
  const { t } = useTranslation('chat')
  const [open, setOpen] = useState(false)
  const anchorRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const autoShownRef = useRef(false)
  const keyedTodos = useMemo(
    () => todos.map((todo, index) => ({ key: todoKey(todo, index), todo })),
    [todos],
  )
  const activeCount = useMemo(
    () => todos.filter((todo) => todo.status !== 'completed' && todo.status !== 'cancelled').length,
    [todos],
  )
  const hasActiveTodos = activeCount > 0

  const toggle = useCallback(() => setOpen((value) => !value), [])

  // Auto-reveal the popup the first time tasks appear. It stays open until the
  // user dismisses it themselves (clicking the button again or clicking away).
  useEffect(() => {
    if (autoShownRef.current) return
    if (todos.length === 0) return
    autoShownRef.current = true
    setOpen(true)
  }, [todos.length])

  // Close on outside click or Escape while open.
  useEffect(() => {
    if (!open) return
    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target as Node | null
      if (!target) return
      if (anchorRef.current?.contains(target)) return
      if (menuRef.current?.contains(target)) return
      setOpen(false)
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    window.addEventListener('mousedown', handlePointerDown)
    window.addEventListener('keydown', handleKeyDown)
    return () => {
      window.removeEventListener('mousedown', handlePointerDown)
      window.removeEventListener('keydown', handleKeyDown)
    }
  }, [open])

  if (todos.length === 0) return null

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        onClick={toggle}
        className={cn(
          'group relative inline-flex h-8 items-center gap-[7px] rounded-md px-[6px] text-[13px] font-normal leading-[18px] text-[#606060] transition-colors hover:bg-[#f5f5f5] hover:text-[#3f3f3f] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2f7dff]/20',
        )}
        aria-label={t('todoProgress.open')}
        aria-expanded={open}
      >
        <span className="relative inline-flex h-[16px] w-[16px] shrink-0 items-center justify-center">
          <ListChecks
            className="relative z-[1] h-[16px] w-[16px] text-[#8c8c8c] transition-colors group-hover:text-[#747474]"
            strokeWidth={1.9}
          />
        </span>
        <span className="relative inline-block whitespace-nowrap pr-[6px]">
          {t('todoProgress.title')}
          {hasActiveTodos && (
            <span
              className={cn('todo-active-dot absolute right-0 top-[1px]', open && 'todo-active-dot-idle')}
              aria-hidden="true"
            />
          )}
        </span>
      </button>
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {open && (
            <AnimatedFloatingMenu
              ref={menuRef}
              className="fixed z-[9999] w-fit max-w-[min(460px,calc(100vw-24px))] rounded-[14px] border border-[#dedede] bg-white px-[12px] py-[8px] shadow-[0_10px_28px_rgba(15,23,42,0.10)]"
              style={getFloatingMenuPosition(anchorRef.current, {
                estimatedHeight: Math.min(180, 16 + todos.length * 28),
                estimatedWidth: 420,
                gap: 6,
              })}
            >
              <div className="max-h-[184px] max-w-full overflow-y-auto pr-1">
                {keyedTodos.map(({ key, todo }) => (
                  <InputTodoItem key={key} todo={todo} />
                ))}
              </div>
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  )
}

function InputTodoItem({ todo }: { todo: TodoItem }) {
  return (
    <div
      className={cn(
        'flex min-h-[28px] items-start gap-[9px] py-[2px] text-[14px] font-semibold leading-[22px] text-[#707070]',
        todo.status === 'completed' && 'text-[#8f8f8f]',
        todo.status === 'cancelled' && 'text-[#a5a5a5]',
      )}
    >
      <span className="mt-[3px] flex h-[14px] w-[14px] shrink-0 items-center justify-center">
        <InputTodoStatusIcon status={todo.status} />
      </span>
      <span className={cn('min-w-0 max-w-full flex-1 break-words', todo.status === 'cancelled' && 'line-through')}>
        {todo.content}
      </span>
    </div>
  )
}

function InputTodoStatusIcon({ status }: { status: TodoItem['status'] }) {
  switch (status) {
    case 'completed':
      return <CircleCheck className="h-[14px] w-[14px] text-[#9a9a9a]" strokeWidth={2.2} />
    case 'in_progress':
      return <span className="h-[14px] w-[14px] rounded-full border-2 border-[#a6a6a6]/35 border-t-[#4d4d4d] animate-spin" />
    case 'cancelled':
      return <X className="h-[14px] w-[14px] text-[#a5a5a5]" strokeWidth={2.2} />
    case 'pending':
    default:
      return <Circle className="h-[14px] w-[14px] text-[#2b2b2b]" strokeWidth={2.2} />
  }
}

function todoKey(todo: TodoItem, index: number) {
  return `${todo.content.trim().toLowerCase().replace(/\s+/g, ' ').slice(0, 96)}:${todo.status}:${index}`
}
