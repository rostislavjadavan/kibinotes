import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  CopyPlus,
  Kanban,
  Link2,
  List,
  ListTree,
  Loader2,
  RectangleHorizontal,
  RefreshCw,
  SmilePlus,
  Table2,
  Upload,
  X,
} from 'lucide-react'
import { filterSuggestionItems, insertOrUpdateBlockForSlashMenu } from '@blocknote/core'
import { SideMenuExtension } from '@blocknote/core/extensions'
import { en as coreEn } from '@blocknote/core/locales'
import {
  getDefaultReactSlashMenuItems,
  SideMenuController,
  SuggestionMenuController,
  useCreateBlockNote,
  useExtensionState,
  type DefaultReactSuggestionItem,
} from '@blocknote/react'
import { BlockNoteView } from '@blocknote/shadcn'
import { syntaxHighlighter } from '@blocknote/code-block'
import {
  getMultiColumnSlashMenuItems,
  locales as multiColumnLocales,
  multiColumnDropCursor,
} from '@blocknote/xl-multi-column'
import {
  api,
  ApiError,
  isVersionConflictError,
  type DatabaseViewType,
  type DocumentDetail,
  type DocumentTreeItem,
} from '@/api/client'
import { extractPlainText, kibinotesSchema, parseInitialBlocks } from '@/lib/blocks'
import { parseVideoEmbedUrl } from '@/lib/videoEmbed'
import type { Theme } from '@/hooks/useTheme'
import { DocumentIcon, hasCustomIcon, IconPicker } from '@/components/DocumentIcon'
import { PageLinkContext } from '@/components/PageLinkInline'
import {
  PageLinkPickerModal,
  type PageLinkSelection,
} from '@/components/PageLinkPickerModal'
import { DocumentPropertiesBar } from '@/components/database/DocumentPropertiesBar'
import { cn } from '@/lib/utils'

export type SaveState = 'saved' | 'saving' | 'unsaved' | 'error' | 'conflict'

export interface DocumentEditorController {
  flush: () => Promise<void>
  isDirty: () => boolean
  getVersion: () => number
  advanceVersion: (nextVersion: number) => boolean
  notifyRemoteConflict: (serverDoc: DocumentDetail | null) => void
}

export interface ConflictCopyPayload {
  title: string
  icon: string
  contentJson: string
  contentText: string
  originalDoc: DocumentDetail
  serverDoc: DocumentDetail | null
}

// BlockNote's SuggestionMenu renders a group header every time item.group changes
// using key={group}. Keeping identical groups contiguous ensures React never sees
// duplicate group keys across empty or fuzzy-filtered slash menu queries.
function groupSlashMenuItemsContiguously<T extends { group?: string }>(items: T[]): T[] {
  const grouped = new Map<string, T[]>()
  for (const item of items) {
    const key = item.group ?? ''
    const bucket = grouped.get(key)
    if (bucket) {
      bucket.push(item)
    } else {
      grouped.set(key, [item])
    }
  }
  const result: T[] = []
  for (const bucket of grouped.values()) {
    result.push(...bucket)
  }
  return result
}

function getSideMenuCrossAxisOffset(block?: { type: string; props?: Record<string, unknown> }): number {
  if (!block) return 0
  if (block.type === 'heading') {
    const level = Number(block.props?.level ?? 1)
    if (level === 1) return 2
    if (level === 2) return -1
    if (level === 3) return -2
    return -3
  }
  if (block.type === 'database') return 7
  if (block.type === 'callout') return 10
  if (block.type === 'codeBlock') return 8
  if (block.type === 'table') return 4
  return 0
}

function KibinotesSideMenuController() {
  const block = useExtensionState(SideMenuExtension, {
    selector: (state) => state?.block,
  })
  const crossAxis = getSideMenuCrossAxisOffset(
    block as { type: string; props?: Record<string, unknown> } | undefined,
  )

  const floatingUIOptions = useMemo(
    () => ({
      useFloatingOptions: {
        middleware: [
          {
            name: 'kibinotesSideMenuOffset',
            fn({ y }: { x: number; y: number }) {
              return { y: y + crossAxis }
            },
          },
        ],
      },
    }),
    [crossAxis],
  )

  return <SideMenuController floatingUIOptions={floatingUIOptions} />
}

