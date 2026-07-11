import { useState, useRef, useEffect, useMemo } from 'react'
import { Archive, CalendarClock, Download, ExternalLink, FileText, Info, Pencil, Sparkles, MessageSquare, Settings, MessageSquarePlus, Folder, FolderOpen, FolderInput, Plus, Smartphone, Trash2, X, Pin, PinOff, Search } from 'lucide-react'
import type { app as appModels } from '@/wailsjs/go/models'
import { motion, AnimatePresence } from 'motion/react'
import type { ChatInfo, ProjectInfo } from '@/services/types'
import { getProjectInstructions, saveProjectInstructions } from '@/services/api'
import { cn } from '@/utils/cn'
import type { RuntimePlatform } from '@/utils/platform'
import { displayPathLabel } from '@/utils/pathDisplay'
import { ScrollArea } from '../ui/scroll-area'
import { ConfirmDialog } from '../ui/confirm-dialog'
import { Tooltip } from '../ui/tooltip'
import { useTranslation } from 'react-i18next'
import { FileManagerPanel, type FileManagerRoot } from './FileManagerPanel'
import { toggleTitlebarMaximise } from '@/utils/windowControls'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'

interface SidebarProps {
  chats: ChatInfo[]
  projects: ProjectInfo[]
  activeChatId: string | null
  isChatLoading: (chatId: string) => boolean
  onNewChat: () => void
  onNewProjectSession: (projectId: string, projectPath: string) => void
  onSelectChat: (chatId: string) => void
  onDeleteChat: (chatId: string) => void
  onRenameChat: (chatId: string, title: string) => void
  onToggleChatPinned: (chatId: string, pinned: boolean) => void
  onArchiveChat: (chatId: string) => void
  onDeleteProject: (projectId: string) => void
  onRenameProject: (projectId: string, name: string) => void
  onOpenFileManager: (root: FileManagerRoot) => void
  fileManagerOpen: boolean
  fileManagerRoot: FileManagerRoot | null
  selectedFilePath: string | null
  onOpenFile: (filePath: string) => void
  onAddFileToChat: (filePath: string) => void
  onCloseFileManager: () => void
  onClickSkills: () => void
  onClickAutomations: () => void
  onClickPhoneControl: () => void
  imChatId?: string
  onClickSettings: () => void
  updateInfo?: appModels.UpdateInfo | null
  onOpenUpdatePage?: () => void
  isSkillPanelOpen?: boolean
  isAutomationPanelOpen?: boolean
  platform?: RuntimePlatform
}

type FloatingMenuPosition = { x: number; y: number }
type ChatSearchResult = {
  chat: ChatInfo
  title: string
  projectLabel?: string
  updatedAtMs: number
}

function menuPositionBelowButton(rect: DOMRect, menuWidth: number, menuHeight: number): FloatingMenuPosition {
  const gap = 8
  const padding = 8
  const belowY = rect.bottom + gap
  const aboveY = rect.top - menuHeight - gap
  const fitsBelow = belowY + menuHeight <= window.innerHeight - padding
  const maxX = Math.max(padding, window.innerWidth - menuWidth - padding)
  const maxY = Math.max(padding, window.innerHeight - menuHeight - padding)
  const x = Math.min(
    Math.max(padding, rect.left),
    maxX,
  )
  const y = Math.min(
    Math.max(padding, fitsBelow ? belowY : aboveY),
    maxY,
  )
  return { x, y }
}

function normalizeSearchText(value: string) {
  return value.trim().toLowerCase()
}

function chatUpdatedAtMs(chat: ChatInfo) {
  const updated = new Date(chat.updatedAt || chat.createdAt || 0).getTime()
  return Number.isFinite(updated) ? updated : 0
}

