import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  BookmarkPlus,
  Clock,
  CopyPlus,
  Eye,
  GitCompare,
  History,
  Loader2,
  RotateCcw,
  X,
} from 'lucide-react'
import { useCreateBlockNote } from '@blocknote/react'
import { BlockNoteView } from '@blocknote/shadcn'
import { syntaxHighlighter } from '@blocknote/code-block'
import {
  api,
  type DocumentDetail,
  type DocumentRevision,
  type DocumentRevisionSummary,
  type DocumentTreeItem,
} from '@/api/client'
import { Dialog } from '@/components/ui/dialog'
import { DocumentIcon, hasCustomIcon } from '@/components/DocumentIcon'
import { PageLinkContext } from '@/components/PageLinkInline'
import { extractPlainText, kibinotesSchema, parseInitialBlocks } from '@/lib/blocks'
import type { Theme } from '@/hooks/useTheme'
import { cn } from '@/lib/utils'

interface VersionHistoryModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspaceId: string
  currentDoc: DocumentDetail
  treeItems: DocumentTreeItem[]
  theme: Theme
  onRestored: (restoredDoc: DocumentDetail) => void
  onSaveRevisionAsCopy: (rev: DocumentRevision) => Promise<void>
}

interface DiffLine {
  kind: 'same' | 'added' | 'removed'
  text: string
}

function formatRevisionTime(iso: string): { relative: string; exact: string } {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return { relative: iso, exact: iso }
  }
  const diffMs = Date.now() - date.getTime()
  const mins = Math.floor(diffMs / 60_000)
  let relative: string
  if (mins < 1) relative = 'Just now'
  else if (mins < 60) relative = `${mins}m ago`
  else if (mins < 60 * 24) relative = `${Math.floor(mins / 60)}h ago`
  else if (mins < 60 * 24 * 7) relative = `${Math.floor(mins / (60 * 24))}d ago`
  else {
    relative = date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
  }

  const exact = date.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
  return { relative, exact }
}

function reasonBadgeLabel(reason: string, actor?: string): string {
  const userSuffix = actor && reason !== 'api_mcp' ? ` · ${actor}` : ''
  switch (reason) {
    case 'manual':
      return `Snapshot${userSuffix}`
    case 'device_switch':
      return actor ? `Switch · ${actor}` : 'Device switch'
    case 'api_mcp':
      return actor ? `API · ${actor}` : 'API / MCP'
    case 'before_overwrite':
      return `Before overwrite${userSuffix}`
    case 'before_restore':
      return `Before restore${userSuffix}`
    default:
      return `Auto${userSuffix}`
  }
}

function reasonBadgeTone(reason: string): string {
  switch (reason) {
    case 'manual':
      return 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
    case 'before_overwrite':
    case 'before_restore':
      return 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
    case 'api_mcp':
      return 'bg-purple-500/12 text-purple-700 dark:text-purple-300'
    case 'device_switch':
      return 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
    default:
      return 'bg-muted text-muted-foreground'
  }
}

function extractBlockLines(contentJson: string): string[] {
  let parsed: unknown
  try {
    parsed = JSON.parse(contentJson)
  } catch {
    return []
  }
  if (!Array.isArray(parsed)) return []

  const lines: string[] = []
  const visit = (items: unknown[], depth: number) => {
    for (const raw of items) {
      if (!raw || typeof raw !== 'object') continue
      const block = raw as {
        type?: string
        props?: Record<string, unknown>
        content?: unknown
        children?: unknown[]
      }
      const indent = depth > 0 ? '  '.repeat(Math.min(depth, 4)) : ''
      if (block.type === 'divider') {
        lines.push(`${indent}---`)
      } else if (block.type === 'database') {
        lines.push(`${indent}[Inline database]`)
      } else if (block.type === 'childPages') {
        lines.push(`${indent}[Child pages]`)
      } else if (block.content) {
        const text = extractPlainText([{ content: block.content }])
        if (text) {
          const prefix =
            block.type === 'heading'
              ? `${'#'.repeat(Math.min(Math.max(Number(block.props?.level ?? 1), 1), 6))} `
              : block.type === 'bulletListItem'
                ? '• '
                : block.type === 'checkListItem'
                  ? block.props?.checked
                    ? '[x] '
                    : '[ ] '
                  : ''
          lines.push(`${indent}${prefix}${text}`)
        }
      }
      if (Array.isArray(block.children) && block.children.length > 0) {
        visit(block.children, depth + 1)
      }
    }
  }
  visit(parsed, 0)
  return lines
}