interface DocumentEditorProps {
  workspaceId: string
  document: DocumentDetail
  treeItems: DocumentTreeItem[]
  theme: Theme
  onTitleLiveChange: (docId: string, title: string) => void
  onIconLiveChange: (docId: string, icon: string) => void
  onDocumentSaved: (updated: DocumentDetail) => void
  onApplyRemoteDocument: (serverDoc: DocumentDetail) => void
  onSaveConflictCopy: (payload: ConflictCopyPayload) => Promise<void>
  onRequestSync: () => void
  onSaveStateChange: (state: SaveState, retry?: () => void) => void
  onRegisterController: (controller: DocumentEditorController) => void
  onNavigateInternal: (path: string) => void
  onNavigateDoc: (docId: string) => void
  onCreateChild: (parentId: string) => void
  onTrashChanged: () => void
}

export function DocumentEditor({
  workspaceId,
  document: doc,
  treeItems,
  theme,
  onTitleLiveChange,
  onIconLiveChange,
  onDocumentSaved,
  onApplyRemoteDocument,
  onSaveConflictCopy,
  onRequestSync,
  onSaveStateChange,
  onRegisterController,
  onNavigateInternal,
  onNavigateDoc,
  onCreateChild,
  onTrashChanged,
}: DocumentEditorProps) {
  const [title, setTitle] = useState(doc.title)
  const [icon, setIcon] = useState(doc.icon)
  const [pageLinkPickerOpen, setPageLinkPickerOpen] = useState(false)
  const [conflict, setConflict] = useState<{
    reason: 'modified' | 'deleted'
    serverDoc: DocumentDetail | null
  } | null>(null)
  const [resolvingConflict, setResolvingConflict] = useState<'reload' | 'copy' | 'overwrite' | null>(null)
  const [conflictError, setConflictError] = useState<string | null>(null)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const uploadErrorTimerRef = useRef<number | null>(null)
  const titleInputRef = useRef<HTMLTextAreaElement>(null)
  const editorContainerRef = useRef<HTMLDivElement>(null)
  const initialContent = useMemo(() => parseInitialBlocks(doc.contentJson), [doc.contentJson])

  const showUploadError = useCallback((message: string) => {
    setUploadError(message)
    if (uploadErrorTimerRef.current !== null) {
      window.clearTimeout(uploadErrorTimerRef.current)
    }
    uploadErrorTimerRef.current = window.setTimeout(() => {
      setUploadError(null)
      uploadErrorTimerRef.current = null
    }, 6000)
  }, [])

  useEffect(() => {
    return () => {
      if (uploadErrorTimerRef.current !== null) {
        window.clearTimeout(uploadErrorTimerRef.current)
      }
    }
  }, [])

  const handleUploadFile = useCallback(
    async (file: File) => {
      setUploadError(null)
      try {
        const uploaded = await api.uploads.upload(workspaceId, file)
        // Non-inline types (e.g. SVG, HTML, archives, docs) and PDFs cannot render in <img>/<video>/<audio>,
        // so coerce them to a clean downloadable/new-tab 'file' attachment block.
        if (!uploaded.inline || uploaded.mimeType === 'application/pdf') {
          return {
            type: 'file',
            props: {
              url: uploaded.url,
              name: uploaded.filename,
            },
          }
        }
        return {
          props: {
            url: uploaded.url,
            name: uploaded.filename,
          },
        }
      } catch (err) {
        const msg =
          err instanceof Error ? err.message : 'Failed to upload file.'
        showUploadError(msg)
        throw err
      }
    },
    [workspaceId, showUploadError],
  )

  const editor = useCreateBlockNote({
    schema: kibinotesSchema,
    initialContent,
    uploadFile: handleUploadFile,
    extensions: [syntaxHighlighter],
    dropCursor: multiColumnDropCursor,
    dictionary: {
      ...coreEn,
      multi_column: {
        ...multiColumnLocales.en,
        slash_menu: {
          two_columns: {
            ...multiColumnLocales.en.slash_menu.two_columns,
            aliases: ['columns', '2col', '2 columns', 'two', 'row', 'split'],
          },
          three_columns: {
            ...multiColumnLocales.en.slash_menu.three_columns,
            aliases: ['columns', '3col', '3 columns', 'three', 'row', 'split'],
          },
        },
      },
    },
  })

  const pendingRef = useRef<{
    title?: string
    icon?: string
    contentJson?: string
    contentText?: string
  } | null>(null)
  const timerRef = useRef<number | null>(null)
  const savingRef = useRef(false)
  const baseVersionRef = useRef<number>(doc.version)
  const conflictRef = useRef(conflict)
  conflictRef.current = conflict

  // Auto-resize title textarea to fit wrapped lines smoothly.
  useEffect(() => {
    const el = titleInputRef.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }, [title])

  // Auto-focus title on freshly created untitled docs.
  useEffect(() => {
    if (doc.title === 'Untitled' && doc.contentText === '' && !doc.isRoot) {
      titleInputRef.current?.focus()
      titleInputRef.current?.select()
    }
  }, [doc.id, doc.title, doc.contentText, doc.isRoot])

  useEffect(() => {
    document.title = `${title.trim() || 'Untitled'} — kibinotes`
  }, [title])

  const flushSave = useCallback(
    async (options?: { keepalive?: boolean }) => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
      if (conflictRef.current !== null) {
        return
      }
      const payload = pendingRef.current
      if (!payload) return
      pendingRef.current = null
      savingRef.current = true
      onSaveStateChange('saving')

      try {
        const updated = await api.documents.update(
          workspaceId,
          doc.id,
          { ...payload, expectedVersion: baseVersionRef.current },
          options,
        )
        baseVersionRef.current = updated.version
        savingRef.current = false
        onDocumentSaved(updated)
        if (!pendingRef.current) {
          onSaveStateChange('saved')
        } else if (conflictRef.current === null) {
          void flushSave()
        }
      } catch (err) {
        savingRef.current = false
        // Merge failed payload back so a retry or conflict resolution keeps everything.
        pendingRef.current = { ...payload, ...(pendingRef.current ?? {}) }
        if (isVersionConflictError(err)) {
          setConflict({ reason: 'modified', serverDoc: err.data.current })
          setConflictError(null)
          onSaveStateChange('conflict')
          return
        }
        if (
          err instanceof ApiError &&
          (err.status === 404 ||
            (err.status === 400 && err.message.toLowerCase().includes('trash')))
        ) {
          setConflict({ reason: 'deleted', serverDoc: null })
          setConflictError(null)
          onSaveStateChange('conflict')
          return
        }
        onSaveStateChange('error', () => {
          void flushSave()
        })
      }
    },
    [workspaceId, doc.id, onDocumentSaved, onSaveStateChange],
  )

  const scheduleSave = useCallback(
    (patch: { title?: string; icon?: string; contentJson?: string; contentText?: string }) => {
      pendingRef.current = { ...(pendingRef.current ?? {}), ...patch }
      if (conflictRef.current !== null) {
        onSaveStateChange('conflict')
        return
      }
      if (!savingRef.current) {
        onSaveStateChange('unsaved')
      }
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
      timerRef.current = window.setTimeout(() => {
        void flushSave()
      }, 600)
    },
    [flushSave, onSaveStateChange],
  )

  const advanceVersion = useCallback((nextVersion: number): boolean => {
    if (nextVersion === baseVersionRef.current + 1) {
      baseVersionRef.current = nextVersion
      return true
    }
    if (nextVersion <= baseVersionRef.current) {
      return true
    }
    return false
  }, [])

  const notifyRemoteConflict = useCallback(
    (serverDoc: DocumentDetail | null) => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
      setConflict({
        reason: serverDoc ? 'modified' : 'deleted',
        serverDoc,
      })
      setConflictError(null)
      onSaveStateChange('conflict')
    },
    [onSaveStateChange],
  )

  useEffect(() => {
    onRegisterController({
      flush: () => flushSave(),
      isDirty: () =>
        pendingRef.current !== null || savingRef.current || conflictRef.current !== null,
      getVersion: () => baseVersionRef.current,
      advanceVersion,
      notifyRemoteConflict,
    })
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
      if (pendingRef.current && conflictRef.current === null) {
        void flushSave({ keepalive: true })
      }
    }
  }, [flushSave, advanceVersion, notifyRemoteConflict, onRegisterController])

  useEffect(() => {
    const handleBeforeUnload = () => {
      if (pendingRef.current && conflictRef.current === null) {
        void flushSave({ keepalive: true })
      }
    }
    window.addEventListener('beforeunload', handleBeforeUnload)
    return () => window.removeEventListener('beforeunload', handleBeforeUnload)
  }, [flushSave])

  // Intercept left-clicks on internal kibinotes links in capture phase before BlockNote opens a new tab.
  useEffect(() => {
    const container = editorContainerRef.current
    if (!container) return
    const handleClickCapture = (e: MouseEvent) => {
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
      const target = e.target as HTMLElement | null
      const anchor = target?.closest('a[href]') as HTMLAnchorElement | null
      if (!anchor || !container.contains(anchor)) return
      const rawHref = anchor.getAttribute('href')
      if (!rawHref) return

      try {
        const url = new URL(rawHref, window.location.href)
        if (url.origin === window.location.origin && url.pathname.startsWith('/w/')) {
          e.preventDefault()
          e.stopPropagation()
          onNavigateInternal(`${url.pathname}${url.search}${url.hash}`)
        }
      } catch {
        // ignore invalid URLs
      }
    }
    container.addEventListener('click', handleClickCapture, true)
    return () => container.removeEventListener('click', handleClickCapture, true)
  }, [onNavigateInternal])

  // Double-clicking a file attachment block opens it in a new tab (inline for PDFs, download for others).
  useEffect(() => {
    const container = editorContainerRef.current
    if (!container) return
    const handleDoubleClick = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null
      const filePill = target?.closest('.bn-file-name-with-icon')
      if (!filePill || !container.contains(filePill)) return
      const blockEl = filePill.closest('.bn-block[data-id]') as HTMLElement | null
      const blockId = blockEl?.getAttribute('data-id')
      if (!blockId) return
      const block = editor.getBlock(blockId)
      if (block && block.type === 'file') {
        const url = typeof block.props?.url === 'string' ? block.props.url.trim() : ''
        if (url && !url.toLowerCase().startsWith('javascript:')) {
          window.open(url, '_blank', 'noopener,noreferrer')
        }
      }
    }
    container.addEventListener('dblclick', handleDoubleClick)
    return () => container.removeEventListener('dblclick', handleDoubleClick)
  }, [editor])

  // Pasting a standalone YouTube or Vimeo URL into an empty paragraph embeds it as a video block.
  useEffect(() => {
    const container = editorContainerRef.current
    if (!container) return
    const handlePasteCapture = (e: ClipboardEvent) => {
      if (e.clipboardData?.files && e.clipboardData.files.length > 0) return
      const text = e.clipboardData?.getData('text/plain')?.trim() ?? ''
      if (!text || /\s/.test(text)) return
      const embed = parseVideoEmbedUrl(text)
      if (!embed) return

      const pos = editor.getTextCursorPosition()
      const currentBlock = pos?.block
      if (!currentBlock || currentBlock.type !== 'paragraph') return
      const isEmpty =
        !Array.isArray(currentBlock.content) || currentBlock.content.length === 0
      if (!isEmpty) return

      e.preventDefault()
      e.stopPropagation()
      editor.updateBlock(currentBlock, {
        type: 'video',
        props: {
          url: text,
          name: embed.provider === 'youtube' ? 'YouTube video' : 'Vimeo video',
        },
      })
    }
    container.addEventListener('paste', handlePasteCapture, true)
    return () => container.removeEventListener('paste', handlePasteCapture, true)
  }, [editor])

  const handleTitleChange = (value: string) => {
    const singleLine = value.replace(/[\r\n]+/g, ' ')
    setTitle(singleLine)
    const normalized = singleLine.trim() || 'Untitled'
    onTitleLiveChange(doc.id, normalized)
    scheduleSave({ title: normalized })
  }

  const handleIconSelect = (nextIcon: string) => {
    setIcon(nextIcon)
    onIconLiveChange(doc.id, nextIcon)
    pendingRef.current = { ...(pendingRef.current ?? {}), icon: nextIcon }
    if (conflictRef.current !== null) {
      onSaveStateChange('conflict')
      return
    }
    void flushSave()
  }

  const handleLoadLatest = () => {
    if (!conflict?.serverDoc || resolvingConflict) return
    setResolvingConflict('reload')
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current)
      timerRef.current = null
    }
    pendingRef.current = null
    const latest = conflict.serverDoc
    setConflict(null)
    conflictRef.current = null
    onSaveStateChange('saved')
    onApplyRemoteDocument(latest)
  }

  const handleSaveConflictCopy = async () => {
    if (!conflict || resolvingConflict) return
    setResolvingConflict('copy')
    setConflictError(null)
    try {
      const blocks = editor.document
      const contentJson = JSON.stringify(blocks)
      const contentText = extractPlainText(blocks)
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
      pendingRef.current = null
      const currentServerDoc = conflict.serverDoc
      setConflict(null)
      conflictRef.current = null
      onSaveStateChange('saved')
      await onSaveConflictCopy({
        title: title.trim() || 'Untitled',
        icon,
        contentJson,
        contentText,
        originalDoc: doc,
        serverDoc: currentServerDoc,
      })
    } catch (err) {
      setConflictError(err instanceof Error ? err.message : 'Failed to save conflict copy.')
      setResolvingConflict(null)
    }
  }

  const handleForceOverwrite = async () => {
    if (!conflict?.serverDoc || resolvingConflict) return
    setResolvingConflict('overwrite')
    setConflictError(null)
    onSaveStateChange('saving')
    try {
      const blocks = editor.document
      const contentJson = JSON.stringify(blocks)
      const contentText = extractPlainText(blocks)
      const normalizedTitle = title.trim() || 'Untitled'
      const updated = await api.documents.update(workspaceId, doc.id, {
        title: normalizedTitle,
        icon,
        contentJson,
        contentText,
        expectedVersion: conflict.serverDoc.version,
        snapshotReason: 'before_overwrite',
      })
      baseVersionRef.current = updated.version
      pendingRef.current = null
      setConflict(null)
      conflictRef.current = null
      setResolvingConflict(null)
      onDocumentSaved(updated)
      onSaveStateChange('saved')
    } catch (err) {
      setResolvingConflict(null)
      if (isVersionConflictError(err)) {
        setConflict({ reason: 'modified', serverDoc: err.data.current })
        setConflictError('Updated again on another device — review and try once more.')
        onSaveStateChange('conflict')
        return
      }
      setConflictError(err instanceof Error ? err.message : 'Failed to overwrite document.')
      onSaveStateChange('conflict')
    }
  }

  const handleMetadataUpdated = useCallback(
    (updated: DocumentDetail) => {
      if (advanceVersion(updated.version)) {
        onDocumentSaved(updated)
      } else {
        onRequestSync()
      }
    },
    [advanceVersion, onDocumentSaved, onRequestSync],
  )

  const handleEditorChange = () => {
    const blocks = editor.document
    const contentJson = JSON.stringify(blocks)
    const contentText = extractPlainText(blocks)
    scheduleSave({ contentJson, contentText })
  }

  const treeById = useMemo(
    () => new Map(treeItems.map((item) => [item.id, item])),
    [treeItems],
  )

  const pageLinkContextValue = useMemo(
    () => ({
      workspaceId,
      currentDocId: doc.id,
      isFullWidth: Boolean(doc.fullWidth),
      treeItems,
      treeById,
      onNavigateDoc,
      onCreateChild,
      onTrashChanged,
    }),
    [workspaceId, doc.id, doc.fullWidth, treeItems, treeById, onNavigateDoc, onCreateChild, onTrashChanged],
  )

  const insertInlineDatabase = useCallback(
    async (initialViewType: DatabaseViewType, defaultTitle: string) => {
      try {
        const created = await api.databases.create(workspaceId, {
          documentId: doc.id,
          title: defaultTitle,
          initialViewType,
        })
        insertOrUpdateBlockForSlashMenu(editor, {
          type: 'database',
          props: {
            databaseId: created.database.id,
          },
        })
        const blocks = editor.document
        pendingRef.current = {
          ...(pendingRef.current ?? {}),
          contentJson: JSON.stringify(blocks),
          contentText: extractPlainText(blocks),
        }
        void flushSave()
      } catch {
        // ignore transient creation error
      }
    },
    [editor, workspaceId, doc.id, flushSave],
  )

  const getSlashMenuItems = useCallback(
    async (query: string): Promise<DefaultReactSuggestionItem[]> => {
      const defaults = getDefaultReactSlashMenuItems(editor).map((item) => {
        if (item.title === 'Video') {
          return {
            ...item,
            subtext: 'Upload a video or embed YouTube / Vimeo',
            aliases: [...(item.aliases ?? []), 'youtube', 'vimeo', 'embed'],
          }
        }
        return item
      })
      const multiColumnItems = getMultiColumnSlashMenuItems(editor)
      const calloutItem: DefaultReactSuggestionItem = {
        title: 'Callout',
        subtext: 'Highlighted box with selectable background color',
        aliases: ['callout', 'box', 'card', 'highlight', 'note', 'panel', 'banner', 'bg'],
        group: 'Basic blocks',
        icon: <RectangleHorizontal className="size-3.5" />,
        onItemClick: () => {
          insertOrUpdateBlockForSlashMenu(editor, {
            type: 'callout',
            props: { backgroundColor: 'gray' },
            children: [{ type: 'paragraph' }],
          })
        },
      }
      const linkToPageItem: DefaultReactSuggestionItem = {
        title: 'Link to page',
        subtext: 'Insert an internal link with page icon or custom text',
        aliases: ['link', 'page', 'internal', 'mention', 'ref'],
        group: 'Navigation',
        icon: <Link2 className="size-3.5" />,
        onItemClick: () => {
          setPageLinkPickerOpen(true)
        },
      }
      const childPagesItem: DefaultReactSuggestionItem = {
        title: 'Child pages',
        subtext: 'Live list of subpages with optional source page & background',
        aliases: ['subpages', 'children', 'childpages', 'child', 'pages', 'index', 'toc'],
        group: 'Navigation',
        icon: <ListTree className="size-3.5" />,
        onItemClick: () => {
          insertOrUpdateBlockForSlashMenu(editor, {
            type: 'childPages',
            props: {
              sourceDocId: '',
              backgroundColor: 'transparent',
              excludedDocIds: '',
            },
          })
        },
      }
      const databaseTableItem: DefaultReactSuggestionItem = {
        title: 'Database — Table',
        subtext: 'Inline structured database starting in Table view',
        aliases: ['database', 'db', 'table', 'grid', 'collection', 'inline'],
        group: 'Database',
        icon: <Table2 className="size-3.5" />,
        onItemClick: () => {
          void insertInlineDatabase('table', 'Untitled database')
        },
      }
      const databaseBoardItem: DefaultReactSuggestionItem = {
        title: 'Database — Board',
        subtext: 'Inline Kanban board grouped by a Select property',
        aliases: ['database', 'db', 'board', 'kanban', 'columns', 'status', 'tasks'],
        group: 'Database',
        icon: <Kanban className="size-3.5" />,
        onItemClick: () => {
          void insertInlineDatabase('board', 'Untitled board')
        },
      }
      const databaseListItem: DefaultReactSuggestionItem = {
        title: 'Database — List',
        subtext: 'Inline database starting in compact List view',
        aliases: ['database', 'db', 'list', 'items'],
        group: 'Database',
        icon: <List className="size-3.5" />,
        onItemClick: () => {
          void insertInlineDatabase('list', 'Untitled list')
        },
      }
      return groupSlashMenuItemsContiguously(
        filterSuggestionItems(
          [
            ...defaults,
            calloutItem,
            ...multiColumnItems,
            databaseTableItem,
            databaseBoardItem,
            databaseListItem,
            linkToPageItem,
            childPagesItem,
          ],
          query,
        ),
      )
    },
    [editor, insertInlineDatabase],
  )

  const handleInsertPageLink = (selection: PageLinkSelection) => {
    editor.focus()
    editor.insertInlineContent([
      {
        type: 'pageLink',
        props: {
          docId: selection.docId,
          label: selection.label,
          showIcon: selection.showIcon,
          fallbackTitle: selection.fallbackTitle,
        },
      },
      ' ',
    ])
  }

  const hasIcon = hasCustomIcon(icon)

  return (
      <div
        className={cn(
          'mx-auto w-full px-6 pb-28 pt-10 transition-[max-width] duration-150 sm:pt-14 md:pt-16',
          doc.fullWidth ? 'max-w-full sm:px-10 md:px-14' : 'max-w-[900px] sm:px-14 md:px-20',
        )}
      >
        {conflict && (
          <div
            role="alert"
            className="mb-6 rounded-lg border border-amber-500/35 bg-amber-500/10 px-4 py-3 text-[13px] text-foreground"
          >
            <div className="flex items-start gap-2.5">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" />
              <div className="min-w-0 flex-1 space-y-2.5">
                <div>
                  <p className="font-medium text-foreground">
                    {conflict.reason === 'deleted'
                      ? 'This page was moved to Trash elsewhere.'
                      : 'This page was updated elsewhere.'}
                  </p>
                  <p className="mt-0.5 text-[12px] text-muted-foreground">
                    {conflict.reason === 'deleted'
                      ? 'Autosave is paused so your local edits are safe. Save them as a new page to keep them.'
                      : 'Autosave is paused to prevent overwriting newer changes. Choose how to resolve this conflict.'}
                  </p>
                  {conflictError && (
                    <p className="mt-1 text-[12px] text-destructive">{conflictError}</p>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {conflict.reason === 'modified' && conflict.serverDoc && (
                    <button
                      type="button"
                      disabled={resolvingConflict !== null}
                      onClick={handleLoadLatest}
                      className="inline-flex items-center gap-1.5 rounded-md bg-foreground px-2.5 py-1.5 text-[12.5px] font-medium text-background transition-opacity hover:opacity-90 disabled:opacity-50 cursor-pointer"
                    >
                      <RefreshCw className="size-3.5" />
                      Load latest
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={resolvingConflict !== null}
                    onClick={() => void handleSaveConflictCopy()}
                    className="inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-2.5 py-1.5 text-[12.5px] font-medium text-foreground transition-colors hover:bg-accent disabled:opacity-50 cursor-pointer"
                  >
                    {resolvingConflict === 'copy' ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <CopyPlus className="size-3.5" />
                    )}
                    Save my edits as a copy
                  </button>
                  {conflict.reason === 'modified' && conflict.serverDoc && (
                    <button
                      type="button"
                      disabled={resolvingConflict !== null}
                      onClick={() => void handleForceOverwrite()}
                      className="inline-flex items-center gap-1.5 rounded-md border border-amber-500/40 bg-transparent px-2.5 py-1.5 text-[12.5px] font-medium text-amber-800 transition-colors hover:bg-amber-500/15 disabled:opacity-50 dark:text-amber-300 cursor-pointer"
                    >
                      {resolvingConflict === 'overwrite' ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <Upload className="size-3.5" />
                      )}
                      Overwrite with mine
                    </button>
                  )}
                </div>
              </div>
            </div>
          </div>
        )}

        {uploadError && (
          <div
            role="alert"
            className="mb-4 flex items-center justify-between gap-3 rounded-lg border border-destructive/30 bg-destructive/10 px-3.5 py-2.5 text-[13px] text-destructive"
          >
            <div className="flex items-center gap-2 min-w-0">
              <AlertTriangle className="size-4 shrink-0" />
              <span className="truncate">Upload failed: {uploadError}</span>
            </div>
            <button
              type="button"
              onClick={() => setUploadError(null)}
              aria-label="Dismiss upload error"
              className="rounded p-0.5 text-destructive/80 transition-colors hover:bg-destructive/15 hover:text-destructive cursor-pointer"
            >
              <X className="size-3.5" />
            </button>
          </div>
        )}

        <div className="group/header mb-6">
        {hasIcon ? (
          <div className="mb-3">
            <IconPicker workspaceId={doc.workspaceId} value={icon} onSelect={handleIconSelect}>
              <button
                type="button"
                title="Change icon"
                aria-label="Change document icon"
                className="-ml-1.5 flex h-14 w-14 items-center justify-center rounded-xl transition-colors hover:bg-accent/80 cursor-pointer"
              >
                <DocumentIcon icon={icon} className="size-10" />
              </button>
            </IconPicker>
          </div>
        ) : (
          <div className="mb-1.5 h-6">
            <IconPicker workspaceId={doc.workspaceId} value={icon} onSelect={handleIconSelect}>
              <button
                type="button"
                aria-label="Add icon"
                className="-ml-2 inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground opacity-0 transition-opacity hover:bg-accent/80 hover:text-foreground hover:opacity-100 group-hover/header:opacity-100 focus-visible:opacity-100 cursor-pointer"
              >
                <SmilePlus className="size-3.5" />
                Add icon
              </button>
            </IconPicker>
          </div>
        )}

        <textarea
          ref={titleInputRef}
          rows={1}
          value={title}
          maxLength={200}
          onChange={(e) => handleTitleChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              editor.focus()
            }
          }}
          placeholder="Untitled"
          aria-label="Document title"
          className="block w-full resize-none overflow-hidden bg-transparent text-[2rem] font-bold leading-[1.18] tracking-[-0.03em] text-foreground outline-none placeholder:text-muted-foreground/40 sm:text-[2.35rem]"
        />
      </div>
      {doc.databaseContext && (
        <DocumentPropertiesBar
          workspaceId={workspaceId}
          docId={doc.id}
          databaseContext={doc.databaseContext}
          initialValues={doc.properties ?? {}}
          onNavigateDoc={onNavigateDoc}
          onDocumentUpdated={handleMetadataUpdated}
        />
      )}
      <div ref={editorContainerRef} className="kibinotes-editor">
        <PageLinkContext.Provider value={pageLinkContextValue}>
          <BlockNoteView
            editor={editor}
            theme={theme}
            slashMenu={false}
            sideMenu={false}
            onChange={handleEditorChange}
          >
            <KibinotesSideMenuController />
            <SuggestionMenuController
              triggerCharacter="/"
              getItems={getSlashMenuItems}
            />
          </BlockNoteView>
        </PageLinkContext.Provider>
      </div>

      <PageLinkPickerModal
        open={pageLinkPickerOpen}
        onOpenChange={setPageLinkPickerOpen}
        treeItems={treeItems}
        currentDocId={doc.id}
        onInsert={handleInsertPageLink}
      />
    </div>
  )
}
