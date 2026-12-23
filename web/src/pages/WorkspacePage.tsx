import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import {
  AlertCircle,
  AlertTriangle,
  Check,
  ChevronRight,
  Database,
  History,
  Loader2,
  Maximize2,
  Minimize2,
  PanelLeft,
  PanelLeftClose,
  Plus,
  RefreshCw,
  Search,
  Settings,
  Trash2,
} from 'lucide-react'
import {
  api,
  ApiError,
  CLIENT_ID,
  type DocumentDetail,
  type DocumentRevision,
  type DocumentTreeItem,
  type User,
  type Workspace,
} from '@/api/client'
import { WorkspaceSwitcher } from '@/components/WorkspaceSwitcher'
import { DocumentTree } from '@/components/DocumentTree'
import {
  DocumentEditor,
  type ConflictCopyPayload,
  type DocumentEditorController,
  type SaveState,
} from '@/components/DocumentEditor'
import { DocumentIcon } from '@/components/DocumentIcon'
import { QuickSearchModal } from '@/components/QuickSearchModal'
import { TrashModal } from '@/components/TrashModal'
import { VersionHistoryModal } from '@/components/VersionHistoryModal'
import { UserSettingsDialog } from '@/components/UserSettingsDialog'
import { Button } from '@/components/ui/button'
import type { Theme, ThemePreference } from '@/hooks/useTheme'
import { registerBeforeReloadFlush, reportServerVersion } from '@/lib/appVersion'
import { cn } from '@/lib/utils'

interface WorkspacePageProps {
  user: User
  theme: Theme
  themePreference: ThemePreference
  onThemePreferenceChange: (pref: ThemePreference) => void
  onLogout: () => Promise<void>
  onDeleteAccount: () => Promise<void>
}

