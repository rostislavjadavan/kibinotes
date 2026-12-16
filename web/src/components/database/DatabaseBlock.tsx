import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { createReactBlockSpec } from '@blocknote/react'
import {
  ArrowUpDown,
  Database,
  Eye,
  EyeOff,
  Filter,
  Kanban,
  List,
  Loader2,
  MoreHorizontal,
  Plus,
  SlidersHorizontal,
  Table2,
  Trash2,
} from 'lucide-react'
import {
  api,
  ApiError,
  type DatabaseDetail,
  type DatabaseProperty,
  type DatabasePropertyType,
  type DatabaseView,
  type DatabaseViewConfig,
  type DatabaseViewType,
  type SelectOption,
} from '@/api/client'
import { PageLinkContext } from '@/components/PageLinkInline'
import { TableView } from '@/components/database/TableView'
import { ListView } from '@/components/database/ListView'
import { BoardView } from '@/components/database/BoardView'
import {
  FilterPopover,
  PropertiesPopover,
  SortPopover,
} from '@/components/database/DatabaseToolbarPopovers'
import {
  applyViewFilterAndSort,
  getVisibleProperties,
  makeOptionId,
} from '@/lib/databaseView'
import { cn } from '@/lib/utils'

const VIEW_TYPE_OPTIONS: Array<{ type: DatabaseViewType; label: string }> = [
  { type: 'table', label: 'Table' },
  { type: 'board', label: 'Board' },
  { type: 'list', label: 'List' },
]

function ViewTypeIcon({ type, className }: { type: DatabaseViewType; className?: string }) {
  const cls = cn('size-3.5 shrink-0', className)
  switch (type) {
    case 'table':
      return <Table2 className={cls} />
    case 'board':
      return <Kanban className={cls} />
    case 'list':
      return <List className={cls} />
  }
}

