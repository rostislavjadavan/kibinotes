import { useEffect, useMemo, useRef, useState } from 'react'
import {
  DndContext,
  DragOverlay,
  PointerSensor,
  closestCorners,
  pointerWithin,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type CollisionDetection,
  type DragEndEvent,
  type DragMoveEvent,
  type DragOverEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import { Plus, Trash2 } from 'lucide-react'
import type { DatabaseProperty, DatabaseRow, SelectOption } from '@/api/client'
import { DocumentIcon } from '@/components/DocumentIcon'
import { PropertyDisplay } from '@/components/database/PropertyValueEditor'
import {
  getSelectOptions,
  getTagColor,
  groupRowsForBoard,
  makeOptionId,
  nextTagColor,
  type BoardGroup,
} from '@/lib/databaseView'
import { cn } from '@/lib/utils'

interface BoardViewProps {
  groupProperty: DatabaseProperty | undefined
  visibleProperties: DatabaseProperty[]
  rows: DatabaseRow[]
  allRows: DatabaseRow[]
  onOpenRow: (rowId: string) => void
  onCreateRow: (initialProperties?: Record<string, unknown>) => void
  onMoveCard: (
    rowId: string,
    groupPropertyId: string,
    nextGroupValue: string | null,
    nextPosition?: number,
  ) => void
  onDeleteRow: (rowId: string) => void
  onAddGroupOption: (property: DatabaseProperty, nextOptions: SelectOption[]) => Promise<void>
  onCreateDefaultStatusProperty: () => Promise<void>
}

interface DropIndicator {
  groupId: string
  targetRowId: string | null
  placement: 'before' | 'after' | 'end'
}

// Prefer direct pointer hits (card or lane-end bottom drop zone), falling back to closestCorners.
const boardCollisionDetection: CollisionDetection = (args) => {
  const hits = pointerWithin(args)
  if (hits.length > 0) {
    // Prioritize specific card or lane-end targets over the outer lane wrapper.
    const specific = hits.find((h) => {
      const id = String(h.id)
      return id.startsWith('card-drop:') || id.startsWith('lane-end:')
    })
    return specific ? [specific] : [hits[0]]
  }
  return closestCorners(args)
}

interface CardContentProps {
  row: DatabaseRow
  displayProperties: DatabaseProperty[]
  onOpenRow: (rowId: string) => void
  onDeleteRow: (rowId: string) => void
  isOverlay?: boolean
}

function BoardCardContent({
  row,
  displayProperties,
  onOpenRow,
  onDeleteRow,
  isOverlay = false,
}: CardContentProps) {
  return (
    <div
      onClick={() => !isOverlay && onOpenRow(row.id)}
      className={cn(
        'group/card relative rounded-lg border border-border/80 bg-card p-2.5 text-left shadow-2xs transition-all',
        isOverlay
          ? 'w-[248px] rotate-[1deg] shadow-lg ring-1 ring-ring/40'
          : 'hover:border-border hover:bg-accent/35 cursor-pointer',
      )}
    >
      <div className="flex items-start justify-between gap-1.5">
        <div className="flex min-w-0 items-start gap-1.5">
          <span className="mt-0.5 shrink-0">
            <DocumentIcon icon={row.icon} className="size-3.5" />
          </span>
          <span className="line-clamp-2 text-[13px] font-medium leading-snug text-foreground">
            {row.title || 'Untitled'}
          </span>
        </div>
        {!isOverlay && (
          <button
            type="button"
            title="Move to Trash"
            aria-label={`Move ${row.title || 'Untitled'} to Trash`}
            onClick={(e) => {
              e.stopPropagation()
              onDeleteRow(row.id)
            }}
            className="flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity hover:bg-destructive/15 hover:text-destructive group-hover/card:opacity-100 cursor-pointer"
          >
            <Trash2 className="size-3" />
          </button>
        )}
      </div>

      {displayProperties.length > 0 && (
        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          {displayProperties.map((prop) => {
            const val = row.properties?.[prop.id]
            if (
              prop.type !== 'checkbox' &&
              (val === null ||
                val === undefined ||
                val === '' ||
                (Array.isArray(val) && val.length === 0))
            ) {
              return null
            }
            return <PropertyDisplay key={prop.id} property={prop} value={val} />
          })}
        </div>
      )}
    </div>
  )
}

interface DraggableBoardCardProps {
  row: DatabaseRow
  groupId: string
  displayProperties: DatabaseProperty[]
  dropPlacement: 'before' | 'after' | null
  onOpenRow: (rowId: string) => void
  onDeleteRow: (rowId: string) => void
}

function DraggableBoardCard({
  row,
  groupId,
  displayProperties,
  dropPlacement,
  onOpenRow,
  onDeleteRow,
}: DraggableBoardCardProps) {
  const { attributes, listeners, setNodeRef: setDragRef, isDragging } = useDraggable({
    id: `card:${row.id}`,
    data: { type: 'card', rowId: row.id, groupId },
  })
  const { setNodeRef: setDropRef } = useDroppable({
    id: `card-drop:${row.id}`,
    data: { type: 'card', rowId: row.id, groupId },
  })

  return (
    <div
      ref={(node) => {
        setDragRef(node)
        setDropRef(node)
      }}
      {...attributes}
      {...listeners}
      className={cn(
        'relative transition-opacity',
        isDragging && 'opacity-35',
        !isDragging &&
          dropPlacement === 'before' &&
          'before:pointer-events-none before:absolute before:-top-1.5 before:inset-x-0 before:h-0.5 before:rounded-full before:bg-sky-500',
        !isDragging &&
          dropPlacement === 'after' &&
          'after:pointer-events-none after:absolute after:-bottom-1.5 after:inset-x-0 after:h-0.5 after:rounded-full after:bg-sky-500',
      )}
    >
      <BoardCardContent
        row={row}
        displayProperties={displayProperties}
        onOpenRow={onOpenRow}
        onDeleteRow={onDeleteRow}
      />
    </div>
  )
}

interface BoardColumnProps {
  group: BoardGroup
  groupPropertyId: string
  displayProperties: DatabaseProperty[]
  dropIndicator: DropIndicator | null
  onOpenRow: (rowId: string) => void
  onCreateRow: (initialProperties?: Record<string, unknown>) => void
  onDeleteRow: (rowId: string) => void
}

function BoardColumn({
  group,
  groupPropertyId,
  displayProperties,
  dropIndicator,
  onOpenRow,
  onCreateRow,
  onDeleteRow,
}: BoardColumnProps) {
  const { setNodeRef: setLaneRef } = useDroppable({
    id: `lane:${group.id}`,
    data: { type: 'lane', groupId: group.id },
  })
  const { setNodeRef: setLaneEndRef } = useDroppable({
    id: `lane-end:${group.id}`,
    data: { type: 'lane-end', groupId: group.id },
  })
  const tone = getTagColor(group.color)
  const isLaneHighlighted = dropIndicator?.groupId === group.id
  const showEndBar = isLaneHighlighted && dropIndicator?.placement === 'end'

  return (
    <div
      ref={setLaneRef}
      className={cn(
        'flex w-[264px] shrink-0 flex-col rounded-xl border border-transparent bg-muted/45 p-2 transition-colors',
        isLaneHighlighted && 'border-sky-500/45 bg-sky-500/[0.06]',
      )}
    >
      <div className="mb-2 flex items-center justify-between gap-2 px-1">
        <div className="flex min-w-0 items-center gap-1.5">
          {group.isEmptyGroup ? (
            <span className="truncate text-[12px] font-medium text-muted-foreground">
              {group.label}
            </span>
          ) : (
            <span
              className={cn(
                'inline-flex max-w-[190px] items-center truncate rounded px-1.5 py-0.5 text-[12px] font-medium leading-tight',
                tone.bg,
                tone.text,
              )}
            >
              <span className="truncate">{group.label}</span>
            </span>
          )}
          <span className="text-[11.5px] font-medium text-muted-foreground/75 tabular-nums">
            {group.rows.length}
          </span>
        </div>
        <button
          type="button"
          title={`New item in ${group.label}`}
          onClick={() =>
            onCreateRow(group.isEmptyGroup ? undefined : { [groupPropertyId]: group.id })
          }
          className="flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
        >
          <Plus className="size-3.5" />
        </button>
      </div>

      <div className="flex min-h-[24px] flex-col gap-2">
        {group.rows.map((row) => (
          <DraggableBoardCard
            key={row.id}
            row={row}
            groupId={group.id}
            displayProperties={displayProperties}
            dropPlacement={
              dropIndicator?.targetRowId === row.id &&
              (dropIndicator.placement === 'before' || dropIndicator.placement === 'after')
                ? dropIndicator.placement
                : null
            }
            onOpenRow={onOpenRow}
            onDeleteRow={onDeleteRow}
          />
        ))}
      </div>

      {/* Dedicated bottom drop zone so dropping at the end of a column always works cleanly */}
      <div ref={setLaneEndRef} className="relative flex flex-1 flex-col pt-2">
        {showEndBar && (
          <div className="pointer-events-none absolute top-0.5 inset-x-0 h-0.5 rounded-full bg-sky-500" />
        )}
        <button
          type="button"
          onClick={() =>
            onCreateRow(group.isEmptyGroup ? undefined : { [groupPropertyId]: group.id })
          }
          className="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-[12.5px] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
        >
          <Plus className="size-3.5" />
          New
        </button>
      </div>
    </div>
  )
}

export function BoardView({
  groupProperty,
  visibleProperties,
  rows,
  allRows,
  onOpenRow,
  onCreateRow,
  onMoveCard,
  onDeleteRow,
  onAddGroupOption,
  onCreateDefaultStatusProperty,
}: BoardViewProps) {
  const [activeRowId, setActiveRowId] = useState<string | null>(null)
  const [dropIndicator, setDropIndicator] = useState<DropIndicator | null>(null)
  const [addingGroup, setAddingGroup] = useState(false)
  const [newGroupLabel, setNewGroupLabel] = useState('')

  const pointerYRef = useRef<number | null>(null)
  const dropIndicatorRef = useRef<DropIndicator | null>(null)

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 5 },
    }),
  )

  useEffect(() => {
    if (!activeRowId) return
    const onPointerMove = (e: PointerEvent) => {
      pointerYRef.current = e.clientY
    }
    window.addEventListener('pointermove', onPointerMove, { passive: true })
    return () => window.removeEventListener('pointermove', onPointerMove)
  }, [activeRowId])

  const groups = useMemo(
    () => groupRowsForBoard(rows, groupProperty),
    [rows, groupProperty],
  )

  // Avoid repeating the grouping Select badge on every card inside its own lane.
  const cardDisplayProps = useMemo(
    () => visibleProperties.filter((p) => p.id !== groupProperty?.id),
    [visibleProperties, groupProperty?.id],
  )

  const activeRow = useMemo(
    () => (activeRowId ? rows.find((r) => r.id === activeRowId) ?? null : null),
    [activeRowId, rows],
  )

  if (!groupProperty) {
    return (
      <div className="flex flex-col items-center justify-center gap-2.5 px-4 py-10 text-center">
        <p className="text-xs text-muted-foreground">
          Board view groups items by a <strong>Select</strong> property, and this database doesn&apos;t have one yet.
        </p>
        <button
          type="button"
          onClick={() => void onCreateDefaultStatusProperty()}
          className="inline-flex items-center gap-1.5 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 cursor-pointer"
        >
          <Plus className="size-3.5" />
          Add Status property
        </button>
      </div>
    )
  }

  const updateDropIndicator = (event: DragOverEvent | DragMoveEvent) => {
    const { active, over } = event
    if (!over) {
      dropIndicatorRef.current = null
      setDropIndicator(null)
      return
    }
    const activeData = active.data.current as { rowId?: string } | undefined
    const overData = over.data.current as
      | { type?: 'lane' | 'lane-end' | 'card'; groupId?: string; rowId?: string }
      | undefined
    if (!overData?.groupId) {
      dropIndicatorRef.current = null
      setDropIndicator(null)
      return
    }

    let next: DropIndicator
    if (overData.type === 'card' && overData.rowId) {
      if (overData.rowId === activeData?.rowId) {
        dropIndicatorRef.current = null
        setDropIndicator(null)
        return
      }
      const midY = over.rect.top + over.rect.height / 2
      const pointerY = pointerYRef.current
      const placement: 'before' | 'after' =
        pointerY !== null && pointerY > midY ? 'after' : 'before'
      next = {
        groupId: overData.groupId,
        targetRowId: overData.rowId,
        placement,
      }
    } else {
      next = {
        groupId: overData.groupId,
        targetRowId: null,
        placement: 'end',
      }
    }

    const prev = dropIndicatorRef.current
    if (
      prev &&
      prev.groupId === next.groupId &&
      prev.targetRowId === next.targetRowId &&
      prev.placement === next.placement
    ) {
      return
    }
    dropIndicatorRef.current = next
    setDropIndicator(next)
  }

  const handleDragStart = (event: DragStartEvent) => {
    const data = event.active.data.current as { rowId?: string } | undefined
    setActiveRowId(data?.rowId ?? null)
    const activator = event.activatorEvent as PointerEvent | MouseEvent | undefined
    pointerYRef.current = typeof activator?.clientY === 'number' ? activator.clientY : null
  }

  const handleDragCancel = () => {
    setActiveRowId(null)
    dropIndicatorRef.current = null
    setDropIndicator(null)
  }

  const handleDragEnd = (event: DragEndEvent) => {
    const indicator = dropIndicatorRef.current
    setActiveRowId(null)
    dropIndicatorRef.current = null
    setDropIndicator(null)

    const { active, over } = event
    const activeData = active.data.current as { rowId?: string; groupId?: string } | undefined
    if (!activeData?.rowId) return

    const overData = over?.data.current as
      | { type?: 'lane' | 'lane-end' | 'card'; groupId?: string; rowId?: string }
      | undefined

    const targetGroupId = indicator?.groupId ?? overData?.groupId
    if (!targetGroupId) return

    const draggedRowId = activeData.rowId
    const nextGroupVal = targetGroupId === '__empty__' ? null : targetGroupId

    const sortedAll = [...allRows]
      .filter((r) => r.id !== draggedRowId)
      .sort((a, b) => a.position - b.position || a.createdAt.localeCompare(b.createdAt))

    let nextPosition: number | undefined

    if (indicator?.targetRowId && indicator.targetRowId !== draggedRowId) {
      const targetIdx = sortedAll.findIndex((r) => r.id === indicator.targetRowId)
      if (targetIdx >= 0) {
        nextPosition = indicator.placement === 'after' ? targetIdx + 1 : targetIdx
      }
    } else if (
      indicator?.placement === 'end' ||
      overData?.type === 'lane' ||
      overData?.type === 'lane-end'
    ) {
      // Place cleanly after the last card currently in the target lane.
      let lastInLaneIdx = -1
      for (let i = 0; i < sortedAll.length; i++) {
        const val = sortedAll[i].properties?.[groupProperty.id]
        const rowGroupId = typeof val === 'string' && val ? val : '__empty__'
        if (rowGroupId === targetGroupId) {
          lastInLaneIdx = i
        }
      }
      nextPosition = lastInLaneIdx >= 0 ? lastInLaneIdx + 1 : sortedAll.length
    } else if (overData?.type === 'card' && overData.rowId && overData.rowId !== draggedRowId) {
      const targetIdx = sortedAll.findIndex((r) => r.id === overData.rowId)
      if (targetIdx >= 0) {
        nextPosition = targetIdx
      }
    }

    onMoveCard(draggedRowId, groupProperty.id, nextGroupVal, nextPosition)
  }

  const submitNewGroup = async (e: React.FormEvent) => {
    e.preventDefault()
    const label = newGroupLabel.trim()
    if (!label) return
    const existing = getSelectOptions(groupProperty)
    const newOpt: SelectOption = {
      id: makeOptionId(),
      label,
      color: nextTagColor(existing.length),
    }
    await onAddGroupOption(groupProperty, [...existing, newOpt])
    setNewGroupLabel('')
    setAddingGroup(false)
  }

  return (
    <div className="w-full overflow-x-auto px-2 py-3">
      <DndContext
        sensors={sensors}
        collisionDetection={boardCollisionDetection}
        onDragStart={handleDragStart}
        onDragOver={updateDropIndicator}
        onDragMove={updateDropIndicator}
        onDragCancel={handleDragCancel}
        onDragEnd={handleDragEnd}
      >
        <div className="flex items-stretch gap-3">
          {groups.map((group) => (
            <BoardColumn
              key={group.id}
              group={group}
              groupPropertyId={groupProperty.id}
              displayProperties={cardDisplayProps}
              dropIndicator={dropIndicator}
              onOpenRow={onOpenRow}
              onCreateRow={onCreateRow}
              onDeleteRow={onDeleteRow}
            />
          ))}

          <div className="w-[220px] shrink-0">
            {addingGroup ? (
              <form
                onSubmit={(e) => void submitNewGroup(e)}
                className="space-y-2 rounded-xl border border-border bg-card p-2.5 shadow-xs"
              >
                <input
                  type="text"
                  autoFocus
                  value={newGroupLabel}
                  onChange={(e) => setNewGroupLabel(e.target.value)}
                  placeholder="Group name…"
                  maxLength={60}
                  className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
                />
                <div className="flex justify-end gap-1">
                  <button
                    type="button"
                    onClick={() => {
                      setAddingGroup(false)
                      setNewGroupLabel('')
                    }}
                    className="rounded px-2 py-1 text-xs text-muted-foreground hover:bg-accent cursor-pointer"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={!newGroupLabel.trim()}
                    className="rounded bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground disabled:opacity-40 cursor-pointer"
                  >
                    Add
                  </button>
                </div>
              </form>
            ) : (
              <button
                type="button"
                onClick={() => setAddingGroup(true)}
                className="flex w-full items-center gap-1.5 rounded-xl border border-dashed border-border/80 px-3 py-2 text-xs font-medium text-muted-foreground transition-colors hover:border-border hover:bg-accent/50 hover:text-foreground cursor-pointer"
              >
                <Plus className="size-3.5" />
                Add group
              </button>
            )}
          </div>
        </div>

        <DragOverlay>
          {activeRow ? (
            <BoardCardContent
              row={activeRow}
              displayProperties={cardDisplayProps}
              onOpenRow={onOpenRow}
              onDeleteRow={onDeleteRow}
              isOverlay
            />
          ) : null}
        </DragOverlay>
      </DndContext>
    </div>
  )
}