export function WorkspacePage({
  user,
  theme,
  themePreference,
  onThemePreferenceChange,
  onLogout,
  onDeleteAccount,
}: WorkspacePageProps) {
  const { workspaceId, docId } = useParams<{ workspaceId: string; docId?: string }>()
  const navigate = useNavigate()
  const navigateRef = useRef(navigate)
  navigateRef.current = navigate
  const docIdRef = useRef(docId)
  docIdRef.current = docId
  const workspaceIdRef = useRef(workspaceId)
  workspaceIdRef.current = workspaceId

  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [treeItems, setTreeItems] = useState<DocumentTreeItem[]>([])
  const [activeDoc, setActiveDoc] = useState<DocumentDetail | null>(null)
  const [docEpoch, setDocEpoch] = useState(0)
  const [loadingDoc, setLoadingDoc] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [syncNotice, setSyncNotice] = useState<string | null>(null)

  const [sidebarOpen, setSidebarOpen] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth >= 768 : true,
  )
  const [searchOpen, setSearchOpen] = useState(false)
  const [trashOpen, setTrashOpen] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [trashCount, setTrashCount] = useState(0)
  const [userSettingsOpen, setUserSettingsOpen] = useState(false)
  const [saveState, setSaveState] = useState<SaveState>('saved')
  const retrySaveRef = useRef<(() => void) | undefined>(undefined)
  const editorCtrlRef = useRef<DocumentEditorController>({
    flush: async () => {},
    isDirty: () => false,
    getVersion: () => 0,
    advanceVersion: () => true,
    notifyRemoteConflict: () => {},
  })
  const activeDocRef = useRef<DocumentDetail | null>(null)
  activeDocRef.current = activeDoc
  const treeItemsRef = useRef<DocumentTreeItem[]>([])
  treeItemsRef.current = treeItems
  const mainScrollRef = useRef<HTMLElement>(null)
  const syncNoticeTimerRef = useRef<number | null>(null)
  const lastCatchUpSyncAtRef = useRef(0)
  const docSyncInFlightRef = useRef(false)

  const activeWorkspace = useMemo(
    () => workspaces.find((w) => w.id === workspaceId) ?? null,
    [workspaces, workspaceId],
  )
  const activeWorkspaceRef = useRef<Workspace | null>(null)
  activeWorkspaceRef.current = activeWorkspace

  const rootDoc = useMemo(
    () => treeItems.find((item) => item.isRoot) ?? null,
    [treeItems],
  )

  const breadcrumbs = useMemo(() => {
    if (!docId || treeItems.length === 0) return []
    const byId = new Map(treeItems.map((i) => [i.id, i]))
    const trail: DocumentTreeItem[] = []
    let current = byId.get(docId)

    // Database rows are intentionally excluded from treeItems; walk up from activeDoc.parentId.
    if (!current && activeDoc && activeDoc.id === docId) {
      trail.push({
        id: activeDoc.id,
        workspaceId: activeDoc.workspaceId,
        parentId: activeDoc.parentId,
        isRoot: activeDoc.isRoot,
        title: activeDoc.title,
        icon: activeDoc.icon,
        position: activeDoc.position,
        version: activeDoc.version,
        updatedAt: activeDoc.updatedAt,
      })
      current = activeDoc.parentId ? byId.get(activeDoc.parentId) : undefined
    }

    let guard = 0
    while (current && guard < 32) {
      trail.unshift(current)
      current = current.parentId ? byId.get(current.parentId) : undefined
      guard++
    }
    return trail
  }, [treeItems, docId, activeDoc])

  // Global Cmd/Ctrl+K shortcut for quick search.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setSearchOpen((prev) => !prev)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  // Load user's workspaces once on mount (or user change).
  useEffect(() => {
    let cancelled = false
    api.workspaces
      .list()
      .then((res) => {
        if (cancelled) return
        setWorkspaces(res.workspaces)
      })
      .catch((err) => {
        if (cancelled) return
        if (err instanceof ApiError && err.status === 401) {
          navigateRef.current('/login', { replace: true })
        } else {
          setError('Failed to load workspaces.')
        }
      })
    return () => {
      cancelled = true
    }
  }, [user.id])

  // Ensure URL points to a valid workspace and document once workspaces are loaded.
  useEffect(() => {
    if (workspaces.length === 0) return
    const currentWs = workspaces.find((w) => w.id === workspaceId)
    if (!currentWs) {
      const first = workspaces[0]
      navigateRef.current(`/w/${first.id}/d/${first.rootDocumentId}`, { replace: true })
    } else if (!docId) {
      navigateRef.current(`/w/${currentWs.id}/d/${currentWs.rootDocumentId}`, { replace: true })
    }
  }, [workspaces, workspaceId, docId])

  const loadTree = useCallback(async (wsId: string) => {
    const res = await api.documents.listTree(wsId)
    setTreeItems(res.documents)
    return res.documents
  }, [])

  const showSyncNotice = useCallback((message: string) => {
    setSyncNotice(message)
    if (syncNoticeTimerRef.current !== null) {
      window.clearTimeout(syncNoticeTimerRef.current)
    }
    syncNoticeTimerRef.current = window.setTimeout(() => {
      setSyncNotice(null)
      syncNoticeTimerRef.current = null
    }, 3500)
  }, [])

  useEffect(() => {
    return () => {
      if (syncNoticeTimerRef.current !== null) {
        window.clearTimeout(syncNoticeTimerRef.current)
      }
    }
  }, [])

  const applyRemoteDocument = useCallback(
    (serverDoc: DocumentDetail, withNotice = true) => {
      const prevScrollTop = mainScrollRef.current?.scrollTop ?? 0
      setActiveDoc(serverDoc)
      setTreeItems((prev) =>
        prev.map((item) =>
          item.id === serverDoc.id
            ? {
                ...item,
                title: serverDoc.title,
                icon: serverDoc.icon,
                version: serverDoc.version,
                updatedAt: serverDoc.updatedAt,
              }
            : item,
        ),
      )
      setSaveState('saved')
      setDocEpoch((n) => n + 1)
      if (withNotice) {
        showSyncNotice('Synced latest changes')
      }
      window.requestAnimationFrame(() => {
        if (mainScrollRef.current) {
          mainScrollRef.current.scrollTop = prevScrollTop
        }
      })
    },
    [showSyncNotice],
  )

  const syncWorkspace = useCallback(
    async (opts: {
      refreshTree?: boolean
      refreshDoc?: boolean
      refreshTrash?: boolean
      refreshDatabases?: boolean
      databaseId?: string
      docVersionHint?: number
    }) => {
      const wsId = workspaceIdRef.current
      if (!wsId) return

      if (opts.refreshTree) {
        void loadTree(wsId).catch(() => {
          // ignore transient sync error
        })
      }

      if (opts.refreshTrash) {
        void api.trash
          .list(wsId)
          .then((res) => {
            if (workspaceIdRef.current === wsId) {
              setTrashCount(res.documents.length)
            }
          })
          .catch(() => {
            // ignore transient trash sync error
          })
      }

      if (opts.refreshDatabases) {
        window.dispatchEvent(
          new CustomEvent('kibinotes:database-sync', {
            detail: { workspaceId: wsId, databaseId: opts.databaseId },
          }),
        )
      }

      if (opts.refreshDoc) {
        const currentDocId = docIdRef.current
        const currentDoc = activeDocRef.current
        if (!currentDocId || !currentDoc || currentDoc.id !== currentDocId) {
          return
        }
        const localVersion = editorCtrlRef.current.getVersion()
        const dirty = editorCtrlRef.current.isDirty()
        if (
          opts.docVersionHint !== undefined &&
          opts.docVersionHint > 0 &&
          opts.docVersionHint <= localVersion &&
          !dirty
        ) {
          return
        }
        if (docSyncInFlightRef.current) return
        docSyncInFlightRef.current = true
        try {
          const latest = await api.documents.get(wsId, currentDocId)
          if (workspaceIdRef.current !== wsId || docIdRef.current !== currentDocId) {
            return
          }
          if (latest.version > editorCtrlRef.current.getVersion()) {
            if (!editorCtrlRef.current.isDirty()) {
              applyRemoteDocument(latest, true)
            } else {
              editorCtrlRef.current.notifyRemoteConflict(latest)
            }
          }
        } catch (err) {
          if (workspaceIdRef.current !== wsId || docIdRef.current !== currentDocId) {
            return
          }
          if (err instanceof ApiError && err.status === 401) {
            navigateRef.current('/login', { replace: true })
            return
          }
          if (err instanceof ApiError && err.status === 404) {
            if (!editorCtrlRef.current.isDirty()) {
              const updatedTree = await loadTree(wsId).catch(() => treeItemsRef.current)
              void api.trash
                .list(wsId)
                .then((res) => setTrashCount(res.documents.length))
                .catch(() => {})
              const fallbackId =
                (currentDoc.parentId &&
                updatedTree.some((i) => i.id === currentDoc.parentId)
                  ? currentDoc.parentId
                  : updatedTree.find((i) => i.isRoot)?.id) ??
                activeWorkspaceRef.current?.rootDocumentId
              if (fallbackId && fallbackId !== currentDocId) {
                navigateRef.current(`/w/${wsId}/d/${fallbackId}`, { replace: true })
              }
              showSyncNotice('Page was moved to Trash on another device')
            } else {
              editorCtrlRef.current.notifyRemoteConflict(null)
            }
          }
        } finally {
          docSyncInFlightRef.current = false
        }
      }
    },
    [applyRemoteDocument, loadTree, showSyncNotice],
  )

  // Register pending editor save flush before an app-update reload.
  useEffect(() => {
    return registerBeforeReloadFlush(() => editorCtrlRef.current.flush())
  }, [])

  // Live SSE sync stream per active workspace.
  useEffect(() => {
    if (!workspaceId || typeof EventSource === 'undefined') return
    const url = `/api/workspaces/${encodeURIComponent(workspaceId)}/events?clientId=${encodeURIComponent(CLIENT_ID)}`
    const es = new EventSource(url)
    let connectedOnce = false

    const parsePayload = (e: Event): { documentId?: string; databaseId?: string; version?: number } => {
      try {
        return JSON.parse((e as MessageEvent).data) as {
          documentId?: string
          databaseId?: string
          version?: number
        }
      } catch {
        return {}
      }
    }

    const isDocOrAncestorOfActive = (targetDocId?: string): boolean => {
      const activeId = docIdRef.current
      if (!targetDocId || !activeId) return false
      if (targetDocId === activeId) return true
      const byId = new Map(treeItemsRef.current.map((i) => [i.id, i]))
      let cur = byId.get(activeId)
      if (!cur && activeDocRef.current?.id === activeId && activeDocRef.current.parentId) {
        cur = byId.get(activeDocRef.current.parentId)
      }
      let guard = 0
      while (cur && guard < 64) {
        if (cur.id === targetDocId) return true
        cur = cur.parentId ? byId.get(cur.parentId) : undefined
        guard++
      }
      return false
    }

    es.addEventListener('connected', (e) => {
      try {
        const data = JSON.parse((e as MessageEvent).data) as {
          version?: string
          buildId?: string
        }
        reportServerVersion({ version: data.version, buildId: data.buildId })
      } catch {
        // ignore malformed connected payload
      }
      if (connectedOnce) {
        void syncWorkspace({
          refreshTree: true,
          refreshDoc: true,
          refreshTrash: true,
          refreshDatabases: true,
        })
      }
      connectedOnce = true
    })

    es.addEventListener('document.created', () => {
      void syncWorkspace({ refreshTree: true })
    })

    es.addEventListener('document.moved', () => {
      void syncWorkspace({ refreshTree: true })
    })

    es.addEventListener('document.updated', (e) => {
      const data = parsePayload(e)
      const isCurrentDoc = Boolean(data.documentId && data.documentId === docIdRef.current)
      void syncWorkspace({
        refreshTree: true,
        refreshDoc: isCurrentDoc,
        docVersionHint: data.version,
      })
    })

    es.addEventListener('document.deleted', (e) => {
      const data = parsePayload(e)
      void syncWorkspace({
        refreshTree: true,
        refreshTrash: true,
        refreshDoc: isDocOrAncestorOfActive(data.documentId),
      })
    })

    es.addEventListener('document.restored', () => {
      void syncWorkspace({ refreshTree: true, refreshTrash: true })
    })

    es.addEventListener('trash.changed', () => {
      void syncWorkspace({ refreshTrash: true })
    })

    es.addEventListener('database.updated', (e) => {
      const data = parsePayload(e)
      const current = activeDocRef.current
      const touchesActiveRow =
        (Boolean(data.databaseId) && current?.databaseId === data.databaseId) ||
        (Boolean(data.documentId) && data.documentId === docIdRef.current)
      void syncWorkspace({
        refreshDatabases: true,
        databaseId: data.databaseId,
        refreshDoc: touchesActiveRow,
        docVersionHint: data.version,
      })
    })

    es.addEventListener('workspace.updated', () => {
      void api.workspaces
        .list()
        .then((res) => {
          setWorkspaces(res.workspaces)
          const stillMember = res.workspaces.some((w) => w.id === workspaceIdRef.current)
          if (!stillMember && res.workspaces[0]) {
            navigate(`/w/${res.workspaces[0].id}/d/${res.workspaces[0].rootDocumentId}`, {
              replace: true,
            })
          }
        })
        .catch(() => {
          // ignore transient sync error
        })
    })

    return () => {
      es.close()
    }
  }, [workspaceId, syncWorkspace, navigate])

  // Catch-up sync whenever returning to the tab, focusing the window, or reconnecting online.
  useEffect(() => {
    if (!workspaceId) return
    const triggerCatchUpSync = () => {
      const now = Date.now()
      if (now - lastCatchUpSyncAtRef.current < 800) return
      lastCatchUpSyncAtRef.current = now
      void syncWorkspace({
        refreshTree: true,
        refreshDoc: true,
        refreshTrash: true,
        refreshDatabases: true,
      })
    }
    const handleVisibility = () => {
      if (document.visibilityState === 'visible') {
        triggerCatchUpSync()
      }
    }
    document.addEventListener('visibilitychange', handleVisibility)
    window.addEventListener('focus', triggerCatchUpSync)
    window.addEventListener('online', triggerCatchUpSync)
    return () => {
      document.removeEventListener('visibilitychange', handleVisibility)
      window.removeEventListener('focus', triggerCatchUpSync)
      window.removeEventListener('online', triggerCatchUpSync)
    }
  }, [workspaceId, syncWorkspace])

  // Load document tree ONLY when workspaceId changes (never on doc-to-doc navigation).
  useEffect(() => {
    if (!workspaceId) return
    let cancelled = false
    setTreeItems([])
    loadTree(workspaceId)
      .then((items) => {
        if (cancelled) return
        if (!docIdRef.current) {
          const root = items.find((i) => i.isRoot)
          if (root) {
            navigateRef.current(`/w/${workspaceId}/d/${root.id}`, { replace: true })
          }
        }
      })
      .catch((err) => {
        if (cancelled) return
        if (err instanceof ApiError && err.status === 401) {
          navigateRef.current('/login', { replace: true })
        }
      })
    api.trash
      .list(workspaceId)
      .then((res) => {
        if (!cancelled) setTrashCount(res.documents.length)
      })
      .catch(() => {
        // ignore non-critical badge count error
      })
    return () => {
      cancelled = true
    }
  }, [workspaceId, loadTree])

  // Load active document whenever workspaceId or docId changes.
  useEffect(() => {
    if (!workspaceId || !docId) return
    let cancelled = false
    setError(null)
    setSaveState('saved')

    // Only show loading placeholder if no document is rendered yet (or switching workspaces).
    setLoadingDoc((prev) => prev || !activeDoc || activeDoc.workspaceId !== workspaceId)

    api.documents
      .get(workspaceId, docId)
      .then((doc) => {
        if (cancelled) return
        setActiveDoc(doc)
        setLoadingDoc(false)
        try {
          window.localStorage.setItem(
            'kibinotes:lastLocation',
            JSON.stringify({ workspaceId, docId }),
          )
        } catch {
          // ignore storage errors
        }
      })
      .catch((err) => {
        if (cancelled) return
        setLoadingDoc(false)
        if (err instanceof ApiError && err.status === 401) {
          navigateRef.current('/login', { replace: true })
          return
        }
        if (err instanceof ApiError && err.status === 404 && activeWorkspaceRef.current) {
          navigateRef.current(
            `/w/${activeWorkspaceRef.current.id}/d/${activeWorkspaceRef.current.rootDocumentId}`,
            { replace: true },
          )
          return
        }
        setError('Could not load this document.')
      })

    return () => {
      cancelled = true
    }
  }, [workspaceId, docId])

  const navigateToDoc = useCallback(
    async (targetWorkspaceId: string, targetDocId: string) => {
      await editorCtrlRef.current.flush()
      navigate(`/w/${targetWorkspaceId}/d/${targetDocId}`)
      if (window.innerWidth < 768) {
        setSidebarOpen(false)
      }
    },
    [navigate],
  )

  const navigateToInternalPath = useCallback(
    async (path: string) => {
      await editorCtrlRef.current.flush()
      navigate(path)
      if (window.innerWidth < 768) {
        setSidebarOpen(false)
      }
    },
    [navigate],
  )

  const handleCreateChild = useCallback(
    async (parentId: string) => {
      if (!workspaceId) return
      await editorCtrlRef.current.flush()
      try {
        const created = await api.documents.create(workspaceId, parentId, 'Untitled')
        await loadTree(workspaceId)
        navigate(`/w/${workspaceId}/d/${created.id}`)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to create document')
      }
    },
    [workspaceId, loadTree, navigate],
  )

  const handleDeleteDoc = useCallback(
    async (target: DocumentTreeItem) => {
      if (!workspaceId) return
      // Check if activeDoc is target or inside target's subtree.
      const isActiveInSubtree = (() => {
        if (!docId) return false
        const byId = new Map(treeItems.map((i) => [i.id, i]))
        let cur = byId.get(docId)
        while (cur) {
          if (cur.id === target.id) return true
          cur = cur.parentId ? byId.get(cur.parentId) : undefined
        }
        return false
      })()

      if (!isActiveInSubtree) {
        await editorCtrlRef.current.flush()
      }

      try {
        await api.documents.delete(workspaceId, target.id)
        const [updatedTree, trashRes] = await Promise.all([
          loadTree(workspaceId),
          api.trash.list(workspaceId),
        ])
        setTrashCount(trashRes.documents.length)
        if (isActiveInSubtree) {
          const fallbackId =
            target.parentId && updatedTree.some((i) => i.id === target.parentId)
              ? target.parentId
              : updatedTree.find((i) => i.isRoot)?.id
          if (fallbackId) {
            navigate(`/w/${workspaceId}/d/${fallbackId}`, { replace: true })
          }
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to delete document')
      }
    },
    [workspaceId, docId, treeItems, loadTree, navigate],
  )

  const handleMoveDoc = useCallback(
    async (movingDocId: string, newParentId: string, position: number) => {
      if (!workspaceId) return
      try {
        await api.documents.move(workspaceId, movingDocId, newParentId, position)
        await loadTree(workspaceId)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to move document')
      }
    },
    [workspaceId, loadTree],
  )

  const handleCreateWorkspace = async (name: string) => {
    await editorCtrlRef.current.flush()
    const created = await api.workspaces.create(name)
    setWorkspaces((prev) => [...prev, created])
    navigate(`/w/${created.id}/d/${created.rootDocumentId}`)
  }

  const handleUpdateWorkspace = async (
    wsId: string,
    patch: { name?: string; icon?: string; color?: string },
  ) => {
    const updated = await api.workspaces.update(wsId, patch)
    setWorkspaces((prev) => prev.map((w) => (w.id === wsId ? updated : w)))
  }

  const refreshWorkspaces = useCallback(async () => {
    const res = await api.workspaces.list()
    setWorkspaces(res.workspaces)
    const stillMember = res.workspaces.some((w) => w.id === workspaceIdRef.current)
    if (!stillMember && res.workspaces[0]) {
      navigate(`/w/${res.workspaces[0].id}/d/${res.workspaces[0].rootDocumentId}`, {
        replace: true,
      })
    }
  }, [navigate])

  const handleDeleteWorkspace = async (wsId: string) => {
    await api.workspaces.delete(wsId)
    const remaining = workspaces.filter((w) => w.id !== wsId)
    setWorkspaces(remaining)
    if (remaining[0]) {
      navigate(`/w/${remaining[0].id}/d/${remaining[0].rootDocumentId}`, { replace: true })
    }
  }

  const handleLeaveWorkspace = async (wsId: string) => {
    await editorCtrlRef.current.flush()
    await api.workspaces.removeMember(wsId, user.id)
    const remaining = workspaces.filter((w) => w.id !== wsId)
    setWorkspaces(remaining)
    if (remaining[0]) {
      navigate(`/w/${remaining[0].id}/d/${remaining[0].rootDocumentId}`, { replace: true })
    }
  }

  const handleTitleLiveChange = useCallback((updatedDocId: string, title: string) => {
    setTreeItems((prev) =>
      prev.map((item) => (item.id === updatedDocId ? { ...item, title } : item)),
    )
    setActiveDoc((prev) => (prev && prev.id === updatedDocId ? { ...prev, title } : prev))
  }, [])

  const handleIconLiveChange = useCallback((updatedDocId: string, icon: string) => {
    setTreeItems((prev) =>
      prev.map((item) => (item.id === updatedDocId ? { ...item, icon } : item)),
    )
    setActiveDoc((prev) => (prev && prev.id === updatedDocId ? { ...prev, icon } : prev))
  }, [])

  const handleDocumentSaved = useCallback((updated: DocumentDetail) => {
    setActiveDoc((prev) =>
      prev && prev.id === updated.id
        ? {
            ...prev,
            title: updated.title,
            icon: updated.icon,
            fullWidth: updated.fullWidth,
            properties: updated.properties,
            contentJson: updated.contentJson,
            contentText: updated.contentText,
            version: updated.version,
            updatedAt: updated.updatedAt,
          }
        : prev,
    )
    setTreeItems((prev) =>
      prev.map((item) =>
        item.id === updated.id
          ? {
              ...item,
              title: updated.title,
              icon: updated.icon,
              version: updated.version,
              updatedAt: updated.updatedAt,
            }
          : item,
      ),
    )
  }, [])

  const handleSaveConflictCopy = useCallback(
    async (payload: ConflictCopyPayload) => {
      if (!workspaceId) return
      const currentTree = treeItemsRef.current
      const fallbackRootId =
        currentTree.find((i) => i.isRoot)?.id ?? activeWorkspaceRef.current?.rootDocumentId
      let targetParentId = fallbackRootId ?? payload.originalDoc.id
      if (payload.originalDoc.isRoot) {
        targetParentId = payload.originalDoc.id
      } else if (
        payload.originalDoc.parentId &&
        currentTree.some((i) => i.id === payload.originalDoc.parentId)
      ) {
        targetParentId = payload.originalDoc.parentId
      }

      const suffix = ' (conflict copy)'
      const baseTitle = (payload.title.trim() || 'Untitled').slice(0, 200 - suffix.length)
      const copyTitle = `${baseTitle}${suffix}`

      const created = await api.documents.create(workspaceId, targetParentId, copyTitle, {
        icon: payload.icon,
        contentJson: payload.contentJson,
        contentText: payload.contentText,
      })
      await loadTree(workspaceId)
      navigate(`/w/${workspaceId}/d/${created.id}`)
      showSyncNotice('Saved your edits as a copy')
    },
    [workspaceId, loadTree, navigate, showSyncNotice],
  )

  const handleToggleFullWidth = useCallback(async () => {
    if (!workspaceId || !activeDoc) return
    const next = !activeDoc.fullWidth
    setActiveDoc((prev) => (prev && prev.id === activeDoc.id ? { ...prev, fullWidth: next } : prev))
    try {
      const updated = await api.documents.update(workspaceId, activeDoc.id, { fullWidth: next })
      if (editorCtrlRef.current.advanceVersion(updated.version)) {
        handleDocumentSaved(updated)
      } else {
        void syncWorkspace({ refreshDoc: true })
      }
    } catch {
      setActiveDoc((prev) =>
        prev && prev.id === activeDoc.id ? { ...prev, fullWidth: !next } : prev,
      )
    }
  }, [workspaceId, activeDoc, handleDocumentSaved, syncWorkspace])

  const handleOpenHistory = useCallback(async () => {
    if (!activeDoc) return
    await editorCtrlRef.current.flush()
    setHistoryOpen(true)
  }, [activeDoc])

  const handleRestoredRevision = useCallback(
    (restoredDoc: DocumentDetail) => {
      applyRemoteDocument(restoredDoc, false)
      showSyncNotice(`Restored to v${restoredDoc.version}`)
    },
    [applyRemoteDocument, showSyncNotice],
  )

  const handleSaveRevisionAsCopy = useCallback(
    async (rev: DocumentRevision) => {
      if (!workspaceId || !activeDoc) return
      const currentTree = treeItemsRef.current
      const fallbackRootId =
        currentTree.find((i) => i.isRoot)?.id ?? activeWorkspaceRef.current?.rootDocumentId
      let targetParentId = fallbackRootId ?? activeDoc.id
      if (activeDoc.isRoot) {
        targetParentId = activeDoc.id
      } else if (
        activeDoc.parentId &&
        currentTree.some((i) => i.id === activeDoc.parentId)
      ) {
        targetParentId = activeDoc.parentId
      }

      const suffix = ` (v${rev.version} copy)`
      const baseTitle = (rev.title.trim() || 'Untitled').slice(0, 200 - suffix.length)
      const copyTitle = `${baseTitle}${suffix}`

      const created = await api.documents.create(workspaceId, targetParentId, copyTitle, {
        icon: rev.icon,
        contentJson: rev.contentJson,
        contentText: rev.contentText,
      })
      await loadTree(workspaceId)
      navigate(`/w/${workspaceId}/d/${created.id}`)
      showSyncNotice('Saved snapshot as new page')
    },
    [workspaceId, activeDoc, loadTree, navigate, showSyncNotice],
  )

  const handleRefreshTrashCount = useCallback(async () => {
    if (!workspaceId) return
    try {
      const res = await api.trash.list(workspaceId)
      setTrashCount(res.documents.length)
    } catch {
      // ignore non-critical badge refresh error
    }
  }, [workspaceId])

  const handleSaveStateChange = useCallback((state: SaveState, retry?: () => void) => {
    setSaveState(state)
    retrySaveRef.current = retry
  }, [])

  const handleRegisterController = useCallback((ctrl: DocumentEditorController) => {
    editorCtrlRef.current = ctrl
  }, [])

  const handleSignOut = async () => {
    await editorCtrlRef.current.flush()
    await onLogout()
    navigate('/login', { replace: true })
  }

  const handleDeleteEverything = async () => {
    await onDeleteAccount()
    navigate('/login', { replace: true })
  }

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-background text-foreground">
      {/* Mobile sidebar backdrop */}
      {sidebarOpen && (
        <div
          className="fixed inset-0 z-20 bg-black/35 md:hidden"
          onClick={() => setSidebarOpen(false)}
        />
      )}

      {/* Left Sidebar */}
      <aside
        className={cn(
          'fixed inset-y-0 left-0 z-30 flex w-[248px] shrink-0 flex-col border-r border-border/60 bg-sidebar transition-transform duration-150 md:static md:translate-x-0',
          sidebarOpen ? 'translate-x-0' : '-translate-x-full md:hidden',
        )}
      >
        <div className="flex items-center gap-1 px-2.5 pb-1.5 pt-2.5">
          <div className="min-w-0 flex-1">
            <WorkspaceSwitcher
              currentUserId={user.id}
              workspaces={workspaces}
              activeWorkspace={activeWorkspace}
              onSwitch={(ws) => {
                void navigateToDoc(ws.id, ws.rootDocumentId)
              }}
              onCreate={handleCreateWorkspace}
              onUpdate={handleUpdateWorkspace}
              onDelete={handleDeleteWorkspace}
              onLeave={handleLeaveWorkspace}
              onWorkspacesRefresh={refreshWorkspaces}
            />
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="Collapse sidebar"
            title="Collapse sidebar"
            onClick={() => setSidebarOpen(false)}
            className="shrink-0 text-muted-foreground/75 hover:text-foreground"
          >
            <PanelLeftClose className="h-4 w-4" />
          </Button>
        </div>

        <div className="space-y-0.5 px-2.5 py-1.5">
          <button
            type="button"
            onClick={() => setSearchOpen(true)}
            className="flex w-full items-center justify-between rounded-md px-2 py-1.5 text-[13.5px] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
          >
            <span className="flex items-center gap-2">
              <Search className="h-3.5 w-3.5" />
              Search
            </span>
            <kbd className="rounded border border-border/75 bg-background/75 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground/80">
              ⌘K
            </kbd>
          </button>

          {rootDoc && (
            <button
              type="button"
              onClick={() => void handleCreateChild(rootDoc.id)}
              className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-[13.5px] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
            >
              <Plus className="h-3.5 w-3.5" />
              New page
            </button>
          )}
        </div>

        <div className="px-4 pb-1 pt-3 text-[11px] font-medium uppercase tracking-[0.05em] text-muted-foreground/70">
          Pages
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto">
          {workspaceId && (
            <DocumentTree
              key={workspaceId}
              workspaceId={workspaceId}
              items={treeItems}
              activeDocId={docId}
              onSelect={(targetDocId) => {
                void navigateToDoc(workspaceId, targetDocId)
              }}
              onCreateChild={(parentId) => {
                void handleCreateChild(parentId)
              }}
              onDelete={(doc) => {
                void handleDeleteDoc(doc)
              }}
              onMove={(movingDocId, newParentId, position) => {
                void handleMoveDoc(movingDocId, newParentId, position)
              }}
            />
          )}
        </div>

        <div className="space-y-0.5 border-t border-border/50 p-2">
          <button
            type="button"
            onClick={() => setTrashOpen(true)}
            aria-label="Trash"
            className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <span className="flex items-center gap-2">
              <Trash2 className="h-3.5 w-3.5 shrink-0" />
              <span>Trash</span>
            </span>
            {trashCount > 0 && (
              <span className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                {trashCount}
              </span>
            )}
          </button>

          <button
            type="button"
            onClick={() => setUserSettingsOpen(true)}
            aria-label="User settings"
            className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <span className="truncate font-medium text-foreground/85">
              @{user.username}
            </span>
            <Settings className="h-3.5 w-3.5 shrink-0" />
          </button>
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-11 shrink-0 items-center justify-between gap-3 bg-background/90 px-3 backdrop-blur-sm sm:px-5">
          <div className="flex min-w-0 items-center gap-1.5">
            {!sidebarOpen && (
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Open sidebar"
                title="Open sidebar"
                onClick={() => setSidebarOpen(true)}
                className="shrink-0 text-muted-foreground"
              >
                <PanelLeft className="h-4 w-4" />
              </Button>
            )}

            <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-0.5 text-[13px]">
              {breadcrumbs.map((crumb, idx) => {
                const isLast = idx === breadcrumbs.length - 1
                const showDbCrumbBefore =
                  isLast &&
                  activeDoc?.id === crumb.id &&
                  Boolean(activeDoc.databaseContext)
                return (
                  <div key={crumb.id} className="flex min-w-0 items-center gap-0.5">
                    {idx > 0 && (
                      <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground/45" />
                    )}
                    {showDbCrumbBefore && activeDoc?.databaseContext && (
                      <>
                        <button
                          type="button"
                          onClick={() =>
                            workspaceId &&
                            void navigateToDoc(workspaceId, activeDoc.databaseContext!.hostDocumentId)
                          }
                          title="Back to database"
                          className="flex min-w-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
                        >
                          <Database className="h-3 w-3 shrink-0" />
                          <span className="max-w-[140px] truncate">
                            {activeDoc.databaseContext.title || 'Database'}
                          </span>
                        </button>
                        <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground/45" />
                      </>
                    )}
                    {isLast ? (
                      <span className="flex min-w-0 items-center gap-1.5 rounded-md px-1.5 py-0.5 font-medium text-foreground/90">
                        {crumb.icon && (
                          <DocumentIcon icon={crumb.icon} isRoot={crumb.isRoot} />
                        )}
                        <span className="truncate">{crumb.title || 'Untitled'}</span>
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={() =>
                          workspaceId && void navigateToDoc(workspaceId, crumb.id)
                        }
                        className="flex min-w-0 items-center gap-1.5 rounded-md px-1.5 py-0.5 text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
                      >
                        {crumb.icon && (
                          <DocumentIcon icon={crumb.icon} isRoot={crumb.isRoot} />
                        )}
                        <span className="truncate">{crumb.title || 'Untitled'}</span>
                      </button>
                    )}
                  </div>
                )
              })}
            </nav>
          </div>

          <div className="flex shrink-0 items-center gap-2 text-[12px] text-muted-foreground/70">
            {activeDoc && (
              <>
                <button
                  type="button"
                  onClick={() => void handleOpenHistory()}
                  title="Version history"
                  aria-label="Version history"
                  className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[12px] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
                >
                  <History className="size-3.5" />
                  <span className="hidden sm:inline">History</span>
                </button>
                <button
                  type="button"
                  onClick={() => void handleToggleFullWidth()}
                  title={activeDoc.fullWidth ? 'Switch to standard width' : 'Expand to full width'}
                  aria-label={activeDoc.fullWidth ? 'Switch to standard width' : 'Expand to full width'}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-md px-2 py-1 text-[12px] transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer',
                    activeDoc.fullWidth ? 'bg-accent/60 text-foreground' : 'text-muted-foreground',
                  )}
                >
                  {activeDoc.fullWidth ? (
                    <>
                      <Minimize2 className="size-3.5" />
                      <span className="hidden sm:inline">Full width</span>
                    </>
                  ) : (
                    <>
                      <Maximize2 className="size-3.5" />
                      <span className="hidden sm:inline">Full width</span>
                    </>
                  )}
                </button>
              </>
            )}
            {saveState === 'saving' && (
              <span className="flex items-center gap-1.5">
                <Loader2 className="size-3.5 animate-spin" />
                Saving…
              </span>
            )}
            {saveState === 'unsaved' && <span>Unsaved</span>}
            {saveState === 'saved' && activeDoc && (
              syncNotice ? (
                <span className="flex items-center gap-1 text-foreground/80">
                  <RefreshCw className="size-3" />
                  {syncNotice}
                </span>
              ) : (
                <span className="flex items-center gap-1 text-muted-foreground/60">
                  <Check className="size-3.5" />
                  Saved
                </span>
              )
            )}
            {saveState === 'conflict' && (
              <span className="flex items-center gap-1 font-medium text-amber-600 dark:text-amber-400">
                <AlertTriangle className="size-3.5" />
                Conflict
              </span>
            )}
            {saveState === 'error' && (
              <button
                type="button"
                onClick={() => retrySaveRef.current?.()}
                className="flex items-center gap-1 rounded px-2 py-0.5 font-medium text-destructive hover:bg-destructive/10 cursor-pointer"
              >
                <AlertCircle className="size-3.5" />
                Save failed — Retry
              </button>
            )}
          </div>
        </header>

        {error && (
          <div className="flex items-center justify-between border-b border-destructive/25 bg-destructive/10 px-4 py-2 text-sm text-destructive">
            <span>{error}</span>
            <button
              type="button"
              onClick={() => setError(null)}
              className="text-xs font-medium underline cursor-pointer"
            >
              Dismiss
            </button>
          </div>
        )}

        <main ref={mainScrollRef} className="min-h-0 flex-1 overflow-y-auto">
          {loadingDoc ? (
            <div className="mx-auto flex w-full max-w-[900px] items-center gap-2 px-6 py-16 text-sm text-muted-foreground sm:px-14 md:px-20">
              <Loader2 className="size-4 animate-spin" />
              Loading document…
            </div>
          ) : activeDoc && workspaceId ? (
            <DocumentEditor
              key={`${activeDoc.id}:${docEpoch}`}
              workspaceId={workspaceId}
              document={activeDoc}
              treeItems={treeItems}
              theme={theme}
              onTitleLiveChange={handleTitleLiveChange}
              onIconLiveChange={handleIconLiveChange}
              onDocumentSaved={handleDocumentSaved}
              onApplyRemoteDocument={(serverDoc) => applyRemoteDocument(serverDoc, false)}
              onSaveConflictCopy={handleSaveConflictCopy}
              onRequestSync={() => {
                void syncWorkspace({ refreshDoc: true, refreshTree: true })
              }}
              onSaveStateChange={handleSaveStateChange}
              onRegisterController={handleRegisterController}
              onNavigateInternal={(path) => {
                void navigateToInternalPath(path)
              }}
              onNavigateDoc={(targetDocId) => {
                void navigateToDoc(workspaceId, targetDocId)
              }}
              onCreateChild={(parentId) => {
                void handleCreateChild(parentId)
              }}
              onTrashChanged={() => {
                void handleRefreshTrashCount()
              }}
            />
          ) : (
            <div className="mx-auto w-full max-w-[900px] px-6 py-16 text-sm text-muted-foreground sm:px-14 md:px-20">
              Select a document from the sidebar.
            </div>
          )}
        </main>
      </div>

      {workspaceId && (
        <>
          <QuickSearchModal
            open={searchOpen}
            onOpenChange={setSearchOpen}
            workspaceId={workspaceId}
            workspaceName={activeWorkspace?.name ?? 'workspace'}
            treeItems={treeItems}
            onSelectDoc={(targetDocId) => {
              void navigateToDoc(workspaceId, targetDocId)
            }}
          />
          <TrashModal
            open={trashOpen}
            onOpenChange={setTrashOpen}
            workspaceId={workspaceId}
            workspaceName={activeWorkspace?.name ?? 'workspace'}
            onChanged={(remainingCount, restoredDoc) => {
              setTrashCount(remainingCount)
              if (restoredDoc) {
                void loadTree(workspaceId)
              }
            }}
          />
          {activeDoc && (
            <VersionHistoryModal
              open={historyOpen}
              onOpenChange={setHistoryOpen}
              workspaceId={workspaceId}
              currentDoc={activeDoc}
              treeItems={treeItems}
              theme={theme}
              onRestored={handleRestoredRevision}
              onSaveRevisionAsCopy={handleSaveRevisionAsCopy}
            />
          )}
        </>
      )}

      <UserSettingsDialog
        open={userSettingsOpen}
        onOpenChange={setUserSettingsOpen}
        user={user}
        workspaces={workspaces}
        themePreference={themePreference}
        onThemePreferenceChange={onThemePreferenceChange}
        onLogout={handleSignOut}
        onDeleteAccount={handleDeleteEverything}
      />
    </div>
  )
}