export function Sidebar({
  chats,
  projects,
  activeChatId,
  isChatLoading,
  onNewChat,
  onNewProjectSession,
  onSelectChat,
  onDeleteChat,
  onRenameChat,
  onToggleChatPinned,
  onArchiveChat,
  onDeleteProject,
  onRenameProject,
  onOpenFileManager,
  fileManagerOpen,
  fileManagerRoot,
  selectedFilePath,
  onOpenFile,
  onAddFileToChat,
  onCloseFileManager,
  onClickSkills,
  onClickAutomations,
  onClickPhoneControl,
  imChatId,
  onClickSettings,
  updateInfo,
  onOpenUpdatePage,
  isSkillPanelOpen = false,
  isAutomationPanelOpen = false,
  platform = 'unknown',
}: SidebarProps) {
  const { t } = useTranslation('chat')
  const [openMenuId, setOpenMenuId] = useState<string | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null)
  const [deleteProjectTarget, setDeleteProjectTarget] = useState<string | null>(null)
  const [renameTarget, setRenameTarget] = useState<{ type: 'chat'; id: string; name: string } | { type: 'project'; id: string; name: string } | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [menuPos, setMenuPos] = useState<FloatingMenuPosition | null>(null)
  const [expandedProjectIds, setExpandedProjectIds] = useState<Set<string>>(() => {
    const stored = localStorage.getItem('sidebar-expanded-project-ids')
    if (stored) {
      try {
        const arr = JSON.parse(stored) as string[]
        if (Array.isArray(arr)) return new Set(arr)
      } catch { /* ignore */ }
    }
    return new Set<string>()
  })
  const [pinnedExpanded, setPinnedExpanded] = useState(() => localStorage.getItem('sidebar-pinned-expanded') !== 'false')
  const [projectsExpanded, setProjectsExpanded] = useState(() => localStorage.getItem('sidebar-projects-expanded') !== 'false')
  const [chatsExpanded, setChatsExpanded] = useState(() => localStorage.getItem('sidebar-chats-expanded') !== 'false')
  const [instructionsTarget, setInstructionsTarget] = useState<ProjectInfo | null>(null)
  const [instructionsValue, setInstructionsValue] = useState('')
  const [instructionsPath, setInstructionsPath] = useState('')
  const [instructionsLoading, setInstructionsLoading] = useState(false)
  const [instructionsSaving, setInstructionsSaving] = useState(false)
  const [instructionsError, setInstructionsError] = useState('')
  const [searchOpen, setSearchOpen] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [searchSelectedIndex, setSearchSelectedIndex] = useState(0)
  const [updateDialogOpen, setUpdateDialogOpen] = useState(false)
  const searchInputRef = useRef<HTMLInputElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)

  // The single IM ("手机操控") chat has its own first-class nav entry, so it is
  // filtered out of the normal recent/pinned/search lists to avoid duplication.
  const visibleChats = useMemo(() => chats.filter((c) => !c.archivedAt && c.id !== imChatId), [chats, imChatId])
  const projectLabelById = useMemo(() => {
    return projects.reduce<Record<string, string>>((acc, project) => {
      acc[project.id] = displayPathLabel(project.name, project.path)
      return acc
    }, {})
  }, [projects])
  const searchResults = useMemo<ChatSearchResult[]>(() => {
    const query = normalizeSearchText(searchQuery)
    return visibleChats
      .map((chat) => {
        const title = chat.title || t('untitled')
        const projectLabel = chat.projectId ? projectLabelById[chat.projectId] : undefined
        return {
          chat,
          title,
          projectLabel,
          updatedAtMs: chatUpdatedAtMs(chat),
        }
      })
      .filter((item) => {
        if (!query) return true
        return normalizeSearchText(`${item.title} ${item.projectLabel || ''}`).includes(query)
      })
      .sort((a, b) => b.updatedAtMs - a.updatedAtMs)
      .slice(0, 9)
  }, [projectLabelById, searchQuery, t, visibleChats])
  const projectSessions = visibleChats.filter((c) => c.sessionType === 'project' && !c.pinnedAt)
  const pinnedSessions = chats
    .filter((c) => Boolean(c.pinnedAt) && !c.archivedAt && c.id !== imChatId)
    .sort((a, b) => new Date(b.pinnedAt || 0).getTime() - new Date(a.pinnedAt || 0).getTime())
  const chatSessions = visibleChats.filter((c) => c.sessionType !== 'project' && !c.pinnedAt)

  // Group project sessions by projectId
  const sessionsByProject = projectSessions.reduce<Record<string, ChatInfo[]>>((acc, chat) => {
    const pid = chat.projectId || '__orphan__'
    if (!acc[pid]) acc[pid] = []
    acc[pid].push(chat)
    return acc
  }, {})

  // Auto-expand when active chat changes
  useEffect(() => {
    if (activeChatId) {
      const activeChat = chats.find((c) => c.id === activeChatId)
      if (activeChat) {
        if (activeChat.pinnedAt) {
          setPinnedExpanded(true)
          localStorage.setItem('sidebar-pinned-expanded', 'true')
        } else if (activeChat.sessionType === 'project' && activeChat.projectId) {
          setExpandedProjectIds((prev) => {
            if (prev.has(activeChat.projectId!)) return prev
            const next = new Set(prev)
            next.add(activeChat.projectId!)
            localStorage.setItem('sidebar-expanded-project-ids', JSON.stringify([...next]))
            return next
          })
          setProjectsExpanded(true)
          localStorage.setItem('sidebar-projects-expanded', 'true')
        } else {
          setChatsExpanded(true)
          localStorage.setItem('sidebar-chats-expanded', 'true')
        }
      }
    }
  }, [activeChatId, chats])

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      const target = e.target as Element
      if (
        menuRef.current &&
        !menuRef.current.contains(target) &&
        !target.closest('[data-sidebar-menu-trigger]')
      ) {
        setOpenMenuId(null)
        setMenuPos(null)
      }
    }
    if (openMenuId) {
      document.addEventListener('mousedown', handleClickOutside)
    }
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [openMenuId])

  useEffect(() => {
    if (!searchOpen) return

    const frame = window.requestAnimationFrame(() => {
      searchInputRef.current?.focus()
      searchInputRef.current?.select()
    })
    return () => window.cancelAnimationFrame(frame)
  }, [searchOpen])

  useEffect(() => {
    if (!searchOpen) return
    setSearchSelectedIndex(0)
  }, [searchOpen, searchQuery])

  useEffect(() => {
    if (searchSelectedIndex < searchResults.length) return
    setSearchSelectedIndex(Math.max(0, searchResults.length - 1))
  }, [searchResults.length, searchSelectedIndex])

  useEffect(() => {
    const handleGlobalKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setSearchOpen(true)
      }
    }

    window.addEventListener('keydown', handleGlobalKeyDown)
    return () => window.removeEventListener('keydown', handleGlobalKeyDown)
  }, [])

  const handleRename = (chat: ChatInfo) => {
    setRenameTarget({ type: 'chat', id: chat.id, name: chat.title || '' })
    setRenameValue(chat.title || '')
    setOpenMenuId(null)
    setMenuPos(null)
  }

  const handleProjectRename = (project: ProjectInfo) => {
    const projectLabel = displayPathLabel(project.name, project.path)
    setRenameTarget({ type: 'project', id: project.id, name: projectLabel })
    setRenameValue(projectLabel)
    setOpenMenuId(null)
    setMenuPos(null)
  }

  const handleTogglePinned = (chat: ChatInfo) => {
    onToggleChatPinned(chat.id, !chat.pinnedAt)
    setOpenMenuId(null)
    setMenuPos(null)
  }

  const handleArchive = (chat: ChatInfo) => {
    onArchiveChat(chat.id)
    setOpenMenuId(null)
    setMenuPos(null)
  }

  const closeSearch = () => {
    setSearchOpen(false)
    setSearchQuery('')
    setSearchSelectedIndex(0)
  }

  const selectSearchResult = (result: ChatSearchResult) => {
    closeSearch()
    onSelectChat(result.chat.id)
  }

  const openProjectInstructions = async (project: ProjectInfo) => {
    setOpenMenuId(null)
    setMenuPos(null)
    setInstructionsTarget(project)
    setInstructionsValue('')
    setInstructionsPath('')
    setInstructionsError('')
    setInstructionsLoading(true)
    try {
      const result = await getProjectInstructions(project.id)
      if (!result.success) {
        setInstructionsError(t('projectInstructions.loadFailed'))
        return
      }
      setInstructionsValue(result.content || '')
      setInstructionsPath(result.path || '')
    } catch {
      setInstructionsError(t('projectInstructions.loadFailed'))
    } finally {
      setInstructionsLoading(false)
    }
  }

  const closeProjectInstructions = (force = false) => {
    if (instructionsSaving && !force) return
    setInstructionsTarget(null)
    setInstructionsValue('')
    setInstructionsPath('')
    setInstructionsError('')
  }

  const saveInstructions = async () => {
    if (!instructionsTarget || instructionsSaving) return
    setInstructionsSaving(true)
    setInstructionsError('')
    try {
      const result = await saveProjectInstructions(instructionsTarget.id, instructionsValue)
      if (!result.success) {
        setInstructionsError(t('projectInstructions.saveFailed'))
        return
      }
      closeProjectInstructions(true)
    } catch {
      setInstructionsError(t('projectInstructions.saveFailed'))
    } finally {
      setInstructionsSaving(false)
    }
  }

  const closeRenameDialog = () => {
    setRenameTarget(null)
    setRenameValue('')
  }

  const projectInstructionsPath = instructionsTarget
    ? instructionsPath || `${instructionsTarget.path}/.karsa/AGENTS.md`
    : ''
  const reserveMacTitlebarSpace = platform === 'darwin'

  const handleRenameSubmit = () => {
    const nextName = renameValue.trim()
    if (!renameTarget || !nextName) {
      return
    }

    if (renameTarget.type === 'chat') {
      onRenameChat(renameTarget.id, nextName)
    } else {
      onRenameProject(renameTarget.id, nextName)
    }
    closeRenameDialog()
  }

  const renderChatItem = (chat: ChatInfo, compact?: boolean) => (
    <div
      key={chat.id}
      className={cn(
        'group relative flex w-full min-w-0 items-center gap-2 rounded-lg px-3 transition-all duration-200 cursor-pointer',
        'py-1.5',
        activeChatId === chat.id
          ? 'bg-sidebar-accent text-foreground'
          : 'hover:bg-sidebar-accent text-sidebar-foreground/70 hover:text-sidebar-foreground'
      )}
      onClick={() => onSelectChat(chat.id)}
    >
      <MessageSquare className={cn(
        'shrink-0 transition-colors',
        compact ? 'w-3.5 h-3.5' : 'w-4 h-4',
        isChatLoading(chat.id) && 'text-blue-500 animate-pulse',
        activeChatId === chat.id ? 'text-blue-500' : 'text-sidebar-foreground/50'
      )} />
      {(() => {
        const title = chat.title || ''
        const displayTitle = title || t('untitled')
        return (
          <Tooltip
            content={displayTitle}
            position="right"
            containerClassName={cn('min-w-0 flex-1 font-medium', compact ? 'text-[13px]' : 'text-sm')}
          >
            <span className='block min-w-0 flex-1 truncate'>
              {displayTitle}
            </span>
          </Tooltip>
        )
      })()}
      <div
        className={cn(
          'pointer-events-none flex w-0 shrink-0 items-center gap-0.5 overflow-hidden rounded-md bg-sidebar-accent opacity-0 transition-[width,margin-left,opacity] duration-150 ease-out',
          'group-hover:ml-1 group-hover:opacity-100 group-hover:pointer-events-auto group-focus-within:ml-1 group-focus-within:opacity-100 group-focus-within:pointer-events-auto',
          compact
            ? 'group-hover:w-[42px] group-focus-within:w-[42px]'
            : 'group-hover:w-[50px] group-focus-within:w-[50px]',
          openMenuId === chat.id && (
            compact
              ? 'ml-1 w-[42px] opacity-100 pointer-events-auto'
              : 'ml-1 w-[50px] opacity-100 pointer-events-auto'
          )
        )}
      >
        <div className='relative shrink-0'>
          <button
            data-sidebar-menu-trigger
            onClick={(e) => {
              e.stopPropagation()
              if (openMenuId === chat.id) {
                setOpenMenuId(null)
                setMenuPos(null)
              } else {
                const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
                const menuH = 164
                setMenuPos(menuPositionBelowButton(rect, 136, menuH))
                setOpenMenuId(chat.id)
              }
            }}
            className={cn(
              'pointer-events-auto flex items-center justify-center rounded text-sidebar-foreground/60 transition-colors hover:bg-sidebar hover:text-sidebar-foreground',
              compact ? 'w-5 h-5' : 'w-6 h-6'
            )}
          >
            <span className={cn(compact ? 'text-xs' : 'text-sm')}>⋮</span>
          </button>
          <AnimatePresence>
            {openMenuId === chat.id && menuPos && (
              <AnimatedFloatingMenu
                ref={menuRef}
                style={{ left: menuPos.x, top: menuPos.y, zIndex: 9999 }}
                className='fixed w-max min-w-[136px] overflow-hidden rounded-lg border border-zinc-200 bg-white py-1 text-zinc-800 shadow-lg'
              >
                <button
                  onClick={(e) => {
                    e.stopPropagation()
                    handleTogglePinned(chat)
                  }}
                  className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100'
                >
                  {chat.pinnedAt ? (
                    <PinOff className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                  ) : (
                    <Pin className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                  )}
                  <span>{chat.pinnedAt ? t('unpin') : t('pin')}</span>
                </button>
                <button
                  onClick={(e) => {
                    e.stopPropagation()
                    handleRename(chat)
                  }}
                  className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100'
                >
                  <Pencil className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                  <span>{t('rename')}</span>
                </button>
                <button
                  onClick={(e) => {
                    e.stopPropagation()
                    handleArchive(chat)
                  }}
                  className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100'
                >
                  <Archive className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                  <span>{t('archive')}</span>
                </button>
                <button
                  onClick={(e) => {
                    e.stopPropagation()
                    setDeleteTarget(chat.id)
                    setOpenMenuId(null)
                    setMenuPos(null)
                  }}
                  className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm text-red-500 transition-colors hover:bg-red-50'
                >
                  <Trash2 className='h-3.5 w-3.5 shrink-0' />
                  <span>{t('delete')}</span>
                </button>
              </AnimatedFloatingMenu>
            )}
          </AnimatePresence>
        </div>
        <Tooltip content={t('fileManager.manageFiles')} position='top'>
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onOpenFileManager({ type: 'session', id: chat.id, title: chat.title || t('untitled') })
            }}
            className={cn(
              'pointer-events-auto flex items-center justify-center rounded text-sidebar-foreground/60 transition-colors hover:bg-sidebar hover:text-sidebar-foreground',
              compact ? 'w-5 h-5' : 'w-6 h-6'
            )}
            aria-label={t('fileManager.manageFiles')}
          >
            <FolderInput className={cn(compact ? 'h-3.5 w-3.5' : 'h-4 w-4')} />
          </button>
        </Tooltip>
      </div>
    </div>
  )

  return (
    <aside className='relative w-full bg-sidebar flex flex-col h-full shrink-0 overflow-hidden'>
      <AnimatePresence initial={false} mode="wait">
      {fileManagerOpen && fileManagerRoot ? (
          <motion.div
            key="file-manager"
            className="h-full min-h-0"
            initial={{ opacity: 0, x: 18 }}
            animate={{ opacity: 1, x: 0 }}
            exit={{ opacity: 0, x: 18 }}
            transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
          >
            <FileManagerPanel
              root={fileManagerRoot}
              open={fileManagerOpen}
              selectedFilePath={selectedFilePath}
              onOpenFile={onOpenFile}
              onAddFileToChat={onAddFileToChat}
              onClose={onCloseFileManager}
            />
          </motion.div>
        ) : (
          <motion.div
            key="sidebar-main"
            className="flex h-full min-h-0 flex-col"
            initial={{ opacity: 0, x: -18 }}
            animate={{ opacity: 1, x: 0 }}
            exit={{ opacity: 0, x: -18 }}
            transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
          >
      {reserveMacTitlebarSpace && (
        <div
          className='drag-region h-[44px] shrink-0'
          onDoubleClick={() => void toggleTitlebarMaximise()}
        />
      )}
      <div className='flex min-h-0 flex-1 flex-col px-3'>
        <div className='space-y-px pt-0'>
          <button
            onClick={onNewChat}
            className='group w-full justify-start gap-3 px-3 py-2 text-sm font-medium flex items-center text-foreground hover:bg-sidebar-accent/80 rounded-lg transition-colors'
          >
            <div className='relative w-4 h-4'>
              <MessageSquarePlus className='w-4 h-4 text-sidebar-foreground/45 transition-colors group-hover:text-sidebar-foreground/70' />
            </div>
            {t('newChat')}
          </button>

          <button
            onClick={() => setSearchOpen(true)}
            className='group w-full justify-start gap-3 px-3 py-2 text-sm font-medium flex items-center text-foreground hover:bg-sidebar-accent/80 rounded-lg transition-colors'
          >
            <Search className='w-4 h-4 text-sidebar-foreground/45 transition-colors group-hover:text-sidebar-foreground/70' strokeWidth={2} />
            {t('search.title')}
          </button>

          <button
            onClick={onClickSkills}
            className={cn(
              'group w-full justify-start gap-3 px-3 py-2 text-sm font-medium flex items-center rounded-lg transition-colors',
              isSkillPanelOpen
                ? 'bg-sidebar-accent text-foreground'
                : 'text-foreground hover:bg-sidebar-accent/80'
            )}
          >
            <Sparkles className={cn(
              'w-4 h-4 transition-colors',
              isSkillPanelOpen ? 'text-blue-600' : 'text-sidebar-foreground/45 group-hover:text-sidebar-foreground/70'
            )} />
            {t('skills')}
          </button>

          <button
            onClick={onClickAutomations}
            className={cn(
              'group w-full justify-start gap-3 px-3 py-2 text-sm font-medium flex items-center rounded-lg transition-colors',
              isAutomationPanelOpen
                ? 'bg-sidebar-accent text-foreground'
                : 'text-foreground hover:bg-sidebar-accent/80'
            )}
          >
            <CalendarClock className={cn(
              'w-4 h-4 transition-colors',
              isAutomationPanelOpen ? 'text-blue-600' : 'text-sidebar-foreground/45 group-hover:text-sidebar-foreground/70'
            )} />
            {t('automation')}
          </button>

          <button
            onClick={onClickPhoneControl}
            className={cn(
              'group w-full justify-start gap-3 px-3 py-2 text-sm font-medium flex items-center rounded-lg transition-colors',
              imChatId && activeChatId === imChatId
                ? 'bg-sidebar-accent text-foreground'
                : 'text-foreground hover:bg-sidebar-accent/80'
            )}
          >
            <Smartphone className={cn(
              'w-4 h-4 transition-colors',
              imChatId && activeChatId === imChatId ? 'text-blue-600' : 'text-sidebar-foreground/45 group-hover:text-sidebar-foreground/70'
            )} />
            {t('mobileControl')}
          </button>
        </div>

        {/* Expandable sections */}
        <ScrollArea className='flex-1 -mx-2 px-2 mt-4'>
          <div className='space-y-2'>
            {/* Pinned section */}
            <AnimatePresence initial={false}>
              {pinnedSessions.length > 0 && (
                <motion.div
                  initial={{ opacity: 0, height: 0, overflow: 'hidden' }}
                  animate={{ opacity: 1, height: 'auto', overflow: 'visible' }}
                  exit={{ opacity: 0, height: 0, overflow: 'hidden' }}
                  transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
                >
                  <button
                    onClick={() => { const v = !pinnedExpanded; setPinnedExpanded(v); localStorage.setItem('sidebar-pinned-expanded', String(v)) }}
                    className='w-full flex items-center justify-between px-3 py-2 text-sm font-medium text-sidebar-foreground hover:bg-sidebar-accent/50 rounded-lg transition-colors'
                  >
                    <span>{t('pinned')}</span>
                    <svg
                      className={cn('w-4 h-4 text-sidebar-foreground/40 transition-transform duration-200', pinnedExpanded ? 'rotate-90' : '')}
                      fill='none'
                      stroke='currentColor'
                      viewBox='0 0 24 24'
                    >
                      <path strokeLinecap='round' strokeLinejoin='round' strokeWidth={2} d='M9 5l7 7-7 7' />
                    </svg>
                  </button>
                  <AnimatePresence initial={false}>
                    {pinnedExpanded && (
                      <motion.div
                        initial={{ opacity: 0, height: 0, overflow: 'hidden' }}
                        animate={{ opacity: 1, height: 'auto', overflow: 'visible' }}
                        exit={{ opacity: 0, height: 0, overflow: 'hidden' }}
                        transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
                      >
                        <div className='mt-1 space-y-0.5'>
                          {pinnedSessions.map((chat, index) => (
                            <motion.div
                              key={chat.id}
                              initial={{ opacity: 0, x: -10 }}
                              animate={{ opacity: 1, x: 0 }}
                              transition={{ duration: 0.15, delay: index * 0.02, ease: [0.4, 0, 0.2, 1] }}
                            >
                              {renderChatItem(chat)}
                            </motion.div>
                          ))}
                        </div>
                      </motion.div>
                    )}
                  </AnimatePresence>
                </motion.div>
              )}
            </AnimatePresence>

            {/* Projects section */}
            <div>
              <button
                onClick={() => { const v = !projectsExpanded; setProjectsExpanded(v); localStorage.setItem('sidebar-projects-expanded', String(v)) }}
                className='w-full flex items-center justify-between px-3 py-2 text-sm font-medium text-sidebar-foreground hover:bg-sidebar-accent/50 rounded-lg transition-colors'
              >
                <span>{t('projects')}</span>
                <svg
                  className={cn('w-4 h-4 text-sidebar-foreground/40 transition-transform duration-200', projectsExpanded ? 'rotate-90' : '')}
                  fill='none'
                  stroke='currentColor'
                  viewBox='0 0 24 24'
                >
                  <path strokeLinecap='round' strokeLinejoin='round' strokeWidth={2} d='M9 5l7 7-7 7' />
                </svg>
              </button>
              <AnimatePresence initial={false}>
                {projectsExpanded && (
                  <motion.div
                    initial={{ opacity: 0, height: 0, overflow: 'hidden' }}
                    animate={{ opacity: 1, height: 'auto', overflow: 'visible' }}
                    exit={{ opacity: 0, height: 0, overflow: 'hidden' }}
                    transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
                  >
                    <div className='mt-1 space-y-0.5'>
                      {projects.length > 0 ? (
                        projects.map((project, index) => {
                          const sessions = sessionsByProject[project.id] || []
                          const isExpanded = expandedProjectIds.has(project.id)
                          const projectLabel = displayPathLabel(project.name, project.path)
                          return (
                            <motion.div
                              key={project.id}
                              initial={{ opacity: 0, x: -10 }}
                              animate={{ opacity: 1, x: 0 }}
                              transition={{ duration: 0.15, delay: index * 0.02, ease: [0.4, 0, 0.2, 1] }}
                            >
                              <div
                                className={cn(
                                  'group flex items-center gap-2 px-3 py-1.5 rounded-lg transition-all duration-200 text-sidebar-foreground/70 hover:text-sidebar-foreground hover:bg-sidebar-accent cursor-pointer'
                                )}
                                onClick={() => setExpandedProjectIds((prev) => {
                                  const next = new Set(prev)
                                  if (next.has(project.id)) {
                                    next.delete(project.id)
                                  } else {
                                    next.add(project.id)
                                  }
                                  localStorage.setItem('sidebar-expanded-project-ids', JSON.stringify([...next]))
                                  return next
                                })}
                              >
                                <div className='flex items-center gap-2 flex-1 min-w-0'>
                                  {isExpanded ? (
                                    <FolderOpen className='w-4 h-4 shrink-0 transition-colors text-sidebar-foreground/40' />
                                  ) : (
                                    <Folder className='w-4 h-4 shrink-0 transition-colors text-sidebar-foreground/40' />
                                  )}
                                  <Tooltip content={project.path || projectLabel} position='right' containerClassName='min-w-0'>
                                    <span className='text-sm font-medium truncate pointer-events-none'>
                                      {projectLabel}
                                    </span>
                                  </Tooltip>
                                </div>
                                <Tooltip content={t('newSessionInProject', { name: projectLabel })} position='top'>
                                  <button
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      onNewProjectSession(project.id, project.path);
                                    }}
                                    className='shrink-0 w-6 h-6 flex items-center justify-center rounded-md hover:bg-sidebar-accent text-sidebar-foreground/60 hover:text-sidebar-foreground transition-all opacity-0 group-hover:opacity-100'
                                  >
                                    <Plus className='w-3.5 h-3.5' />
                                  </button>
                                </Tooltip>
                                <div className='relative shrink-0'>
                                  <button
                                    data-sidebar-menu-trigger
                                    onClick={(e) => {
                                      e.stopPropagation()
                                      if (openMenuId === project.id) {
                                        setOpenMenuId(null)
                                        setMenuPos(null)
                                      } else {
                                        const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
                                        const menuH = 124
                                        const menuW = 132
                                        setMenuPos(menuPositionBelowButton(rect, menuW, menuH))
                                        setOpenMenuId(project.id)
                                      }
                                    }}
                                    className='shrink-0 w-6 h-6 flex items-center justify-center rounded-md hover:bg-sidebar-accent text-sidebar-foreground/60 hover:text-sidebar-foreground transition-all opacity-0 group-hover:opacity-100'
                                  >
                                    <span className='text-sm'>⋮</span>
                                  </button>
                                  <AnimatePresence>
                                    {openMenuId === project.id && menuPos && (
                                      <AnimatedFloatingMenu
                                        ref={menuRef}
                                        style={{ left: menuPos.x, top: menuPos.y, zIndex: 9999 }}
                                        className='fixed w-max min-w-[132px] overflow-hidden rounded-lg border border-zinc-200 bg-white py-1 text-zinc-800 shadow-lg'
                                      >
                                        <button
                                          onClick={(e) => {
                                            e.stopPropagation()
                                            void openProjectInstructions(project)
                                          }}
                                          className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100'
                                        >
                                          <FileText className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                                          <span>{t('projectInstructions.menu')}</span>
                                        </button>
                                        <button
                                          onClick={(e) => {
                                            e.stopPropagation()
                                            handleProjectRename(project)
                                          }}
                                          className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100'
                                        >
                                          <Pencil className='h-3.5 w-3.5 shrink-0 text-zinc-500' />
                                          <span>{t('rename')}</span>
                                        </button>
                                        <button
                                          onClick={(e) => {
                                            e.stopPropagation()
                                            setDeleteProjectTarget(project.id)
                                            setOpenMenuId(null)
                                            setMenuPos(null)
                                          }}
                                          className='flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm text-red-500 transition-colors hover:bg-red-50'
                                        >
                                          <Trash2 className='h-3.5 w-3.5 shrink-0' />
                                          <span>{t('delete')}</span>
                                        </button>
                                      </AnimatedFloatingMenu>
                                    )}
                                  </AnimatePresence>
                                </div>
                              </div>
                              <AnimatePresence initial={false}>
                                {isExpanded && (
                                  <motion.div
                                    initial={{ opacity: 0, height: 0, overflow: 'hidden' }}
                                    animate={{ opacity: 1, height: 'auto', overflow: 'visible' }}
                                    exit={{ opacity: 0, height: 0, overflow: 'hidden' }}
                                    transition={{ duration: 0.18, ease: [0.4, 0, 0.2, 1] }}
                                  >
                                    <div className='ml-2 pl-2 space-y-0.5 mt-0'>
                                      {sessions.length > 0 ? (
                                        sessions.map((session) => renderChatItem(session, true))
                                      ) : (
                                        <div className='text-[11px] text-sidebar-foreground/30 px-2 py-1'>
                                          {t('noSessions')}
                                        </div>
                                      )}
                                    </div>
                                  </motion.div>
                                )}
                              </AnimatePresence>
                            </motion.div>
                          )
                        })
                      ) : (
                        <div className='flex flex-col items-center justify-center py-6 text-sidebar-foreground/30'>
                          <Folder className='w-6 h-6 mb-2' />
                          <span className='text-xs'>{t('noProjects')}</span>
                        </div>
                      )}
                    </div>
                  </motion.div>
                )}
              </AnimatePresence>
            </div>

            {/* Chats section */}
            <div>
              <button
                onClick={() => { const v = !chatsExpanded; setChatsExpanded(v); localStorage.setItem('sidebar-chats-expanded', String(v)) }}
                className='w-full flex items-center justify-between px-3 py-2 text-sm font-medium text-sidebar-foreground hover:bg-sidebar-accent/50 rounded-lg transition-colors'
              >
                <span>{t('chats')}</span>
                <svg
                  className={cn('w-4 h-4 text-sidebar-foreground/40 transition-transform duration-200', chatsExpanded ? 'rotate-90' : '')}
                  fill='none'
                  stroke='currentColor'
                  viewBox='0 0 24 24'
                >
                  <path strokeLinecap='round' strokeLinejoin='round' strokeWidth={2} d='M9 5l7 7-7 7' />
                </svg>
              </button>
              <AnimatePresence initial={false}>
                {chatsExpanded && (
                  <motion.div
                    initial={{ opacity: 0, height: 0, overflow: 'hidden' }}
                    animate={{ opacity: 1, height: 'auto', overflow: 'visible' }}
                    exit={{ opacity: 0, height: 0, overflow: 'hidden' }}
                    transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
                  >
                    <div className='mt-1 space-y-0.5'>
                      {chatSessions.length > 0 ? (
                        chatSessions.map((chat, index) => (
                          <motion.div
                            key={chat.id}
                            initial={{ opacity: 0, x: -10 }}
                            animate={{ opacity: 1, x: 0 }}
                            transition={{ duration: 0.15, delay: index * 0.02, ease: [0.4, 0, 0.2, 1] }}
                          >
                            {renderChatItem(chat)}
                          </motion.div>
                        ))
                      ) : (
                        <div className='flex flex-col items-center justify-center py-6 text-sidebar-foreground/30'>
                          <MessageSquare className='w-6 h-6 mb-2' />
                          <span className='text-xs'>{t('noChats')}</span>
                        </div>
                      )}
                    </div>
                  </motion.div>
                )}
              </AnimatePresence>
            </div>
          </div>
        </ScrollArea>

        <div className='flex items-center gap-1 py-2 shrink-0'>
          <button
            onClick={onClickSettings}
            className='min-w-0 flex-1 justify-start gap-2 px-3 py-2.5 text-sm font-medium flex items-center text-sidebar-foreground/70 hover:text-sidebar-foreground hover:bg-sidebar-accent/50 rounded-lg transition-colors'
          >
            <Settings className='w-4 h-4' />
            {t('settings')}
          </button>
          {updateInfo?.available && (
            <button
              type='button'
              onClick={() => setUpdateDialogOpen(true)}
              className='mr-2 inline-flex h-7 shrink-0 items-center gap-1 rounded-full bg-blue-500/10 px-2.5 text-xs font-semibold text-blue-500 transition-colors hover:bg-blue-500/20'
              title={t('update.availableTitle', { version: updateInfo.latestVersion })}
            >
              <Download className='h-3.5 w-3.5' />
              {t('update.badge')}
            </button>
          )}
        </div>
      </div>
          </motion.div>
        )}
      </AnimatePresence>

      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('deleteTitle')}
        description={t('deleteDescription')}
        onConfirm={() => {
          if (deleteTarget) onDeleteChat(deleteTarget)
          setDeleteTarget(null)
        }}
        onCancel={() => setDeleteTarget(null)}
      />

      <AnimatePresence>
        {updateDialogOpen && updateInfo && (
          <>
            <motion.div
              className='fixed inset-0 z-[9998] bg-black/25 backdrop-blur-[1px]'
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              onClick={() => setUpdateDialogOpen(false)}
            />
            <div className='pointer-events-none fixed inset-0 z-[9999] flex items-center justify-center p-4'>
              <motion.div
                role='dialog'
                aria-modal='true'
                className='pointer-events-auto w-full max-w-[460px] rounded-2xl border border-border/70 bg-background p-5 shadow-[0_24px_80px_rgba(15,23,42,0.22)]'
                initial={{ opacity: 0, y: 12, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 8, scale: 0.98 }}
              >
                <div className='flex items-start justify-between gap-4'>
                  <div>
                    <div className='flex items-center gap-2'>
                      <span className='flex h-8 w-8 items-center justify-center rounded-lg bg-blue-500/10 text-blue-500'><Download className='h-4 w-4' /></span>
                      <h2 className='text-base font-semibold text-foreground'>{t('update.title')}</h2>
                    </div>
                    <p className='mt-3 text-sm text-muted-foreground'>
                      {t('update.version', { current: updateInfo.currentVersion, latest: updateInfo.latestVersion })}
                    </p>
                  </div>
                  <button type='button' onClick={() => setUpdateDialogOpen(false)} className='rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'>
                    <X className='h-4 w-4' />
                  </button>
                </div>
                {updateInfo.releaseNotes && (
                  <div className='mt-4 max-h-52 overflow-auto whitespace-pre-wrap rounded-xl bg-muted/50 p-3 text-sm leading-6 text-foreground/80'>
                    {updateInfo.releaseNotes}
                  </div>
                )}
                <div className='mt-5 flex justify-end gap-2'>
                  <button type='button' onClick={() => setUpdateDialogOpen(false)} className='h-9 rounded-lg px-3 text-sm font-medium text-muted-foreground hover:bg-muted'>
                    {t('update.later')}
                  </button>
                  <button type='button' onClick={onOpenUpdatePage} className='inline-flex h-9 items-center gap-2 rounded-lg bg-blue-500 px-4 text-sm font-semibold text-white hover:bg-blue-600'>
                    {t('update.download')} <ExternalLink className='h-3.5 w-3.5' />
                  </button>
                </div>
              </motion.div>
            </div>
          </>
        )}
      </AnimatePresence>

      <ConfirmDialog
        open={deleteProjectTarget !== null}
        title={t('deleteProjectTitle')}
        description={t('deleteProjectDescription')}
        onConfirm={() => {
          if (deleteProjectTarget) onDeleteProject(deleteProjectTarget)
          setDeleteProjectTarget(null)
        }}
        onCancel={() => setDeleteProjectTarget(null)}
      />

      <AnimatePresence>
        {renameTarget && (
          <>
            <motion.div
              className="fixed inset-0 z-[9998] bg-black/20 backdrop-blur-[1px]"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
              onClick={closeRenameDialog}
            />
            <div className="fixed inset-0 z-[9999] flex items-center justify-center p-4 pointer-events-none">
              <motion.div
                role="dialog"
                aria-modal="true"
                aria-labelledby="rename-dialog-title"
                className="pointer-events-auto w-full max-w-[360px] rounded-xl border border-border/80 bg-background p-4 shadow-[0_20px_60px_rgba(15,23,42,0.18)]"
                initial={{ opacity: 0, y: 10, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 8, scale: 0.98 }}
                transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
              >
                <div className="space-y-1">
                  <h2 id="rename-dialog-title" className="text-sm font-semibold text-foreground">
                    {renameTarget.type === 'project' ? t('renameProjectTitle') : t('renameChatTitle')}
                  </h2>
                  <p className="text-xs leading-5 text-muted-foreground">
                    {renameTarget.type === 'project' ? t('renameProjectDescription') : t('renameChatDescription')}
                  </p>
                </div>
                <input
                  type="text"
                  value={renameValue}
                  onChange={(event) => setRenameValue(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === 'Escape') closeRenameDialog()
                  }}
                  className="mt-4 h-10 w-full rounded-lg border border-border bg-background px-3 text-sm text-foreground outline-none transition-colors placeholder:text-muted-foreground/50 focus:border-blue-400 focus:ring-2 focus:ring-blue-500/15"
                  placeholder={t('renamePlaceholder')}
                  autoFocus
                />
                <div className="mt-4 flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={closeRenameDialog}
                    className="h-8 rounded-lg px-3 text-xs font-semibold text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                  >
                    {t('renameCancel')}
                  </button>
                  <button
                    type="button"
                    onClick={handleRenameSubmit}
                    disabled={!renameValue.trim()}
                    className="h-8 rounded-lg bg-foreground px-3 text-xs font-semibold text-background transition-colors hover:bg-foreground/90 disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    {t('renameSave')}
                  </button>
                </div>
              </motion.div>
            </div>
          </>
        )}
      </AnimatePresence>

      <AnimatePresence>
        {searchOpen && (
          <>
            <motion.div
              className="fixed inset-0 z-[9998] bg-black/12 backdrop-blur-[1px]"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.14, ease: [0.4, 0, 0.2, 1] }}
              onClick={closeSearch}
            />
            <div className="fixed inset-0 z-[9999] flex items-start justify-center px-4 pt-[min(18vh,150px)] pointer-events-none">
              <motion.div
                role="dialog"
                aria-modal="true"
                aria-label={t('search.title')}
                className="pointer-events-auto flex max-h-[min(68vh,520px)] w-full max-w-[704px] flex-col overflow-hidden rounded-[22px] border border-black/[0.06] bg-white shadow-[0_24px_70px_rgba(15,23,42,0.18)]"
                initial={{ opacity: 0, y: 10, scale: 0.985 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 8, scale: 0.985 }}
                transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
              >
                <div className="flex h-[68px] items-center gap-3 px-5">
                  <Search className="h-5 w-5 shrink-0 text-zinc-400" strokeWidth={1.9} />
                  <input
                    ref={searchInputRef}
                    value={searchQuery}
                    onChange={(event) => setSearchQuery(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === 'Escape') {
                        event.preventDefault()
                        closeSearch()
                      } else if (event.key === 'ArrowDown') {
                        event.preventDefault()
                        setSearchSelectedIndex((index) => Math.min(Math.max(0, searchResults.length - 1), index + 1))
                      } else if (event.key === 'ArrowUp') {
                        event.preventDefault()
                        setSearchSelectedIndex((index) => Math.max(0, index - 1))
                      } else if (event.key === 'Enter') {
                        event.preventDefault()
                        const result = searchResults[searchSelectedIndex]
                        if (result) selectSearchResult(result)
                      }
                    }}
                    className="h-full min-w-0 flex-1 bg-transparent text-[17px] font-medium text-zinc-900 outline-none placeholder:text-zinc-400"
                    placeholder={t('search.placeholder')}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
                  <div className="px-4 pb-2 text-[12px] font-semibold text-zinc-400">
                    {searchQuery.trim() ? t('search.results') : t('search.recent')}
                  </div>
                  {searchResults.length > 0 ? (
                    <div className="space-y-0.5">
                      {searchResults.map((result, index) => {
                        const selected = index === searchSelectedIndex
                        return (
                          <button
                            key={result.chat.id}
                            type="button"
                            onClick={() => selectSearchResult(result)}
                            onMouseEnter={() => setSearchSelectedIndex(index)}
                            className={cn(
                              'flex h-10 w-full items-center gap-3 rounded-xl px-4 text-left transition-colors',
                              selected ? 'bg-zinc-100 text-zinc-950' : 'text-zinc-700 hover:bg-zinc-50 hover:text-zinc-950'
                            )}
                          >
                            <span className="min-w-0 flex-1 truncate text-[14px] font-semibold">
                              {result.title}
                            </span>
                            {result.projectLabel && (
                              <span className="max-w-[160px] truncate text-[12px] font-medium text-zinc-400">
                                {result.projectLabel}
                              </span>
                            )}
                          </button>
                        )
                      })}
                    </div>
                  ) : (
                    <div className="flex h-28 flex-col items-center justify-center gap-2 text-zinc-400">
                      <Search className="h-5 w-5" strokeWidth={1.8} />
                      <span className="text-sm font-medium">{t('search.noResults')}</span>
                    </div>
                  )}
                </div>
              </motion.div>
            </div>
          </>
        )}
      </AnimatePresence>

      <AnimatePresence>
        {instructionsTarget && (
          <>
            <motion.div
              className="fixed inset-0 z-[9998] bg-black/20 backdrop-blur-[1px]"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
              onClick={() => closeProjectInstructions()}
            />
            <div className="fixed inset-0 z-[9999] flex items-center justify-center p-4 pointer-events-none">
              <motion.div
                role="dialog"
                aria-modal="true"
                aria-labelledby="project-instructions-title"
                className="pointer-events-auto flex h-[min(78vh,640px)] w-full max-w-[860px] flex-col rounded-xl border border-border/80 bg-background shadow-[0_20px_60px_rgba(15,23,42,0.18)]"
                initial={{ opacity: 0, y: 10, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 8, scale: 0.98 }}
                transition={{ duration: 0.18, ease: [0.16, 1, 0.3, 1] }}
              >
                <div className="flex items-center gap-3 border-b border-border/70 px-5 py-4">
                  <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-sidebar-accent text-sidebar-foreground/70">
                    <FileText className="h-4 w-4" />
                  </div>
                  <div className="flex min-w-0 flex-1 items-center gap-2">
                    <h2 id="project-instructions-title" className="text-sm font-semibold text-foreground">
                      {t('projectInstructions.title')}
                    </h2>
                    <Tooltip
                      content={projectInstructionsPath
                        ? t('projectInstructions.tooltipWithPath', { path: projectInstructionsPath })
                        : t('projectInstructions.tooltip')}
                      position="bottom"
                    >
                      <span
                        role="button"
                        tabIndex={0}
                        aria-label={t('projectInstructions.tooltip')}
                        className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground/55 transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-border"
                      >
                        <Info className="h-3.5 w-3.5" />
                      </span>
                    </Tooltip>
                  </div>
                  <button
                    type="button"
                    onClick={() => closeProjectInstructions()}
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-40"
                    disabled={instructionsSaving}
                    aria-label={t('projectInstructions.close')}
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
                <div className="flex min-h-0 flex-1 flex-col">
                  {instructionsError && (
                    <div className="mx-5 mt-4 rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-600">
                      {instructionsError}
                    </div>
                  )}
                  <textarea
                    value={instructionsValue}
                    onChange={(event) => setInstructionsValue(event.target.value)}
                    disabled={instructionsLoading || instructionsSaving}
                    spellCheck={false}
                    className="min-h-0 flex-1 resize-none border-0 bg-transparent px-8 py-6 font-mono text-sm leading-6 text-foreground outline-none transition-colors placeholder:text-muted-foreground/50 disabled:opacity-60"
                    placeholder={instructionsLoading ? t('projectInstructions.loading') : '# Project Instructions'}
                  />
                </div>
                <div className="flex items-center justify-end gap-2 border-t border-border/70 px-5 py-4">
                    <button
                      type="button"
                      onClick={() => closeProjectInstructions()}
                      disabled={instructionsSaving}
                      className="h-9 rounded-lg px-3 text-xs font-semibold text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-40"
                    >
                      {t('projectInstructions.cancel')}
                    </button>
                    <button
                      type="button"
                      onClick={() => void saveInstructions()}
                      disabled={instructionsLoading || instructionsSaving}
                      className="h-9 min-w-[92px] rounded-lg bg-foreground px-4 text-xs font-semibold text-background transition-colors hover:bg-foreground/90 disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      {instructionsSaving ? t('projectInstructions.saving') : t('projectInstructions.save')}
                    </button>
                </div>
              </motion.div>
            </div>
          </>
        )}
      </AnimatePresence>
    </aside>
  )
}
