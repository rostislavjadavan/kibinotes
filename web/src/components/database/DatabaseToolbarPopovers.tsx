import { useState } from 'react'
import { ArrowDown, ArrowUp, Check, Plus, Trash2, X } from 'lucide-react'
import type {
  DatabaseFilterRule,
  DatabaseProperty,
  DatabasePropertyType,
  DatabaseSortRule,
  DatabaseView,
  DatabaseViewConfig,
} from '@/api/client'
import { PropertyIcon } from '@/components/database/PropertyIcon'
import { getFilterOperators, getSelectOptions, PROPERTY_TYPES } from '@/lib/databaseView'
import { cn } from '@/lib/utils'

interface FilterPopoverProps {
  properties: DatabaseProperty[]
  filters: DatabaseFilterRule[]
  onChange: (next: DatabaseFilterRule[]) => void
}

export function FilterPopover({ properties, filters, onChange }: FilterPopoverProps) {
  const propById = new Map(properties.map((p) => [p.id, p]))

  const addRule = () => {
    const firstProp = properties[0]
    const propertyId = firstProp ? firstProp.id : 'title'
    const type: DatabasePropertyType | 'title' = firstProp ? firstProp.type : 'title'
    const firstOp = getFilterOperators(type)[0]?.op ?? 'contains'
    onChange([...filters, { propertyId, op: firstOp, value: '' }])
  }

  const updateRule = (idx: number, patch: Partial<DatabaseFilterRule>) => {
    const next = filters.map((rule, i) => {
      if (i !== idx) return rule
      const merged = { ...rule, ...patch }
      if (patch.propertyId && patch.propertyId !== rule.propertyId) {
        const nextType: DatabasePropertyType | 'title' =
          patch.propertyId === 'title'
            ? 'title'
            : (propById.get(patch.propertyId)?.type ?? 'text')
        merged.op = getFilterOperators(nextType)[0]?.op ?? 'contains'
        merged.value = ''
      }
      return merged
    })
    onChange(next)
  }

  const removeRule = (idx: number) => {
    onChange(filters.filter((_, i) => i !== idx))
  }

  return (
    <div
      onMouseDown={(e) => e.stopPropagation()}
      className="absolute right-0 top-full z-40 mt-1.5 w-[340px] max-w-[90vw] space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
    >
      <div className="flex items-center justify-between">
        <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
          Filters (Match all)
        </span>
        {filters.length > 0 && (
          <button
            type="button"
            onClick={() => onChange([])}
            className="text-[11px] text-muted-foreground hover:text-foreground cursor-pointer"
          >
            Clear all
          </button>
        )}
      </div>

      {filters.length === 0 ? (
        <div className="py-1 text-xs text-muted-foreground">No active filters.</div>
      ) : (
        <div className="space-y-1.5">
          {filters.map((rule, idx) => {
            const prop = rule.propertyId === 'title' ? undefined : propById.get(rule.propertyId)
            const type: DatabasePropertyType | 'title' =
              rule.propertyId === 'title' ? 'title' : (prop?.type ?? 'text')
            const ops = getFilterOperators(type)
            const currentOp = ops.find((o) => o.op === rule.op) ?? ops[0]
            const options = prop ? getSelectOptions(prop) : []

            return (
              <div key={idx} className="flex items-center gap-1">
                <select
                  value={rule.propertyId}
                  onChange={(e) => updateRule(idx, { propertyId: e.target.value })}
                  className="w-[100px] truncate rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
                >
                  <option value="title">Name</option>
                  {properties.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </select>

                <select
                  value={rule.op}
                  onChange={(e) => updateRule(idx, { op: e.target.value })}
                  className="w-[96px] truncate rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
                >
                  {ops.map((o) => (
                    <option key={o.op} value={o.op}>
                      {o.label}
                    </option>
                  ))}
                </select>

                {currentOp?.needsValue ? (
                  type === 'select' || type === 'multi_select' ? (
                    <select
                      value={String(rule.value ?? '')}
                      onChange={(e) => updateRule(idx, { value: e.target.value })}
                      className="min-w-0 flex-1 rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
                    >
                      <option value="">Any…</option>
                      {options.map((opt) => (
                        <option key={opt.id} value={opt.id}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <input
                      type={type === 'number' ? 'number' : type === 'date' ? 'date' : 'text'}
                      value={String(rule.value ?? '')}
                      onChange={(e) => updateRule(idx, { value: e.target.value })}
                      placeholder="Value…"
                      className="min-w-0 flex-1 rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
                    />
                  )
                ) : (
                  <div className="flex-1" />
                )}

                <button
                  type="button"
                  onClick={() => removeRule(idx)}
                  aria-label="Remove filter"
                  className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                >
                  <X className="size-3.5" />
                </button>
              </div>
            )
          })}
        </div>
      )}

      <button
        type="button"
        onClick={addRule}
        className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
      >
        <Plus className="size-3.5" />
        Add filter
      </button>
    </div>
  )
}

interface SortPopoverProps {
  properties: DatabaseProperty[]
  sorts: DatabaseSortRule[]
  onChange: (next: DatabaseSortRule[]) => void
}

export function SortPopover({ properties, sorts, onChange }: SortPopoverProps) {
  const addSort = () => {
    const used = new Set(sorts.map((s) => s.propertyId))
    const nextProp =
      !used.has('title')
        ? 'title'
        : (properties.find((p) => !used.has(p.id))?.id ?? 'updated_at')
    onChange([...sorts, { propertyId: nextProp, direction: 'asc' }])
  }

  return (
    <div
      onMouseDown={(e) => e.stopPropagation()}
      className="absolute right-0 top-full z-40 mt-1.5 w-[280px] space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
    >
      <div className="flex items-center justify-between">
        <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
          Sort
        </span>
        {sorts.length > 0 && (
          <button
            type="button"
            onClick={() => onChange([])}
            className="text-[11px] text-muted-foreground hover:text-foreground cursor-pointer"
          >
            Clear
          </button>
        )}
      </div>

      {sorts.length === 0 ? (
        <div className="py-1 text-xs text-muted-foreground">Manual order (no sort applied).</div>
      ) : (
        <div className="space-y-1.5">
          {sorts.map((sort, idx) => (
            <div key={idx} className="flex items-center gap-1">
              <select
                value={sort.propertyId}
                onChange={(e) =>
                  onChange(
                    sorts.map((s, i) => (i === idx ? { ...s, propertyId: e.target.value } : s)),
                  )
                }
                className="min-w-0 flex-1 rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
              >
                <option value="title">Name</option>
                {properties.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
                <option value="created_at">Created time</option>
                <option value="updated_at">Updated time</option>
              </select>

              <select
                value={sort.direction}
                onChange={(e) =>
                  onChange(
                    sorts.map((s, i) =>
                      i === idx ? { ...s, direction: e.target.value as 'asc' | 'desc' } : s,
                    ),
                  )
                }
                className="w-[92px] rounded border border-border bg-background px-1.5 py-1 text-xs outline-none"
              >
                <option value="asc">Ascending</option>
                <option value="desc">Descending</option>
              </select>

              <button
                type="button"
                onClick={() => onChange(sorts.filter((_, i) => i !== idx))}
                aria-label="Remove sort"
                className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <X className="size-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}

      <button
        type="button"
        onClick={addSort}
        className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
      >
        <Plus className="size-3.5" />
        Add sort
      </button>
    </div>
  )
}

interface PropertiesPopoverProps {
  properties: DatabaseProperty[]
  view: DatabaseView
  onUpdateViewConfig: (patch: Partial<DatabaseViewConfig>) => void
  onCreateProperty: (name: string, type: DatabasePropertyType) => Promise<void>
  onDeleteProperty: (propertyId: string) => Promise<void>
  onReorderProperties: (orderedIds: string[]) => Promise<void>
}

export function PropertiesPopover({
  properties,
  view,
  onUpdateViewConfig,
  onCreateProperty,
  onDeleteProperty,
  onReorderProperties,
}: PropertiesPopoverProps) {
  const [adding, setAdding] = useState(false)
  const [newName, setNewName] = useState('')
  const [newType, setNewType] = useState<DatabasePropertyType>('text')

  const visibleIds = Array.isArray(view.config?.visiblePropertyIds)
    ? view.config.visiblePropertyIds
    : properties.map((p) => p.id)
  const visibleSet = new Set(visibleIds)

  const selectProps = properties.filter((p) => p.type === 'select')

  const toggleVisibility = (propId: string) => {
    const next = visibleSet.has(propId)
      ? visibleIds.filter((id) => id !== propId)
      : [...visibleIds, propId]
    onUpdateViewConfig({ visiblePropertyIds: next })
  }

  const moveProperty = (idx: number, delta: -1 | 1) => {
    const targetIdx = idx + delta
    if (targetIdx < 0 || targetIdx >= properties.length) return
    const ordered = properties.map((p) => p.id)
    const [item] = ordered.splice(idx, 1)
    ordered.splice(targetIdx, 0, item)
    void onReorderProperties(ordered)
    // Also align visiblePropertyIds order with the new property order
    const nextVis = ordered.filter((id) => visibleSet.has(id))
    onUpdateViewConfig({ visiblePropertyIds: nextVis })
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newName.trim()) return
    await onCreateProperty(newName.trim(), newType)
    setNewName('')
    setNewType('text')
    setAdding(false)
  }

  return (
    <div
      onMouseDown={(e) => e.stopPropagation()}
      className="absolute right-0 top-full z-40 mt-1.5 w-64 space-y-2.5 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
    >
      {view.type === 'board' && (
        <div className="space-y-1 border-b border-border/60 pb-2">
          <label className="block text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            Group by
          </label>
          {selectProps.length === 0 ? (
            <div className="text-xs text-muted-foreground">Add a Select property to group.</div>
          ) : (
            <select
              value={view.config?.groupByPropertyId ?? selectProps[0]?.id ?? ''}
              onChange={(e) => onUpdateViewConfig({ groupByPropertyId: e.target.value })}
              className="w-full rounded border border-border bg-background px-2 py-1 text-xs outline-none"
            >
              {selectProps.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          )}
        </div>
      )}

      <div>
        <div className="mb-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
          Properties
        </div>
        <div className="max-h-56 space-y-0.5 overflow-y-auto">
          {properties.map((prop, idx) => {
            const visible = visibleSet.has(prop.id)
            return (
              <div
                key={prop.id}
                className="group/pitem flex items-center justify-between gap-1 rounded px-1.5 py-1 hover:bg-accent/60"
              >
                <button
                  type="button"
                  onClick={() => toggleVisibility(prop.id)}
                  className="flex min-w-0 flex-1 items-center gap-1.5 text-left text-xs cursor-pointer"
                >
                  <span
                    className={cn(
                      'flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-[3px] border',
                      visible
                        ? 'border-foreground bg-foreground text-background'
                        : 'border-border bg-transparent',
                    )}
                  >
                    {visible && <Check className="size-2.5 stroke-[3]" />}
                  </span>
                  <PropertyIcon type={prop.type} />
                  <span className="truncate">{prop.name}</span>
                </button>

                <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover/pitem:opacity-100">
                  <button
                    type="button"
                    disabled={idx === 0}
                    onClick={() => moveProperty(idx, -1)}
                    title="Move up"
                    className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground disabled:opacity-30 cursor-pointer"
                  >
                    <ArrowUp className="size-3" />
                  </button>
                  <button
                    type="button"
                    disabled={idx === properties.length - 1}
                    onClick={() => moveProperty(idx, 1)}
                    title="Move down"
                    className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-background hover:text-foreground disabled:opacity-30 cursor-pointer"
                  >
                    <ArrowDown className="size-3" />
                  </button>
                  <button
                    type="button"
                    onClick={() => void onDeleteProperty(prop.id)}
                    title="Delete property"
                    className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-destructive/15 hover:text-destructive cursor-pointer"
                  >
                    <Trash2 className="size-3" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      </div>

      {adding ? (
        <form onSubmit={(e) => void handleCreate(e)} className="space-y-1.5 border-t border-border/60 pt-2">
          <input
            type="text"
            autoFocus
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            placeholder="Property name"
            maxLength={80}
            className="w-full rounded border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
          />
          <select
            value={newType}
            onChange={(e) => setNewType(e.target.value as DatabasePropertyType)}
            className="w-full rounded border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
          >
            {PROPERTY_TYPES.map((pt) => (
              <option key={pt.type} value={pt.type}>
                {pt.label}
              </option>
            ))}
          </select>
          <div className="flex justify-end gap-1">
            <button
              type="button"
              onClick={() => setAdding(false)}
              className="rounded px-2 py-1 text-xs text-muted-foreground hover:bg-accent cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={!newName.trim()}
              className="rounded bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground disabled:opacity-40 cursor-pointer"
            >
              Add
            </button>
          </div>
        </form>
      ) : (
        <button
          type="button"
          onClick={() => setAdding(true)}
          className="inline-flex w-full items-center gap-1.5 border-t border-border/60 pt-2 text-xs text-muted-foreground hover:text-foreground cursor-pointer"
        >
          <Plus className="size-3.5" />
          New property
        </button>
      )}
    </div>
  )
}