export const DatabaseBlock = createReactBlockSpec(
  {
    type: 'database',
    propSchema: {
      databaseId: { default: '' },
    },
    content: 'none',
  },
  {
    parse: (el) => {
      const container = el.classList.contains('kibinotes-database-block')
        ? el
        : el.querySelector('.kibinotes-database-block')
      if (!container) return undefined
      const databaseId = container.getAttribute('data-database-id') ?? ''
      return { databaseId }
    },
    render: ({ block, editor }) => {
      const { workspaceId, onNavigateDoc, onTrashChanged } =
        useContext(PageLinkContext)
      const databaseId = (block.props.databaseId || '').trim()

      const [detail, setDetail] = useState<DatabaseDetail | null>(null)
      const [loading, setLoading] = useState(true)
      const [missing, setMissing] = useState(false)
      const [error, setError] = useState<string | null>(null)

      const [activeViewId, setActiveViewId] = useState<string>('')
      const [titleDraft, setTitleDraft] = useState('')
      const [editingTitle, setEditingTitle] = useState(false)

      const [openMenu, setOpenMenu] = useState<
        'none' | 'filter' | 'sort' | 'properties' | 'addView' | 'dbMenu' | 'editView'
      >('none')
      const [editingViewId, setEditingViewId] = useState<string | null>(null)
      const [viewNameDraft, setViewNameDraft] = useState('')
      const [confirmDeleteDb, setConfirmDeleteDb] = useState(false)

      const toolbarRef = useRef<HTMLDivElement>(null)
      const titleInputRef = useRef<HTMLInputElement>(null)
      const editingTitleRef = useRef(editingTitle)
      editingTitleRef.current = editingTitle

      const loadDatabase = useCallback(
        async (opts?: { silent?: boolean }) => {
          if (!workspaceId || !databaseId) {
            setLoading(false)
            setMissing(true)
            return
          }
          if (!opts?.silent) {
            setLoading(true)
          }
          setError(null)
          setMissing(false)
          try {
            const data = await api.databases.get(workspaceId, databaseId)
            setDetail(data)
            if (!editingTitleRef.current) {
              setTitleDraft(data.database.title)
            }
            setActiveViewId((prev) =>
              prev && data.views.some((v) => v.id === prev)
                ? prev
                : (data.views[0]?.id ?? ''),
            )
          } catch (err) {
            if (err instanceof ApiError && err.status === 404) {
              setMissing(true)
            } else if (!opts?.silent) {
              setError('Failed to load database.')
            }
          } finally {
            if (!opts?.silent) {
              setLoading(false)
            }
          }
        },
        [workspaceId, databaseId],
      )

      useEffect(() => {
        void loadDatabase()
      }, [loadDatabase])

      useEffect(() => {
        if (!workspaceId || !databaseId) return
        const handleSync = (e: Event) => {
          const detail = (e as CustomEvent<{ workspaceId?: string; databaseId?: string }>).detail
          if (detail?.workspaceId && detail.workspaceId !== workspaceId) return
          if (detail?.databaseId && detail.databaseId !== databaseId) return
          void loadDatabase({ silent: true })
        }
        window.addEventListener('kibinotes:database-sync', handleSync)
        return () => window.removeEventListener('kibinotes:database-sync', handleSync)
      }, [workspaceId, databaseId, loadDatabase])

      useEffect(() => {
        if (editingTitle) {
          window.setTimeout(() => titleInputRef.current?.focus(), 0)
        }
      }, [editingTitle])

      useEffect(() => {
        if (openMenu === 'none') return
        const onMouseDown = (e: MouseEvent) => {
          if (toolbarRef.current && !toolbarRef.current.contains(e.target as Node)) {
            setOpenMenu('none')
            setEditingViewId(null)
            setConfirmDeleteDb(false)
          }
        }
        const onKeyDown = (e: KeyboardEvent) => {
          if (e.key === 'Escape') {
            setOpenMenu('none')
            setEditingViewId(null)
            setConfirmDeleteDb(false)
          }
        }
        document.addEventListener('mousedown', onMouseDown)
        window.addEventListener('keydown', onKeyDown)
        return () => {
          document.removeEventListener('mousedown', onMouseDown)
          window.removeEventListener('keydown', onKeyDown)
        }
      }, [openMenu])

      const activeView = useMemo<DatabaseView | undefined>(() => {
        if (!detail) return undefined
        return detail.views.find((v) => v.id === activeViewId) ?? detail.views[0]
      }, [detail, activeViewId])

      const visibleProperties = useMemo(
        () => (detail ? getVisibleProperties(detail.properties, activeView) : []),
        [detail, activeView],
      )

      const filteredRows = useMemo(
        () =>
          detail
            ? applyViewFilterAndSort(detail.rows, detail.properties, activeView?.config)
            : [],
        [detail, activeView],
      )

      const groupProperty = useMemo(() => {
        if (!detail || !activeView) return undefined
        const selectProps = detail.properties.filter((p) => p.type === 'select')
        if (selectProps.length === 0) return undefined
        const chosenId = activeView.config?.groupByPropertyId
        return selectProps.find((p) => p.id === chosenId) ?? selectProps[0]
      }, [detail, activeView])

      const commitDatabaseTitle = async () => {
        setEditingTitle(false)
        if (!detail || !workspaceId) return
        const normalized = titleDraft.trim() || 'Untitled database'
        setTitleDraft(normalized)
        if (normalized === detail.database.title) return
        setDetail((prev) =>
          prev ? { ...prev, database: { ...prev.database, title: normalized } } : prev,
        )
        try {
          await api.databases.update(workspaceId, detail.database.id, { title: normalized })
        } catch {
          void loadDatabase()
        }
      }

      const handleToggleShowTitle = async () => {
        if (!detail || !workspaceId) return
        const nextShow = !detail.database.showTitle
        setOpenMenu('none')
        setConfirmDeleteDb(false)
        setDetail((prev) =>
          prev ? { ...prev, database: { ...prev.database, showTitle: nextShow } } : prev,
        )
        try {
          await api.databases.update(workspaceId, detail.database.id, { showTitle: nextShow })
        } catch {
          void loadDatabase()
        }
      }

      const handleDeleteDatabase = async () => {
        if (!detail || !workspaceId) return
        try {
          await api.databases.delete(workspaceId, detail.database.id)
          onTrashChanged()
          editor.removeBlocks([block])
        } catch {
          setError('Could not delete database.')
        }
      }

      const handleCreateView = async (type: DatabaseViewType) => {
        if (!detail || !workspaceId) return
        setOpenMenu('none')
        try {
          const created = await api.databases.createView(workspaceId, detail.database.id, {
            type,
          })
          setDetail((prev) => (prev ? { ...prev, views: [...prev.views, created] } : prev))
          setActiveViewId(created.id)
        } catch {
          setError('Could not create view.')
        }
      }

      const handleUpdateView = async (
        view: DatabaseView,
        patch: { name?: string; type?: DatabaseViewType; config?: DatabaseViewConfig },
      ) => {
        if (!detail || !workspaceId) return
        const nextView: DatabaseView = {
          ...view,
          name: patch.name ?? view.name,
          type: patch.type ?? view.type,
          config: patch.config ?? view.config,
        }
        setDetail((prev) =>
          prev
            ? { ...prev, views: prev.views.map((v) => (v.id === view.id ? nextView : v)) }
            : prev,
        )
        try {
          const updated = await api.databases.updateView(
            workspaceId,
            detail.database.id,
            view.id,
            patch,
          )
          setDetail((prev) =>
            prev
              ? { ...prev, views: prev.views.map((v) => (v.id === view.id ? updated : v)) }
              : prev,
          )
        } catch {
          void loadDatabase()
        }
      }

      const handleUpdateActiveViewConfig = (patch: Partial<DatabaseViewConfig>) => {
        if (!activeView) return
        const merged: DatabaseViewConfig = { ...(activeView.config ?? {}), ...patch }
        void handleUpdateView(activeView, { config: merged })
      }

      const handleDeleteView = async (viewId: string) => {
        if (!detail || !workspaceId || detail.views.length <= 1) return
        setOpenMenu('none')
        setEditingViewId(null)
        const remaining = detail.views.filter((v) => v.id !== viewId)
        setDetail((prev) => (prev ? { ...prev, views: remaining } : prev))
        if (activeViewId === viewId) {
          setActiveViewId(remaining[0]?.id ?? '')
        }
        try {
          await api.databases.deleteView(workspaceId, detail.database.id, viewId)
        } catch {
          void loadDatabase()
        }
      }

      const handleCreateProperty = async (
        name: string,
        type: DatabasePropertyType,
        config?: { options?: SelectOption[] },
      ) => {
        if (!detail || !workspaceId) return
        try {
          const created = await api.databases.createProperty(
            workspaceId,
            detail.database.id,
            { name, type, config },
          )
          setDetail((prev) => {
            if (!prev) return prev
            const nextViews = prev.views.map((v) => {
              const vis = Array.isArray(v.config?.visiblePropertyIds)
                ? [...v.config.visiblePropertyIds, created.id]
                : [...prev.properties.map((p) => p.id), created.id]
              return {
                ...v,
                config: {
                  ...v.config,
                  visiblePropertyIds: vis,
                  ...(type === 'select' && !v.config?.groupByPropertyId
                    ? { groupByPropertyId: created.id }
                    : {}),
                },
              }
            })
            return {
              ...prev,
              properties: [...prev.properties, created],
              views: nextViews,
            }
          })
        } catch {
          setError('Could not add property.')
        }
      }

      const handleUpdateProperty = async (
        propertyId: string,
        patch: {
          name?: string
          type?: DatabasePropertyType
          config?: { options?: SelectOption[] }
        },
      ) => {
        if (!detail || !workspaceId) return
        setDetail((prev) =>
          prev
            ? {
                ...prev,
                properties: prev.properties.map((p) =>
                  p.id === propertyId
                    ? {
                        ...p,
                        name: patch.name ?? p.name,
                        type: patch.type ?? p.type,
                        config: patch.config ? { ...p.config, ...patch.config } : p.config,
                      }
                    : p,
                ),
              }
            : prev,
        )
        try {
          const updated = await api.databases.updateProperty(
            workspaceId,
            detail.database.id,
            propertyId,
            patch,
          )
          setDetail((prev) =>
            prev
              ? {
                  ...prev,
                  properties: prev.properties.map((p) => (p.id === propertyId ? updated : p)),
                }
              : prev,
          )
        } catch {
          void loadDatabase()
        }
      }

      const handleDeleteProperty = async (propertyId: string) => {
        if (!detail || !workspaceId) return
        setDetail((prev) =>
          prev
            ? {
                ...prev,
                properties: prev.properties.filter((p) => p.id !== propertyId),
              }
            : prev,
        )
        try {
          await api.databases.deleteProperty(workspaceId, detail.database.id, propertyId)
        } catch {
          void loadDatabase()
        }
      }

      const handleReorderProperties = async (orderedIds: string[]) => {
        if (!detail || !workspaceId) return
        const byId = new Map(detail.properties.map((p) => [p.id, p]))
        const reordered = orderedIds
          .map((id, position) => {
            const p = byId.get(id)
            return p ? { ...p, position } : null
          })
          .filter((p): p is DatabaseProperty => Boolean(p))
        setDetail((prev) => (prev ? { ...prev, properties: reordered } : prev))
        try {
          await api.databases.reorderProperties(workspaceId, detail.database.id, orderedIds)
        } catch {
          void loadDatabase()
        }
      }

      const handleCreateRow = async (initialProperties?: Record<string, unknown>) => {
        if (!detail || !workspaceId) return
        try {
          const created = await api.databases.createRow(workspaceId, detail.database.id, {
            title: 'Untitled',
            properties: initialProperties,
          })
          setDetail((prev) => (prev ? { ...prev, rows: [...prev.rows, created] } : prev))
        } catch {
          setError('Could not create item.')
        }
      }

      const handleUpdateRow = async (
        rowId: string,
        patch: {
          title?: string
          properties?: Record<string, unknown>
          position?: number
        },
      ) => {
        if (!detail || !workspaceId) return
        setDetail((prev) => {
          if (!prev) return prev
          let nextRows = prev.rows.map((r) => {
            if (r.id !== rowId) return r
            const nextProps = { ...r.properties }
            if (patch.properties) {
              for (const [k, v] of Object.entries(patch.properties)) {
                if (v === null || v === undefined) {
                  delete nextProps[k]
                } else {
                  nextProps[k] = v
                }
              }
            }
            return {
              ...r,
              title: patch.title ?? r.title,
              properties: nextProps,
            }
          })

          if (patch.position !== undefined) {
            const sorted = [...nextRows].sort((a, b) => a.position - b.position)
            const target = sorted.find((r) => r.id === rowId)
            const others = sorted.filter((r) => r.id !== rowId)
            if (target) {
              const clamped = Math.max(0, Math.min(patch.position, others.length))
              others.splice(clamped, 0, target)
              nextRows = others.map((r, idx) => ({ ...r, position: idx }))
            }
          }

          return { ...prev, rows: nextRows }
        })

        try {
          const updated = await api.databases.updateRow(
            workspaceId,
            detail.database.id,
            rowId,
            patch,
          )
          setDetail((prev) =>
            prev
              ? {
                  ...prev,
                  rows: prev.rows.map((r) => (r.id === rowId ? { ...r, ...updated } : r)),
                }
              : prev,
          )
        } catch {
          void loadDatabase()
        }
      }

      const handleMoveCard = (
        rowId: string,
        groupPropertyId: string,
        nextGroupValue: string | null,
        nextPosition?: number,
      ) => {
        void handleUpdateRow(rowId, {
          properties: { [groupPropertyId]: nextGroupValue },
          ...(nextPosition !== undefined ? { position: nextPosition } : {}),
        })
      }

      const handleDeleteRow = async (rowId: string) => {
        if (!detail || !workspaceId) return
        setDetail((prev) =>
          prev ? { ...prev, rows: prev.rows.filter((r) => r.id !== rowId) } : prev,
        )
        try {
          await api.documents.delete(workspaceId, rowId)
          onTrashChanged()
        } catch {
          void loadDatabase()
        }
      }

      const handleCreateDefaultStatusProperty = async () => {
        await handleCreateProperty('Status', 'select', {
          options: [
            { id: makeOptionId(), label: 'To Do', color: 'gray' },
            { id: makeOptionId(), label: 'In Progress', color: 'blue' },
            { id: makeOptionId(), label: 'Done', color: 'green' },
          ],
        })
      }

      if (loading) {
        return (
          <div
            contentEditable={false}
            data-database-id={databaseId}
            className="kibinotes-database-block my-3 flex items-center gap-2 rounded-xl border border-border/75 bg-card/40 px-4 py-6 text-xs text-muted-foreground select-none"
          >
            <Loader2 className="size-3.5 animate-spin" />
            Loading database…
          </div>
        )
      }

      if (missing || !detail) {
        return (
          <div
            contentEditable={false}
            data-database-id={databaseId}
            className="kibinotes-database-block my-3 flex items-center justify-between gap-3 rounded-xl border border-dashed border-border bg-muted/30 px-4 py-3 text-xs text-muted-foreground select-none"
          >
            <span className="flex items-center gap-2">
              <Database className="size-3.5" />
              <span>{error || 'This database is no longer available (it may be in Trash).'}</span>
            </span>
            {editor.isEditable && (
              <button
                type="button"
                onClick={() => editor.removeBlocks([block])}
                className="rounded px-2 py-1 text-xs font-medium text-foreground hover:bg-accent cursor-pointer"
              >
                Remove block
              </button>
            )}
          </div>
        )
      }

      const filterCount = activeView?.config?.filters?.length ?? 0
      const sortCount = activeView?.config?.sorts?.length ?? 0
      const showTitle = detail.database.showTitle !== false

      const dbOptionsMenu = (
        <div className="relative flex shrink-0 items-center">
          <button
            type="button"
            title="Database options"
            aria-label="Database options"
            onClick={() => {
              setConfirmDeleteDb(false)
              setOpenMenu((cur) => (cur === 'dbMenu' ? 'none' : 'dbMenu'))
            }}
            className="flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <MoreHorizontal className="size-3.5" />
          </button>

          {openMenu === 'dbMenu' && (
            <div
              onMouseDown={(e) => e.stopPropagation()}
              className="absolute right-0 top-full z-40 mt-1 w-56 rounded-lg border border-border bg-popover p-1.5 text-popover-foreground shadow-lg"
            >
              {!confirmDeleteDb ? (
                <div className="space-y-0.5">
                  <button
                    type="button"
                    onClick={() => void handleToggleShowTitle()}
                    className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs text-foreground hover:bg-accent cursor-pointer"
                  >
                    {showTitle ? (
                      <>
                        <EyeOff className="size-3.5 text-muted-foreground" />
                        Hide database title
                      </>
                    ) : (
                      <>
                        <Eye className="size-3.5 text-muted-foreground" />
                        Show database title
                      </>
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmDeleteDb(true)}
                    className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs text-destructive hover:bg-destructive/10 cursor-pointer"
                  >
                    <Trash2 className="size-3.5" />
                    Delete database
                  </button>
                </div>
              ) : (
                <div className="space-y-2 p-1.5">
                  <p className="text-[11.5px] leading-snug text-muted-foreground">
                    Move this database and its{' '}
                    <strong className="text-foreground">{detail.rows.length}</strong>{' '}
                    {detail.rows.length === 1 ? 'item' : 'items'} to Trash?
                  </p>
                  <div className="flex justify-end gap-1.5">
                    <button
                      type="button"
                      onClick={() => setConfirmDeleteDb(false)}
                      className="rounded px-2 py-1 text-xs text-muted-foreground hover:bg-accent cursor-pointer"
                    >
                      Cancel
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDeleteDatabase()}
                      className="rounded bg-destructive px-2.5 py-1 text-xs font-medium text-destructive-foreground hover:opacity-90 cursor-pointer"
                    >
                      Delete
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      )

      return (
        <div
          contentEditable={false}
          data-database-id={databaseId}
          onKeyDown={(e) => {
            // Keep typing inside database controls isolated from BlockNote shortcuts.
            e.stopPropagation()
          }}
          className="kibinotes-database-block bn-drag-exclude w-full rounded-xl border border-border/80 bg-background select-none"
        >
          {/* Header: Database title (optional) + view tabs + toolbar */}
          <div ref={toolbarRef} className={cn('border-b border-border/70 px-3', showTitle ? 'pt-2.5' : 'pt-1.5')}>
            {showTitle && (
              <div className="mb-2 flex items-center justify-between gap-2">
                <div className="flex min-w-0 flex-1 items-center gap-1.5">
                  <Database className="size-4 shrink-0 text-muted-foreground/80" />
                  {editingTitle ? (
                    <input
                      ref={titleInputRef}
                      type="text"
                      value={titleDraft}
                      maxLength={120}
                      onChange={(e) => setTitleDraft(e.target.value)}
                      onBlur={() => void commitDatabaseTitle()}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          void commitDatabaseTitle()
                        } else if (e.key === 'Escape') {
                          setTitleDraft(detail.database.title)
                          setEditingTitle(false)
                        }
                      }}
                      className="min-w-0 flex-1 rounded bg-accent/70 px-1.5 py-0.5 text-[15px] font-semibold text-foreground outline-none ring-1 ring-ring/50"
                    />
                  ) : (
                    <button
                      type="button"
                      onClick={() => {
                        setTitleDraft(detail.database.title)
                        setEditingTitle(true)
                      }}
                      className="truncate rounded px-1 py-0.5 text-left text-[15px] font-semibold text-foreground transition-colors hover:bg-accent/70 cursor-text"
                    >
                      {detail.database.title || 'Untitled database'}
                    </button>
                  )}
                </div>

                {dbOptionsMenu}
              </div>
            )}

            {/* Bottom row: View tabs + Filter/Sort/Properties/+New */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex min-w-0 items-center gap-0.5 overflow-x-auto pb-1">
                {detail.views.map((view) => {
                  const isActive = view.id === activeView?.id
                  return (
                    <div key={view.id} className="relative">
                      <button
                        type="button"
                        onClick={() => {
                          if (isActive) {
                            setEditingViewId(view.id)
                            setViewNameDraft(view.name)
                            setOpenMenu((cur) => (cur === 'editView' ? 'none' : 'editView'))
                          } else {
                            setActiveViewId(view.id)
                            setOpenMenu('none')
                          }
                        }}
                        title={isActive ? 'Click to rename or edit view' : `Switch to ${view.name}`}
                        className={cn(
                          'inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-[12.5px] font-medium transition-colors cursor-pointer',
                          isActive
                            ? 'bg-accent text-foreground'
                            : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                        )}
                      >
                        <ViewTypeIcon type={view.type} />
                        <span className="max-w-[140px] truncate">{view.name}</span>
                      </button>

                      {openMenu === 'editView' && editingViewId === view.id && (
                        <div
                          onMouseDown={(e) => e.stopPropagation()}
                          className="absolute left-0 top-full z-40 mt-1.5 w-52 space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
                        >
                          <input
                            type="text"
                            autoFocus
                            value={viewNameDraft}
                            maxLength={80}
                            onChange={(e) => setViewNameDraft(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && viewNameDraft.trim()) {
                                e.preventDefault()
                                void handleUpdateView(view, { name: viewNameDraft.trim() })
                                setOpenMenu('none')
                              }
                            }}
                            className="w-full rounded border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
                          />

                          <div className="space-y-1">
                            <div className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                              Layout
                            </div>
                            <div className="grid grid-cols-2 gap-1">
                              {VIEW_TYPE_OPTIONS.map((opt) => (
                                <button
                                  key={opt.type}
                                  type="button"
                                  onClick={() => {
                                    void handleUpdateView(view, { type: opt.type })
                                    setOpenMenu('none')
                                  }}
                                  className={cn(
                                    'flex items-center gap-1.5 rounded px-2 py-1 text-xs transition-colors cursor-pointer',
                                    view.type === opt.type
                                      ? 'bg-accent font-medium text-foreground'
                                      : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                                  )}
                                >
                                  <ViewTypeIcon type={opt.type} />
                                  {opt.label}
                                </button>
                              ))}
                            </div>
                          </div>

                          <div className="flex items-center justify-between border-t border-border/60 pt-2">
                            {detail.views.length > 1 ? (
                              <button
                                type="button"
                                onClick={() => void handleDeleteView(view.id)}
                                className="inline-flex items-center gap-1 rounded px-1.5 py-1 text-xs text-destructive hover:bg-destructive/10 cursor-pointer"
                              >
                                <Trash2 className="size-3" />
                                Delete
                              </button>
                            ) : (
                              <span />
                            )}
                            <button
                              type="button"
                              onClick={() => {
                                if (viewNameDraft.trim() && viewNameDraft.trim() !== view.name) {
                                  void handleUpdateView(view, { name: viewNameDraft.trim() })
                                }
                                setOpenMenu('none')
                              }}
                              className="rounded bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground cursor-pointer"
                            >
                              Done
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  )
                })}

                <div className="relative">
                  <button
                    type="button"
                    title="Add view"
                    aria-label="Add view"
                    onClick={() => setOpenMenu((cur) => (cur === 'addView' ? 'none' : 'addView'))}
                    className="flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
                  >
                    <Plus className="size-3.5" />
                  </button>

                  {openMenu === 'addView' && (
                    <div
                      onMouseDown={(e) => e.stopPropagation()}
                      className="absolute left-0 top-full z-40 mt-1.5 w-40 space-y-0.5 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
                    >
                      {VIEW_TYPE_OPTIONS.map((opt) => (
                        <button
                          key={opt.type}
                          type="button"
                          onClick={() => void handleCreateView(opt.type)}
                          className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs text-foreground hover:bg-accent cursor-pointer"
                        >
                          <ViewTypeIcon type={opt.type} className="text-muted-foreground" />
                          {opt.label}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </div>

              {/* Right Toolbar Controls */}
              <div className="relative flex shrink-0 items-center gap-1 pb-1.5">
                <button
                  type="button"
                  onClick={() => setOpenMenu((cur) => (cur === 'filter' ? 'none' : 'filter'))}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer',
                    filterCount > 0 || openMenu === 'filter'
                      ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300'
                      : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                  )}
                >
                  <Filter className="size-3.5" />
                  <span className="hidden sm:inline">Filter</span>
                  {filterCount > 0 && <span>({filterCount})</span>}
                </button>

                <button
                  type="button"
                  onClick={() => setOpenMenu((cur) => (cur === 'sort' ? 'none' : 'sort'))}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer',
                    sortCount > 0 || openMenu === 'sort'
                      ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300'
                      : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                  )}
                >
                  <ArrowUpDown className="size-3.5" />
                  <span className="hidden sm:inline">Sort</span>
                  {sortCount > 0 && <span>({sortCount})</span>}
                </button>

                <button
                  type="button"
                  onClick={() =>
                    setOpenMenu((cur) => (cur === 'properties' ? 'none' : 'properties'))
                  }
                  className={cn(
                    'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors cursor-pointer',
                    openMenu === 'properties'
                      ? 'bg-accent text-foreground'
                      : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                  )}
                >
                  <SlidersHorizontal className="size-3.5" />
                  <span className="hidden sm:inline">Properties</span>
                </button>

                <button
                  type="button"
                  onClick={() => void handleCreateRow()}
                  className="ml-0.5 inline-flex items-center gap-1 rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground transition-opacity hover:opacity-90 cursor-pointer"
                >
                  <Plus className="size-3.5" />
                  New
                </button>

                {!showTitle && dbOptionsMenu}

                {openMenu === 'filter' && activeView && (
                  <FilterPopover
                    properties={detail.properties}
                    filters={activeView.config?.filters ?? []}
                    onChange={(filters) => handleUpdateActiveViewConfig({ filters })}
                  />
                )}

                {openMenu === 'sort' && activeView && (
                  <SortPopover
                    properties={detail.properties}
                    sorts={activeView.config?.sorts ?? []}
                    onChange={(sorts) => handleUpdateActiveViewConfig({ sorts })}
                  />
                )}

                {openMenu === 'properties' && activeView && (
                  <PropertiesPopover
                    properties={detail.properties}
                    view={activeView}
                    onUpdateViewConfig={handleUpdateActiveViewConfig}
                    onCreateProperty={handleCreateProperty}
                    onDeleteProperty={handleDeleteProperty}
                    onReorderProperties={handleReorderProperties}
                  />
                )}
              </div>
            </div>
          </div>

          {error && (
            <div className="flex items-center justify-between border-b border-destructive/25 bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
              <span>{error}</span>
              <button
                type="button"
                onClick={() => setError(null)}
                className="underline cursor-pointer"
              >
                Dismiss
              </button>
            </div>
          )}

          {/* Active View Body */}
          {activeView?.type === 'table' && (
            <TableView
              properties={visibleProperties}
              rows={filteredRows}
              onOpenRow={onNavigateDoc}
              onCreateRow={() => void handleCreateRow()}
              onUpdateRow={(rowId, patch) => void handleUpdateRow(rowId, patch)}
              onDeleteRow={(rowId) => void handleDeleteRow(rowId)}
              onCreateProperty={(name, type) => handleCreateProperty(name, type)}
              onUpdateProperty={handleUpdateProperty}
              onDeleteProperty={handleDeleteProperty}
            />
          )}

          {activeView?.type === 'list' && (
            <ListView
              properties={visibleProperties}
              rows={filteredRows}
              onOpenRow={onNavigateDoc}
              onCreateRow={() => void handleCreateRow()}
              onDeleteRow={(rowId) => void handleDeleteRow(rowId)}
            />
          )}

          {activeView?.type === 'board' && (
            <BoardView
              groupProperty={groupProperty}
              visibleProperties={visibleProperties}
              rows={filteredRows}
              allRows={detail.rows}
              onOpenRow={onNavigateDoc}
              onCreateRow={(initProps) => void handleCreateRow(initProps)}
              onMoveCard={handleMoveCard}
              onDeleteRow={(rowId) => void handleDeleteRow(rowId)}
              onAddGroupOption={(prop, nextOptions) =>
                handleUpdateProperty(prop.id, { config: { options: nextOptions } })
              }
              onCreateDefaultStatusProperty={handleCreateDefaultStatusProperty}
            />
          )}
        </div>
      )
    },
  },
)
