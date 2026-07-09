import { memo, useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import type { CSSProperties, MouseEvent as ReactMouseEvent, ReactNode } from 'react'
import { AlertCircle, ArrowLeft, ChevronRight, Copy, Eye, EyeOff, FilePlus, Folder, FolderOpen, FolderPlus, Loader2, MessageSquarePlus, MoreHorizontal, Pencil, RefreshCw, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { listProjectFiles, listSessionFiles, onFileTreeChanged, renameLocalFile, revealLocalFile, startFileTreeWatch, stopFileTreeWatch, trashLocalFile, createLocalFile, createLocalDirectory } from '@/services/api'
import type { FileTreeChangeEvent, FileTreeEntry } from '@/services/types'
import { ClipboardSetText } from '@/wailsjs/runtime/runtime'
import { cn } from '@/utils/cn'
import { getFileIconMeta } from '@/utils/fileIcons'
import { getBrowserPlatform, getRuntimePlatform, type RuntimePlatform } from '@/utils/platform'
import { ScrollArea } from '../ui/scroll-area'
import { ConfirmDialog } from '../ui/confirm-dialog'
import { Tooltip } from '../ui/tooltip'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'

export type FileManagerRoot =
  | { type: 'project'; id: string; title: string }
  | { type: 'session'; id: string; title: string }

interface FileManagerPanelProps {
  root: FileManagerRoot | null
  open: boolean
  selectedFilePath: string | null
  onOpenFile: (filePath: string) => void
  onAddFileToChat: (filePath: string) => void
  onClose: () => void
}

interface DirectoryState {
  files: FileTreeEntry[]
  loading: boolean
  error: string | null
  loaded: boolean
  absRoot?: string
}

interface ContextMenuState {
  entry: FileTreeEntry
  x: number
  y: number
}

interface FloatingMenuPosition {
  x: number
  y: number
}

const ROOT_PATH = ''
const FILE_TREE_REFRESH_DEBOUNCE_MS = 350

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

function isHiddenEntry(entry: FileTreeEntry) {
  return entry.name.startsWith('.')
}

function hasSameTreeShape(previous: FileTreeEntry[] | undefined, next: FileTreeEntry[]) {
  if (!previous || previous.length !== next.length) return false
  return next.every((entry, index) => {
    const oldEntry = previous[index]
    return oldEntry &&
      oldEntry.name === entry.name &&
      oldEntry.path === entry.path &&
      oldEntry.relativePath === entry.relativePath &&
      oldEntry.isDir === entry.isDir
  })
}

function mergeFileEntries(previous: FileTreeEntry[] | undefined, next: FileTreeEntry[]) {
  if (!previous?.length) return next
  if (hasSameTreeShape(previous, next)) return previous

  const previousByPath = new Map(previous.map((entry) => [entry.relativePath, entry]))
  return next.map((entry) => {
    const oldEntry = previousByPath.get(entry.relativePath)
    if (
      oldEntry &&
      oldEntry.name === entry.name &&
      oldEntry.path === entry.path &&
      oldEntry.isDir === entry.isDir &&
      oldEntry.size === entry.size &&
      oldEntry.modTime === entry.modTime
    ) {
      return oldEntry
    }
    return entry
  })
}

function shouldRefreshTreeForOp(op: string) {
  if (!op) return true
  return op.includes('CREATE') || op.includes('REMOVE') || op.includes('RENAME')
}

const FileRow = memo(function FileRow({
  entry,
  depth,
  expanded,
  selected,
  childState,
  onToggle,
  onOpenFile,
  onContextMenu,
}: {
  entry: FileTreeEntry
  depth: number
  expanded: boolean
  selected: boolean
  childState?: DirectoryState
  onToggle: (entry: FileTreeEntry) => void
  onOpenFile: (filePath: string) => void
  onContextMenu: (entry: FileTreeEntry, event: ReactMouseEvent<HTMLButtonElement>) => void
}) {
  const { t } = useTranslation('chat')
  const meta = getFileIconMeta(entry.name)
  const FileIcon = meta.icon

  return (
    <div>
      <Tooltip content={entry.relativePath || entry.name} position="right" containerClassName="block w-full">
        <button
          type="button"
          onClick={() => entry.isDir ? onToggle(entry) : onOpenFile(entry.path)}
          onContextMenu={(event) => {
            if (entry.isDir) return
            onContextMenu(entry, event)
          }}
          className={cn(
            'group flex h-8 w-full items-center gap-1.5 px-2 text-left text-sm transition-colors',
            selected ? 'bg-sidebar-accent text-foreground' : 'text-sidebar-foreground/75 hover:bg-sidebar-accent/70 hover:text-sidebar-foreground'
          )}
          style={{ paddingLeft: 8 + depth * 14 }}
        >
          {entry.isDir ? (
            <ChevronRight className={cn('h-3.5 w-3.5 shrink-0 text-sidebar-foreground/45 transition-transform', expanded && 'rotate-90')} />
          ) : (
            <span className="h-3.5 w-3.5 shrink-0" />
          )}
          {entry.isDir ? (
            expanded ? <FolderOpen className="h-4 w-4 shrink-0 text-amber-500" /> : <Folder className="h-4 w-4 shrink-0 text-amber-500" />
          ) : (
            <FileIcon className="h-4 w-4 shrink-0 text-blue-500" />
          )}
          <span className="min-w-0 flex-1 truncate">{entry.name}</span>
        </button>
      </Tooltip>

      {entry.isDir && expanded && (
        <div>
          {childState?.loading && (
            <div className="flex h-8 items-center gap-2 text-xs text-sidebar-foreground/45" style={{ paddingLeft: 28 + (depth + 1) * 14 }}>
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              {t('fileManager.loading')}
            </div>
          )}
          {childState?.error && (
            <div className="flex min-h-8 items-center gap-2 px-2 text-xs text-red-500" style={{ paddingLeft: 28 + (depth + 1) * 14 }}>
              <AlertCircle className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">{childState.error}</span>
            </div>
          )}
          {childState?.loaded && !childState.loading && !childState.error && childState.files.length === 0 && (
            <div className="flex h-8 items-center text-xs text-sidebar-foreground/35" style={{ paddingLeft: 28 + (depth + 1) * 14 }}>
              {t('fileManager.empty')}
            </div>
          )}
        </div>
      )}
    </div>
  )
})

export function FileManagerPanel({ root, open, selectedFilePath, onOpenFile, onAddFileToChat, onClose }: FileManagerPanelProps) {
  const { t } = useTranslation('chat')
  const [directories, setDirectories] = useState<Record<string, DirectoryState>>({})
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set([ROOT_PATH]))
  const [showHiddenFiles, setShowHiddenFiles] = useState(false)
  const [currentDir, setCurrentDir] = useState<string>(ROOT_PATH)
  const [menuOpen, setMenuOpen] = useState(false)
  const [menuPosition, setMenuPosition] = useState<FloatingMenuPosition | null>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const [contextMenu, setContextMenu] = useState<ContextMenuState | null>(null)
  const [renameTarget, setRenameTarget] = useState<FileTreeEntry | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<FileTreeEntry | null>(null)
  const [createFileTarget, setCreateFileTarget] = useState<string | null>(null)
  const [createFileName, setCreateFileName] = useState('')
  const [createFolderTarget, setCreateFolderTarget] = useState<string | null>(null)
  const [createFolderName, setCreateFolderName] = useState('')
  const [operationError, setOperationError] = useState<string | null>(null)
  const [runtimePlatform, setRuntimePlatform] = useState<RuntimePlatform>(() => getBrowserPlatform())
  const reserveMacTitlebarSpace = runtimePlatform === 'darwin'
  const directoriesRef = useRef(directories)
  const expandedRef = useRef(expanded)
  const contextMenuRef = useRef<HTMLDivElement>(null)

  const rootKey = root ? `${root.type}:${root.id}` : ''

  useEffect(() => {
    getRuntimePlatform().then(setRuntimePlatform)
  }, [])

  useEffect(() => {
    directoriesRef.current = directories
  }, [directories])

  useEffect(() => {
    expandedRef.current = expanded
  }, [expanded])

  const loadDirectory = useCallback(async (relativePath: string, force = false) => {
    if (!root) return
    const path = relativePath || ROOT_PATH
    const existing = directoriesRef.current[path]
    if (!force && (existing?.loading || existing?.loaded)) return
    const refreshInBackground = force && existing?.loaded

    if (!refreshInBackground) {
      setDirectories((prev) => ({
        ...prev,
        [path]: {
          files: prev[path]?.files || [],
          loading: true,
          error: null,
          loaded: prev[path]?.loaded || false,
          absRoot: prev[path]?.absRoot,
        },
      }))
    }

    try {
      const result = root.type === 'project'
        ? await listProjectFiles(root.id, path)
        : await listSessionFiles(root.id, path)
      if (!result.success) {
        throw new Error(result.error || t('fileManager.loadError'))
      }
      setDirectories((prev) => {
        const current = prev[path]
        const nextFiles = mergeFileEntries(current?.files, result.files || [])
        const nextState = {
          files: nextFiles,
          loading: false,
          error: null,
          loaded: true,
          absRoot: result.root,
        }
        if (
          current &&
          current.files === nextFiles &&
          current.loading === nextState.loading &&
          current.error === nextState.error &&
          current.loaded === nextState.loaded &&
          current.absRoot === nextState.absRoot
        ) {
          return prev
        }
        return {
          ...prev,
          [path]: nextState,
        }
      })
    } catch (err) {
      setDirectories((prev) => ({
        ...prev,
        [path]: {
          files: prev[path]?.files || [],
          loading: false,
          error: err instanceof Error ? err.message : t('fileManager.loadError'),
          loaded: false,
        },
      }))
    }
  }, [root, t])

  useEffect(() => {
    setDirectories({})
    setExpanded(new Set([ROOT_PATH]))
    setContextMenu(null)
    setRenameTarget(null)
    setDeleteTarget(null)
    setCreateFileTarget(null)
    setCreateFileName('')
    setCreateFolderTarget(null)
    setCreateFolderName('')
    setOperationError(null)
    setCurrentDir(ROOT_PATH)
    setMenuOpen(false)
    setMenuPosition(null)
  }, [rootKey])

  useEffect(() => {
    if (!menuOpen) return
    const handlePointerDown = (event: MouseEvent) => {
      if (menuRef.current?.contains(event.target as Node)) return
      setMenuOpen(false)
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false)
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [menuOpen])

  useEffect(() => {
    if (!contextMenu) return
    const handlePointerDown = (event: MouseEvent) => {
      if (contextMenuRef.current?.contains(event.target as Node)) return
      setContextMenu(null)
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setContextMenu(null)
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [contextMenu])

  useEffect(() => {
    if (open && root) {
      loadDirectory(ROOT_PATH)
    }
  }, [loadDirectory, open, root])

  useEffect(() => {
    if (!open || !root) return

    const timers = new Map<string, number>()
    const refreshDirectory = (relativeDir: string) => {
      const path = relativeDir || ROOT_PATH
      const existing = directoriesRef.current[path]
      if (!existing?.loaded && !expandedRef.current.has(path)) return

      const pending = timers.get(path)
      if (pending) {
        window.clearTimeout(pending)
      }
      const timer = window.setTimeout(() => {
        timers.delete(path)
        loadDirectory(path, true)
      }, FILE_TREE_REFRESH_DEBOUNCE_MS)
      timers.set(path, timer)
    }

    startFileTreeWatch(root.type, root.id).catch((err) => {
      console.warn('Failed to start file tree watch:', err)
    })

    const dispose = onFileTreeChanged((event: FileTreeChangeEvent) => {
      if (event.rootType !== root.type || event.rootId !== root.id) return
      if (!shouldRefreshTreeForOp(event.op)) return
      refreshDirectory(event.relativeDir)
    })

    return () => {
      dispose()
      timers.forEach((timer) => window.clearTimeout(timer))
      timers.clear()
      stopFileTreeWatch().catch((err) => {
        console.warn('Failed to stop file tree watch:', err)
      })
    }
  }, [loadDirectory, open, root, rootKey])

  const handleToggle = useCallback((entry: FileTreeEntry) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(entry.relativePath)) {
        next.delete(entry.relativePath)
      } else {
        next.add(entry.relativePath)
        loadDirectory(entry.relativePath)
      }
      return next
    })
  }, [loadDirectory])

  const handleRefresh = useCallback(() => {
    setMenuOpen(false)
    const loadedPaths = Object.entries(directoriesRef.current)
      .filter(([, state]) => state.loaded || state.loading)
      .map(([path]) => path)

    if (loadedPaths.length === 0) {
      loadDirectory(ROOT_PATH, true)
      return
    }

    loadedPaths.forEach((path) => loadDirectory(path, true))
  }, [loadDirectory])

  const handleFileContextMenu = useCallback((entry: FileTreeEntry, event: ReactMouseEvent<HTMLButtonElement>) => {
    event.preventDefault()
    event.stopPropagation()
    setMenuOpen(false)
    setOperationError(null)
    const menuWidth = 188
    const menuHeight = 196
    const margin = 6
    setContextMenu({
      entry,
      x: Math.min(event.clientX, Math.max(margin, window.innerWidth - menuWidth - margin)),
      y: Math.min(event.clientY, Math.max(margin, window.innerHeight - menuHeight - margin)),
    })
  }, [])

  const closeContextMenu = useCallback(() => {
    setContextMenu(null)
  }, [])

  const handleRevealFile = useCallback(async (entry: FileTreeEntry) => {
    closeContextMenu()
    const result = await revealLocalFile(entry.path)
    if (!result.success) {
      setOperationError(result.error || t('fileManager.operationFailed'))
    }
  }, [closeContextMenu, t])

  const handleCopyPath = useCallback(async (entry: FileTreeEntry) => {
    closeContextMenu()
    try {
      await ClipboardSetText(entry.path)
    } catch (err) {
      setOperationError(err instanceof Error ? err.message : t('fileManager.operationFailed'))
    }
  }, [closeContextMenu, t])

  const handleAddToChat = useCallback((entry: FileTreeEntry) => {
    closeContextMenu()
    onAddFileToChat(entry.path)
  }, [closeContextMenu, onAddFileToChat])

  const openRenameDialog = useCallback((entry: FileTreeEntry) => {
    closeContextMenu()
    setRenameTarget(entry)
    setRenameValue(entry.name)
    setOperationError(null)
  }, [closeContextMenu])

  const handleRenameSubmit = useCallback(async () => {
    if (!renameTarget) return
    const nextName = renameValue.trim()
    if (!nextName || nextName === renameTarget.name) {
      setRenameTarget(null)
      return
    }
    const result = await renameLocalFile(renameTarget.path, nextName)
    if (!result.success) {
      setOperationError(result.error || t('fileManager.operationFailed'))
      return
    }
    setRenameTarget(null)
  }, [renameTarget, renameValue, t])

  const openDeleteDialog = useCallback((entry: FileTreeEntry) => {
    closeContextMenu()
    setDeleteTarget(entry)
    setOperationError(null)
  }, [closeContextMenu])

  const handleConfirmDelete = useCallback(async () => {
    if (!deleteTarget) return
    const result = await trashLocalFile(deleteTarget.path)
    if (!result.success) {
      setOperationError(result.error || t('fileManager.operationFailed'))
    }
    setDeleteTarget(null)
  }, [deleteTarget, t])

  const handleCreateFileSubmit = useCallback(async () => {
    if (createFileTarget === null) return
    const fileName = createFileName.trim()
    if (!fileName) return
    if (fileName.includes('/') || fileName.includes('\\') || fileName === '..' || fileName.startsWith('.')) {
      setOperationError(t('fileManager.invalidFileName'))
      return
    }
    const absRoot = directories[ROOT_PATH]?.absRoot
    if (!absRoot) {
      setOperationError(t('fileManager.operationFailed'))
      return
    }
    const relDir = createFileTarget === ROOT_PATH ? '' : createFileTarget
    const fullPath = relDir ? `${absRoot}/${relDir}/${fileName}` : `${absRoot}/${fileName}`
    const result = await createLocalFile(fullPath)
    if (!result.success) {
      setOperationError(result.error || t('fileManager.operationFailed'))
      return
    }
    setCreateFileTarget(null)
    setCreateFileName('')
    loadDirectory(createFileTarget === ROOT_PATH ? ROOT_PATH : createFileTarget, true)
  }, [createFileTarget, createFileName, directories, t, loadDirectory])

  const handleCreateFolderSubmit = useCallback(async () => {
    if (createFolderTarget === null) return
    const folderName = createFolderName.trim()
    if (!folderName) return
    if (folderName.includes('/') || folderName.includes('\\') || folderName === '..' || folderName.startsWith('.')) {
      setOperationError(t('fileManager.invalidFolderName'))
      return
    }
    const absRoot = directories[ROOT_PATH]?.absRoot
    if (!absRoot) {
      setOperationError(t('fileManager.operationFailed'))
      return
    }
    const relDir = createFolderTarget === ROOT_PATH ? '' : createFolderTarget
    const fullPath = relDir ? `${absRoot}/${relDir}/${folderName}` : `${absRoot}/${folderName}`
    const result = await createLocalDirectory(fullPath)
    if (!result.success) {
      setOperationError(result.error || t('fileManager.operationFailed'))
      return
    }
    setCreateFolderTarget(null)
    setCreateFolderName('')
    loadDirectory(createFolderTarget === ROOT_PATH ? ROOT_PATH : createFolderTarget, true)
  }, [createFolderTarget, createFolderName, directories, t, loadDirectory])

  const filterFiles = useCallback((files: FileTreeEntry[]) => (
    showHiddenFiles ? files : files.filter((entry) => !isHiddenEntry(entry))
  ), [showHiddenFiles])

  const renderEntries = useCallback((files: FileTreeEntry[], depth = 0): ReactNode => (
    filterFiles(files).map((entry) => {
      const isExpanded = expanded.has(entry.relativePath)
      const childState = directories[entry.relativePath]
      const childFiles = childState?.files ? filterFiles(childState.files) : undefined
      return (
        <div key={entry.relativePath || entry.path}>
          <FileRow
            entry={entry}
            depth={depth}
            expanded={isExpanded}
            selected={!entry.isDir && selectedFilePath === entry.path}
            childState={childState ? { ...childState, files: childFiles || [] } : undefined}
            onToggle={handleToggle}
            onOpenFile={onOpenFile}
            onContextMenu={handleFileContextMenu}
          />
          {entry.isDir && isExpanded && childState?.files && renderEntries(childState.files, depth + 1)}
        </div>
      )
    })
  ), [directories, expanded, filterFiles, handleFileContextMenu, handleToggle, onOpenFile, selectedFilePath])

  const rootState = directories[ROOT_PATH]
  const rootFiles = rootState?.files ? filterFiles(rootState.files) : []
  if (!open || !root) {
    return null
  }

  return (
    <div className="flex h-full min-h-0 flex-col bg-sidebar">
      {reserveMacTitlebarSpace && (
        <div
          className="drag-region h-[44px] shrink-0"
          style={{ '--wails-draggable': 'drag' } as CSSProperties}
        />
      )}
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border/70 px-2">
        <Tooltip content={t('fileManager.backToList')} position="bottom" containerClassName="min-w-0 flex-1">
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-8 w-full min-w-0 items-center gap-2 rounded-md px-1 text-left text-sm font-medium text-sidebar-foreground transition-colors hover:bg-sidebar-accent"
            style={{ '--wails-draggable': 'no-drag' } as CSSProperties}
            aria-label={t('fileManager.backToList')}
          >
            <ArrowLeft className="h-4 w-4 shrink-0" />
            <span className="truncate">{t('fileManager.backToList')}</span>
          </button>
        </Tooltip>
        <div ref={menuRef} className="relative">
          <button
            type="button"
            onClick={(event) => {
              const rect = event.currentTarget.getBoundingClientRect()
              setMenuOpen((open) => {
                if (open) {
                  setMenuPosition(null)
                  return false
                }
                setMenuPosition(menuPositionBelowButton(rect, 148, 184))
                return true
              })
            }}
            className="inline-flex h-8 w-8 items-center justify-center rounded-md text-sidebar-foreground/70 transition-colors hover:bg-sidebar-accent"
            style={{ '--wails-draggable': 'no-drag' } as CSSProperties}
            aria-label={t('fileManager.more')}
          >
            <MoreHorizontal className="h-4 w-4" />
          </button>
          <AnimatePresence>
            {menuOpen && menuPosition && (
              <AnimatedFloatingMenu
                className="fixed z-50 w-max min-w-[148px] overflow-hidden rounded-lg border border-zinc-200 bg-white py-1 text-zinc-800 shadow-lg"
                style={{ left: menuPosition.x, top: menuPosition.y }}
              >
                <button
                  type="button"
                  onClick={handleRefresh}
                  className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100"
                >
                  <span className="inline-flex h-4 w-4 items-center justify-center">
                    <RefreshCw className="h-3.5 w-3.5 text-zinc-500" />
                  </span>
                  <span>{t('fileManager.refresh')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setShowHiddenFiles((value) => !value)
                    setMenuOpen(false)
                  }}
                  className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100"
                >
                  <span className="inline-flex h-4 w-4 items-center justify-center">
                    {showHiddenFiles ? (
                      <EyeOff className="h-3.5 w-3.5 text-zinc-500" />
                    ) : (
                      <Eye className="h-3.5 w-3.5 text-zinc-500" />
                    )}
                  </span>
                  <span>{t('fileManager.showHiddenFiles')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setCreateFileTarget(currentDir)
                    setCreateFileName('')
                    setMenuOpen(false)
                  }}
                  className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100"
                >
                  <span className="inline-flex h-4 w-4 items-center justify-center">
                    <FilePlus className="h-3.5 w-3.5 text-zinc-500" />
                  </span>
                  <span>{t('fileManager.addFile')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setCreateFolderTarget(currentDir)
                    setCreateFolderName('')
                    setMenuOpen(false)
                  }}
                  className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-sm transition-colors hover:bg-zinc-100"
                >
                  <span className="inline-flex h-4 w-4 items-center justify-center">
                    <FolderPlus className="h-3.5 w-3.5 text-zinc-500" />
                  </span>
                  <span>{t('fileManager.newFolder')}</span>
                </button>
              </AnimatedFloatingMenu>
            )}
          </AnimatePresence>
        </div>
      </div>

      <ScrollArea className="min-h-0 flex-1">
        <div className="py-2">
          {operationError && (
            <div className="mx-3 mb-2 flex items-start gap-2 rounded-md border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-500">
              <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span className="min-w-0 break-words">{operationError}</span>
            </div>
          )}
          {rootState?.loading && (
            <div className="flex items-center gap-2 px-3 py-3 text-sm text-sidebar-foreground/50">
              <Loader2 className="h-4 w-4 animate-spin" />
              {t('fileManager.loading')}
            </div>
          )}
          {rootState?.error && (
            <div className="mx-3 mt-2 flex items-start gap-2 rounded-md border border-red-500/20 bg-red-500/10 px-3 py-2 text-sm text-red-500">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span className="min-w-0 break-words">{rootState.error}</span>
            </div>
          )}
          {rootState?.loaded && !rootState.loading && !rootState.error && rootFiles.length === 0 && (
            <div className="px-3 py-8 text-center text-sm text-sidebar-foreground/40">
              {t('fileManager.empty')}
            </div>
          )}
          {rootState?.files && renderEntries(rootState.files)}
        </div>
      </ScrollArea>
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {contextMenu && (
            <AnimatedFloatingMenu
              ref={contextMenuRef}
              className="fixed z-[9999] w-max min-w-[156px] overflow-hidden rounded-lg border border-zinc-200 bg-white py-1 text-sm text-zinc-800 shadow-lg"
              style={{ left: contextMenu.x, top: contextMenu.y }}
            >
              <button type="button" onClick={() => handleRevealFile(contextMenu.entry)} className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left hover:bg-zinc-100">
                <FolderOpen className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                <span>{t('fileManager.revealInFinder')}</span>
              </button>
              <button type="button" onClick={() => handleAddToChat(contextMenu.entry)} className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left hover:bg-zinc-100">
                <MessageSquarePlus className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                <span>{t('fileManager.addToChat')}</span>
              </button>
              <button type="button" onClick={() => handleCopyPath(contextMenu.entry)} className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left hover:bg-zinc-100">
                <Copy className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                <span>{t('fileManager.copyPath')}</span>
              </button>
              <button type="button" onClick={() => openRenameDialog(contextMenu.entry)} className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left hover:bg-zinc-100">
                <Pencil className="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                <span>{t('fileManager.renameFile')}</span>
              </button>
              <button type="button" onClick={() => openDeleteDialog(contextMenu.entry)} className="flex w-full items-center gap-2 whitespace-nowrap px-3 py-2 text-left text-red-500 hover:bg-red-50">
                <Trash2 className="h-3.5 w-3.5 shrink-0" />
                <span>{t('fileManager.deleteFile')}</span>
              </button>
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body
      )}
      {renameTarget && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 z-[10000] flex items-center justify-center bg-black/20">
          <div className="w-[320px] rounded-xl border border-border bg-background p-4 shadow-2xl">
            <div className="mb-3 text-sm font-medium text-foreground">{t('fileManager.renameFile')}</div>
            <input
              autoFocus
              value={renameValue}
              onChange={(event) => setRenameValue(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') handleRenameSubmit()
                if (event.key === 'Escape') setRenameTarget(null)
              }}
              className="h-9 w-full rounded-md border border-border bg-background px-3 text-sm outline-none focus:border-blue-500"
            />
            <div className="mt-4 flex justify-end gap-2">
              <button type="button" onClick={() => setRenameTarget(null)} className="rounded-md px-3 py-1.5 text-sm text-muted-foreground hover:bg-muted">
                {t('fileManager.cancel')}
              </button>
              <button type="button" onClick={handleRenameSubmit} className="rounded-md bg-foreground px-3 py-1.5 text-sm text-background hover:opacity-90">
                {t('fileManager.confirm')}
              </button>
            </div>
          </div>
        </div>,
        document.body
      )}
      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('fileManager.deleteFile')}
        description={t('fileManager.deleteFileDescription', { name: deleteTarget?.name || '' })}
        confirmLabel={t('fileManager.moveToTrash')}
        onConfirm={handleConfirmDelete}
        onCancel={() => setDeleteTarget(null)}
      />
      {createFileTarget !== null && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 z-[10000] flex items-center justify-center bg-black/20">
          <div className="w-[320px] rounded-xl border border-border bg-background p-4 shadow-2xl">
            <div className="mb-3 text-sm font-medium text-foreground">{t('fileManager.addFile')}</div>
            <input
              autoFocus
              value={createFileName}
              onChange={(event) => setCreateFileName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') handleCreateFileSubmit()
                if (event.key === 'Escape') setCreateFileTarget(null)
              }}
              placeholder={t('fileManager.fileNamePlaceholder')}
              className="h-9 w-full rounded-md border border-border bg-background px-3 text-sm outline-none focus:border-blue-500"
            />
            {operationError && (
              <div className="mt-2 text-xs text-red-500">{operationError}</div>
            )}
            <div className="mt-4 flex justify-end gap-2">
              <button type="button" onClick={() => setCreateFileTarget(null)} className="rounded-md px-3 py-1.5 text-sm text-muted-foreground hover:bg-muted">
                {t('fileManager.cancel')}
              </button>
              <button type="button" onClick={handleCreateFileSubmit} className="rounded-md bg-foreground px-3 py-1.5 text-sm text-background hover:opacity-90">
                {t('fileManager.create')}
              </button>
            </div>
          </div>
        </div>,
        document.body
      )}
      {createFolderTarget !== null && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 z-[10000] flex items-center justify-center bg-black/20">
          <div className="w-[320px] rounded-xl border border-border bg-background p-4 shadow-2xl">
            <div className="mb-3 text-sm font-medium text-foreground">{t('fileManager.newFolder')}</div>
            <input
              autoFocus
              value={createFolderName}
              onChange={(event) => setCreateFolderName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') handleCreateFolderSubmit()
                if (event.key === 'Escape') setCreateFolderTarget(null)
              }}
              placeholder={t('fileManager.folderNamePlaceholder')}
              className="h-9 w-full rounded-md border border-border bg-background px-3 text-sm outline-none focus:border-blue-500"
            />
            {operationError && (
              <div className="mt-2 text-xs text-red-500">{operationError}</div>
            )}
            <div className="mt-4 flex justify-end gap-2">
              <button type="button" onClick={() => setCreateFolderTarget(null)} className="rounded-md px-3 py-1.5 text-sm text-muted-foreground hover:bg-muted">
                {t('fileManager.cancel')}
              </button>
              <button type="button" onClick={handleCreateFolderSubmit} className="rounded-md bg-foreground px-3 py-1.5 text-sm text-background hover:opacity-90">
                {t('fileManager.create')}
              </button>
            </div>
          </div>
        </div>,
        document.body
      )}
    </div>
  )
}