// Compute a clean line-level LCS diff comparing `fromLines` (historical revision)
// against `toLines` (current document). Falls back to a simple block diff for
// very large documents to keep UI rendering instant.
function computeLineDiff(fromLines: string[], toLines: string[]): DiffLine[] {
  const m = fromLines.length
  const n = toLines.length
  if (m === 0 && n === 0) return []
  if (m * n > 40_000) {
    return [
      ...fromLines.map((text) => ({ kind: 'removed' as const, text })),
      ...toLines.map((text) => ({ kind: 'added' as const, text })),
    ]
  }

  const dp: Uint16Array[] = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1))
  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      if (fromLines[i] === toLines[j]) {
        dp[i][j] = dp[i + 1][j + 1] + 1
      } else {
        dp[i][j] = dp[i + 1][j] >= dp[i][j + 1] ? dp[i + 1][j] : dp[i][j + 1]
      }
    }
  }

  const out: DiffLine[] = []
  let i = 0
  let j = 0
  while (i < m && j < n) {
    if (fromLines[i] === toLines[j]) {
      out.push({ kind: 'same', text: fromLines[i] })
      i++
      j++
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push({ kind: 'removed', text: fromLines[i] })
      i++
    } else {
      out.push({ kind: 'added', text: toLines[j] })
      j++
    }
  }
  while (i < m) {
    out.push({ kind: 'removed', text: fromLines[i++] })
  }
  while (j < n) {
    out.push({ kind: 'added', text: toLines[j++] })
  }
  return out
}

function RevisionBlockPreview({
  workspaceId,
  docId,
  contentJson,
  treeItems,
  theme,
}: {
  workspaceId: string
  docId: string
  contentJson: string
  treeItems: DocumentTreeItem[]
  theme: Theme
}) {
  const initialContent = useMemo(() => parseInitialBlocks(contentJson), [contentJson])
  const editor = useCreateBlockNote({
    schema: kibinotesSchema,
    initialContent,
    extensions: [syntaxHighlighter],
  })

  const treeById = useMemo(
    () => new Map(treeItems.map((item) => [item.id, item])),
    [treeItems],
  )
  const noop = useCallback(() => {}, [])
  const contextValue = useMemo(
    () => ({
      workspaceId,
      currentDocId: docId,
      isFullWidth: false,
      treeItems,
      treeById,
      onNavigateDoc: noop,
      onCreateChild: noop,
      onTrashChanged: noop,
    }),
    [workspaceId, docId, treeItems, treeById, noop],
  )

  return (
    <div className="kibinotes-editor pointer-events-none select-text">
      <PageLinkContext.Provider value={contextValue}>
        <BlockNoteView
          editor={editor}
          editable={false}
          theme={theme}
          slashMenu={false}
          sideMenu={false}
          formattingToolbar={false}
        />
      </PageLinkContext.Provider>
    </div>
  )
}

export function VersionHistoryModal({
  open,
  onOpenChange,
  workspaceId,
  currentDoc,
  treeItems,
  theme,
  onRestored,
  onSaveRevisionAsCopy,
}: VersionHistoryModalProps) {
  const [revisions, setRevisions] = useState<DocumentRevisionSummary[]>([])
  const [loadingList, setLoadingList] = useState(false)
  const [selectedId, setSelectedId] = useState<string>('current')
  const [selectedDetail, setSelectedDetail] = useState<DocumentRevision | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [viewMode, setViewMode] = useState<'preview' | 'diff'>('preview')
  const [creatingSnapshot, setCreatingSnapshot] = useState(false)
  const [restoring, setRestoring] = useState(false)
  const [copying, setCopying] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const loadList = useCallback(async () => {
    if (!workspaceId || !currentDoc.id) return
    setLoadingList(true)
    setError(null)
    try {
      const res = await api.documents.listRevisions(workspaceId, currentDoc.id)
      setRevisions(res.revisions)
      setSelectedId((prev) => {
        if (prev === 'current') {
          return res.revisions[0]?.id ?? 'current'
        }
        return res.revisions.some((r) => r.id === prev)
          ? prev
          : (res.revisions[0]?.id ?? 'current')
      })
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load version history.')
    } finally {
      setLoadingList(false)
    }
  }, [workspaceId, currentDoc.id])

  useEffect(() => {
    if (!open) return
    setSelectedId('current')
    setSelectedDetail(null)
    setViewMode('preview')
    void loadList()
  }, [open, loadList])

  useEffect(() => {
    if (!open) return
    if (selectedId === 'current') {
      setSelectedDetail(null)
      setLoadingDetail(false)
      return
    }
    let cancelled = false
    setLoadingDetail(true)
    setError(null)
    api.documents
      .getRevision(workspaceId, currentDoc.id, selectedId)
      .then((rev) => {
        if (!cancelled) {
          setSelectedDetail(rev)
          setLoadingDetail(false)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load revision.')
          setLoadingDetail(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [open, workspaceId, currentDoc.id, selectedId])

  const handleSaveManualSnapshot = async () => {
    if (creatingSnapshot) return
    setCreatingSnapshot(true)
    setError(null)
    try {
      const created = await api.documents.createRevision(workspaceId, currentDoc.id)
      setRevisions((prev) => [created, ...prev])
      setSelectedId(created.id)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save snapshot.')
    } finally {
      setCreatingSnapshot(false)
    }
  }

  const handleRestore = async () => {
    if (!selectedDetail || restoring) return
    setRestoring(true)
    setError(null)
    try {
      const restored = await api.documents.restoreRevision(
        workspaceId,
        currentDoc.id,
        selectedDetail.id,
      )
      onRestored(restored)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to restore revision.')
    } finally {
      setRestoring(false)
    }
  }

  const handleSaveAsCopy = async () => {
    if (!selectedDetail || copying) return
    setCopying(true)
    setError(null)
    try {
      await onSaveRevisionAsCopy(selectedDetail)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create copy.')
    } finally {
      setCopying(false)
    }
  }

  const isViewingCurrent = selectedId === 'current'
  const activeTitle = isViewingCurrent ? currentDoc.title : (selectedDetail?.title ?? '')
  const activeIcon = isViewingCurrent ? currentDoc.icon : (selectedDetail?.icon ?? '')
  const activeContentJson = isViewingCurrent
    ? currentDoc.contentJson
    : (selectedDetail?.contentJson ?? '[]')

  const diffLines = useMemo(() => {
    if (isViewingCurrent || !selectedDetail) return []
    const revLines = [
      `Title: ${selectedDetail.title || 'Untitled'}`,
      ...extractBlockLines(selectedDetail.contentJson),
    ]
    const curLines = [
      `Title: ${currentDoc.title || 'Untitled'}`,
      ...extractBlockLines(currentDoc.contentJson),
    ]
    return computeLineDiff(revLines, curLines)
  }, [isViewingCurrent, selectedDetail, currentDoc.title, currentDoc.contentJson])

  const diffStats = useMemo(() => {
    let added = 0
    let removed = 0
    for (const line of diffLines) {
      if (line.kind === 'added') added++
      else if (line.kind === 'removed') removed++
    }
    return { added, removed }
  }, [diffLines])

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      hideHeader
      className="h-[82vh] max-w-5xl overflow-hidden p-0"
    >
      <div className="flex min-h-0 flex-1 flex-col">
        {/* Top bar */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-border/70 px-4 py-3">
          <div className="flex min-w-0 items-center gap-2">
            <History className="size-4 shrink-0 text-muted-foreground" />
            <h2 className="truncate text-[14px] font-semibold text-foreground">
              Version history
            </h2>
            <span className="hidden truncate text-[12px] text-muted-foreground sm:inline">
              — {currentDoc.title || 'Untitled'}
            </span>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <button
              type="button"
              disabled={creatingSnapshot}
              onClick={() => void handleSaveManualSnapshot()}
              className="inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-2.5 py-1.5 text-[12.5px] font-medium text-foreground transition-colors hover:bg-accent disabled:opacity-50 cursor-pointer"
            >
              {creatingSnapshot ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <BookmarkPlus className="size-3.5" />
              )}
              Save snapshot
            </button>
            <button
              type="button"
              aria-label="Close version history"
              onClick={() => onOpenChange(false)}
              className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <X className="size-4" />
            </button>
          </div>
        </div>

        {error && (
          <div className="shrink-0 border-b border-destructive/25 bg-destructive/10 px-4 py-2 text-[12.5px] text-destructive">
            {error}
          </div>
        )}

        {/* Split body */}
        <div className="flex min-h-0 flex-1 flex-col md:flex-row">
          {/* Revision timeline sidebar */}
          <aside className="flex max-h-[210px] w-full shrink-0 flex-col border-b border-border/70 bg-muted/20 md:max-h-none md:w-[272px] md:border-b-0 md:border-r">
            <div className="flex items-center justify-between px-3.5 pb-1.5 pt-3 text-[11px] font-medium uppercase tracking-[0.05em] text-muted-foreground/75">
              <span>Snapshots</span>
              <span>{revisions.length}</span>
            </div>

            <div className="min-h-0 flex-1 space-y-0.5 overflow-y-auto px-2 pb-3">
              {/* Pinned Current Version */}
              <button
                type="button"
                onClick={() => {
                  setSelectedId('current')
                  setViewMode('preview')
                }}
                className={cn(
                  'w-full rounded-md px-2.5 py-2 text-left transition-colors cursor-pointer',
                  isViewingCurrent
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[13px] font-medium text-foreground">
                    Current version
                  </span>
                  <span className="rounded bg-muted px-1.5 py-0.5 text-[10.5px] font-medium text-muted-foreground">
                    v{currentDoc.version}
                  </span>
                </div>
                <div className="mt-0.5 truncate text-[11.5px] text-muted-foreground">
                  Live document
                </div>
              </button>

              {loadingList ? (
                <div className="flex items-center gap-2 px-3 py-4 text-[12.5px] text-muted-foreground">
                  <Loader2 className="size-3.5 animate-spin" />
                  Loading history…
                </div>
              ) : revisions.length === 0 ? (
                <div className="px-3 py-4 text-[12px] leading-relaxed text-muted-foreground">
                  No snapshots yet. Snapshots are captured automatically every ~10 minutes, on
                  device or MCP switches, and before overwrites — or click{' '}
                  <span className="font-medium text-foreground">Save snapshot</span> above.
                </div>
              ) : (
                revisions.map((rev) => {
                  const isSelected = selectedId === rev.id
                  const time = formatRevisionTime(rev.createdAt)
                  return (
                    <button
                      key={rev.id}
                      type="button"
                      onClick={() => setSelectedId(rev.id)}
                      className={cn(
                        'w-full rounded-md px-2.5 py-2 text-left transition-colors cursor-pointer',
                        isSelected
                          ? 'bg-accent text-foreground'
                          : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-[13px] font-medium text-foreground">
                          {time.exact}
                        </span>
                        <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10.5px] font-medium text-muted-foreground">
                          v{rev.version}
                        </span>
                      </div>
                      <div className="mt-1 flex items-center justify-between gap-1.5">
                        <span
                          className={cn(
                            'inline-flex max-w-[160px] truncate rounded px-1.5 py-0.5 text-[10.5px] font-medium',
                            reasonBadgeTone(rev.reason),
                          )}
                        >
                          {reasonBadgeLabel(rev.reason, rev.actor)}
                        </span>
                        <span className="shrink-0 text-[11px] text-muted-foreground">
                          {time.relative}
                        </span>
                      </div>
                      {rev.title && rev.title !== currentDoc.title && (
                        <div className="mt-1 truncate text-[11.5px] text-muted-foreground">
                          {rev.title}
                        </div>
                      )}
                    </button>
                  )
                })
              )}
            </div>
          </aside>

          {/* Main preview / diff pane */}
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            {/* Sub-header with Preview/Diff toggle and Restore/Copy actions */}
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border/60 bg-background px-4 py-2.5">
              <div className="flex items-center gap-2 text-[12px] text-muted-foreground">
                <Clock className="size-3.5 shrink-0" />
                {isViewingCurrent ? (
                  <span>Viewing live version (v{currentDoc.version})</span>
                ) : selectedDetail ? (
                  <span>
                    Snapshot v{selectedDetail.version} ·{' '}
                    {formatRevisionTime(selectedDetail.createdAt).exact}
                  </span>
                ) : (
                  <span>Loading snapshot…</span>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {!isViewingCurrent && selectedDetail && (
                  <>
                    <div className="inline-flex rounded-md border border-border bg-muted/40 p-0.5 text-[12px]">
                      <button
                        type="button"
                        onClick={() => setViewMode('preview')}
                        className={cn(
                          'inline-flex items-center gap-1 rounded px-2 py-1 font-medium transition-colors cursor-pointer',
                          viewMode === 'preview'
                            ? 'bg-background text-foreground shadow-xs'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        <Eye className="size-3" />
                        Preview
                      </button>
                      <button
                        type="button"
                        onClick={() => setViewMode('diff')}
                        className={cn(
                          'inline-flex items-center gap-1 rounded px-2 py-1 font-medium transition-colors cursor-pointer',
                          viewMode === 'diff'
                            ? 'bg-background text-foreground shadow-xs'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        <GitCompare className="size-3" />
                        Diff vs current
                      </button>
                    </div>

                    <button
                      type="button"
                      disabled={copying || restoring}
                      onClick={() => void handleSaveAsCopy()}
                      className="inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-2.5 py-1.5 text-[12.5px] font-medium text-foreground transition-colors hover:bg-accent disabled:opacity-50 cursor-pointer"
                    >
                      {copying ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <CopyPlus className="size-3.5" />
                      )}
                      Save as new page
                    </button>

                    <button
                      type="button"
                      disabled={restoring || copying}
                      onClick={() => void handleRestore()}
                      title="Current version is automatically saved to history before restoring"
                      className="inline-flex items-center gap-1.5 rounded-md bg-foreground px-2.5 py-1.5 text-[12.5px] font-medium text-background transition-opacity hover:opacity-90 disabled:opacity-50 cursor-pointer"
                    >
                      {restoring ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <RotateCcw className="size-3.5" />
                      )}
                      Restore version
                    </button>
                  </>
                )}
              </div>
            </div>

            {/* Scrollable preview or diff body */}
            <div className="min-h-0 flex-1 overflow-y-auto px-6 py-6 sm:px-10">
              {loadingDetail ? (
                <div className="flex items-center gap-2 py-8 text-[13px] text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" />
                  Loading snapshot…
                </div>
              ) : !isViewingCurrent && viewMode === 'diff' && selectedDetail ? (
                <div className="space-y-3">
                  <div className="flex items-center justify-between text-[12px] text-muted-foreground">
                    <span>
                      Comparing snapshot <span className="font-medium text-foreground">v{selectedDetail.version}</span>{' '}
                      (red) → current <span className="font-medium text-foreground">v{currentDoc.version}</span>{' '}
                      (green)
                    </span>
                    <span className="flex items-center gap-2 font-mono text-[11.5px]">
                      <span className="text-red-600 dark:text-red-400">-{diffStats.removed}</span>
                      <span className="text-emerald-600 dark:text-emerald-400">+{diffStats.added}</span>
                    </span>
                  </div>
                  <div className="overflow-hidden rounded-lg border border-border/70 bg-muted/20 font-mono text-[12.5px] leading-relaxed">
                    {diffLines.length === 0 ? (
                      <div className="px-4 py-6 text-center font-sans text-muted-foreground">
                        No text differences.
                      </div>
                    ) : (
                      diffLines.map((line, idx) => (
                        <div
                          key={idx}
                          className={cn(
                            'flex gap-3 border-b border-border/30 px-3 py-1 last:border-b-0 whitespace-pre-wrap break-words',
                            line.kind === 'removed' &&
                              'bg-red-500/12 text-red-900 dark:text-red-200',
                            line.kind === 'added' &&
                              'bg-emerald-500/12 text-emerald-900 dark:text-emerald-200',
                            line.kind === 'same' && 'text-muted-foreground',
                          )}
                        >
                          <span className="w-3 shrink-0 select-none opacity-70">
                            {line.kind === 'removed' ? '−' : line.kind === 'added' ? '+' : ' '}
                          </span>
                          <span className="min-w-0 flex-1">{line.text}</span>
                        </div>
                      ))
                    )}
                  </div>
                </div>
              ) : (
                <div className="mx-auto max-w-[740px]">
                  <div className="mb-5">
                    {hasCustomIcon(activeIcon) && (
                      <div className="mb-2.5">
                        <DocumentIcon icon={activeIcon} className="size-9" />
                      </div>
                    )}
                    <h1 className="text-[1.75rem] font-bold leading-[1.2] tracking-[-0.03em] text-foreground">
                      {activeTitle || 'Untitled'}
                    </h1>
                  </div>
                  <RevisionBlockPreview
                    key={isViewingCurrent ? `current:${currentDoc.version}` : selectedId}
                    workspaceId={workspaceId}
                    docId={currentDoc.id}
                    contentJson={activeContentJson}
                    treeItems={treeItems}
                    theme={theme}
                  />
                </div>
              )}
            </div>
          </div>
        </div>
      </div>
    </Dialog>
  )
}
