import { useEffect, useRef, useState } from 'react'
import { ArrowUpRight, Plus, Trash2 } from 'lucide-react'
import type {
  DatabaseProperty,
  DatabasePropertyType,
  DatabaseRow,
  SelectOption,
} from '@/api/client'
import { DocumentIcon } from '@/components/DocumentIcon'
import { PropertyIcon } from '@/components/database/PropertyIcon'
import { PropertyValueEditor } from '@/components/database/PropertyValueEditor'
import { PROPERTY_TYPES } from '@/lib/databaseView'
import { cn } from '@/lib/utils'

interface TableViewProps {
  properties: DatabaseProperty[]
  rows: DatabaseRow[]
  onOpenRow: (rowId: string) => void
  onCreateRow: () => void
  onUpdateRow: (
    rowId: string,
    patch: { title?: string; properties?: Record<string, unknown> },
  ) => void
  onDeleteRow: (rowId: string) => void
  onCreateProperty: (name: string, type: DatabasePropertyType) => Promise<void>
  onUpdateProperty: (
    propertyId: string,
    patch: { name?: string; type?: DatabasePropertyType; config?: { options?: SelectOption[] } },
  ) => Promise<void>
  onDeleteProperty: (propertyId: string) => Promise<void>
}

export function TableView({
  properties,
  rows,
  onOpenRow,
  onCreateRow,
  onUpdateRow,
  onDeleteRow,
  onCreateProperty,
  onUpdateProperty,
  onDeleteProperty,
}: TableViewProps) {
  const [editingTitleRowId, setEditingTitleRowId] = useState<string | null>(null)
  const [titleDraft, setTitleDraft] = useState('')

  const [editingPropId, setEditingPropId] = useState<string | null>(null)
  const [propNameDraft, setPropNameDraft] = useState('')
  const [propTypeDraft, setPropTypeDraft] = useState<DatabasePropertyType>('text')

  const [addingProp, setAddingProp] = useState(false)
  const [newPropName, setNewPropName] = useState('')
  const [newPropType, setNewPropType] = useState<DatabasePropertyType>('text')

  const menuRef = useRef<HTMLDivElement>(null)
  const titleInputRef = useRef<HTMLInputElement>(null)
  const newPropInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (editingTitleRowId) {
      window.setTimeout(() => titleInputRef.current?.focus(), 0)
    }
  }, [editingTitleRowId])

  useEffect(() => {
    if (addingProp) {
      window.setTimeout(() => newPropInputRef.current?.focus(), 0)
    }
  }, [addingProp])

  useEffect(() => {
    if (!editingPropId && !addingProp) return
    const onMouseDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setEditingPropId(null)
        setAddingProp(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setEditingPropId(null)
        setAddingProp(false)
      }
    }
    document.addEventListener('mousedown', onMouseDown)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onMouseDown)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [editingPropId, addingProp])

  const commitTitle = (row: DatabaseRow) => {
    setEditingTitleRowId(null)
    const normalized = titleDraft.trim() || 'Untitled'
    if (normalized !== row.title) {
      onUpdateRow(row.id, { title: normalized })
    }
  }

  const openPropMenu = (prop: DatabaseProperty) => {
    setAddingProp(false)
    setEditingPropId((cur) => {
      if (cur === prop.id) return null
      setPropNameDraft(prop.name)
      setPropTypeDraft(prop.type)
      return prop.id
    })
  }

  const savePropEdit = async (prop: DatabaseProperty) => {
    const trimmed = propNameDraft.trim()
    if (!trimmed) return
    const patch: { name?: string; type?: DatabasePropertyType } = {}
    if (trimmed !== prop.name) patch.name = trimmed
    if (propTypeDraft !== prop.type) patch.type = propTypeDraft
    if (Object.keys(patch).length > 0) {
      await onUpdateProperty(prop.id, patch)
    }
    setEditingPropId(null)
  }

  const submitNewProp = async (e: React.FormEvent) => {
    e.preventDefault()
    const name = newPropName.trim()
    if (!name) return
    await onCreateProperty(name, newPropType)
    setNewPropName('')
    setNewPropType('text')
    setAddingProp(false)
  }

  return (
    <div className="w-full overflow-x-auto">
      <table className="w-full border-collapse text-left text-[13px]">
        <thead>
          <tr className="border-b border-border/80 text-[12px] font-medium text-muted-foreground">
            <th className="sticky left-0 z-10 min-w-[230px] max-w-[340px] border-r border-border/60 bg-background/95 px-2.5 py-2 font-medium backdrop-blur-xs">
              <div className="flex items-center gap-1.5">
                <PropertyIcon type="title" />
                <span>Name</span>
              </div>
            </th>
            {properties.map((prop) => (
              <th
                key={prop.id}
                className={cn(
                  'relative border-r border-border/60 px-2 py-2 font-medium',
                  prop.type === 'checkbox'
                    ? 'w-[96px] min-w-[96px]'
                    : prop.type === 'number'
                      ? 'min-w-[115px]'
                      : 'min-w-[155px]',
                )}
              >
                <button
                  type="button"
                  onClick={() => openPropMenu(prop)}
                  className="flex w-full items-center gap-1.5 rounded px-1 py-0.5 text-left transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
                >
                  <PropertyIcon type={prop.type} />
                  <span className="truncate">{prop.name}</span>
                </button>

                {editingPropId === prop.id && (
                  <div
                    ref={menuRef}
                    onMouseDown={(e) => e.stopPropagation()}
                    className="absolute left-1 top-full z-40 mt-1 w-56 space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
                  >
                    <input
                      type="text"
                      value={propNameDraft}
                      onChange={(e) => setPropNameDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          void savePropEdit(prop)
                        }
                      }}
                      maxLength={80}
                      className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs font-normal text-foreground outline-none focus:border-ring"
                    />
                    <div className="space-y-1">
                      <label className="block text-[10.5px] font-medium uppercase tracking-wider text-muted-foreground">
                        Type
                      </label>
                      <select
                        value={propTypeDraft}
                        onChange={(e) => setPropTypeDraft(e.target.value as DatabasePropertyType)}
                        className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs font-normal text-foreground outline-none focus:border-ring"
                      >
                        {PROPERTY_TYPES.map((pt) => (
                          <option key={pt.type} value={pt.type}>
                            {pt.label}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div className="flex items-center justify-between border-t border-border/60 pt-2">
                      <button
                        type="button"
                        onClick={() => {
                          setEditingPropId(null)
                          void onDeleteProperty(prop.id)
                        }}
                        className="inline-flex items-center gap-1 rounded px-1.5 py-1 text-xs font-normal text-destructive hover:bg-destructive/10 cursor-pointer"
                      >
                        <Trash2 className="size-3" />
                        Delete
                      </button>
                      <button
                        type="button"
                        onClick={() => void savePropEdit(prop)}
                        className="rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 cursor-pointer"
                      >
                        Save
                      </button>
                    </div>
                  </div>
                )}
              </th>
            ))}

            <th className="relative w-10 px-1.5 py-2">
              <button
                type="button"
                title="Add property"
                aria-label="Add property"
                onClick={() => {
                  setEditingPropId(null)
                  setAddingProp((prev) => !prev)
                }}
                className="flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <Plus className="size-3.5" />
              </button>

              {addingProp && (
                <form
                  ref={menuRef as unknown as React.RefObject<HTMLFormElement>}
                  onSubmit={(e) => void submitNewProp(e)}
                  onMouseDown={(e) => e.stopPropagation()}
                  className="absolute right-1 top-full z-40 mt-1 w-60 space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
                >
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                    New property
                  </div>
                  <input
                    ref={newPropInputRef}
                    type="text"
                    value={newPropName}
                    onChange={(e) => setNewPropName(e.target.value)}
                    placeholder="Property name"
                    maxLength={80}
                    className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs font-normal text-foreground outline-none focus:border-ring"
                  />
                  <select
                    value={newPropType}
                    onChange={(e) => setNewPropType(e.target.value as DatabasePropertyType)}
                    className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs font-normal text-foreground outline-none focus:border-ring"
                  >
                    {PROPERTY_TYPES.map((pt) => (
                      <option key={pt.type} value={pt.type}>
                        {pt.label}
                      </option>
                    ))}
                  </select>
                  <div className="flex justify-end gap-1.5">
                    <button
                      type="button"
                      onClick={() => setAddingProp(false)}
                      className="rounded-md px-2 py-1 text-xs font-normal text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      disabled={!newPropName.trim()}
                      className="rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-40 cursor-pointer"
                    >
                      Add
                    </button>
                  </div>
                </form>
              )}
            </th>
          </tr>
        </thead>

        <tbody>
          {rows.map((row) => (
            <tr
              key={row.id}
              className="group/row border-b border-border/60 transition-colors hover:bg-accent/25"
            >
              <td className="sticky left-0 z-[5] min-w-[230px] max-w-[340px] border-r border-border/60 bg-background/95 px-2 py-1 backdrop-blur-xs group-hover/row:bg-accent/25">
                <div className="flex items-center gap-1.5">
                  <DocumentIcon icon={row.icon} className="size-3.5 shrink-0" />
                  {editingTitleRowId === row.id ? (
                    <input
                      ref={titleInputRef}
                      type="text"
                      value={titleDraft}
                      onChange={(e) => setTitleDraft(e.target.value)}
                      onBlur={() => commitTitle(row)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          commitTitle(row)
                        } else if (e.key === 'Escape') {
                          setEditingTitleRowId(null)
                        }
                      }}
                      className="min-w-0 flex-1 rounded bg-accent/80 px-1.5 py-0.5 text-[13px] font-medium text-foreground outline-none ring-1 ring-ring/50"
                    />
                  ) : (
                    <button
                      type="button"
                      onClick={() => {
                        setTitleDraft(row.title)
                        setEditingTitleRowId(row.id)
                      }}
                      className="min-w-0 flex-1 truncate rounded px-1 py-0.5 text-left text-[13px] font-medium text-foreground hover:bg-accent/70 cursor-text"
                    >
                      {row.title || 'Untitled'}
                    </button>
                  )}

                  <button
                    type="button"
                    onClick={() => onOpenRow(row.id)}
                    title="Open page"
                    className="inline-flex shrink-0 items-center gap-0.5 rounded border border-border/75 bg-background px-1.5 py-0.5 text-[11px] font-medium text-muted-foreground opacity-0 shadow-2xs transition-opacity hover:bg-accent hover:text-foreground group-hover/row:opacity-100 focus-visible:opacity-100 cursor-pointer"
                  >
                    <span>Open</span>
                    <ArrowUpRight className="size-3" />
                  </button>
                </div>
              </td>

              {properties.map((prop) => (
                <td key={prop.id} className="border-r border-border/60 px-1.5 py-1 align-middle">
                  <PropertyValueEditor
                    property={prop}
                    value={row.properties?.[prop.id]}
                    compact
                    onChange={(nextVal) =>
                      onUpdateRow(row.id, {
                        properties: { [prop.id]: nextVal ?? null },
                      })
                    }
                    onUpdateOptions={
                      prop.type === 'select' || prop.type === 'multi_select'
                        ? (nextOptions) =>
                            onUpdateProperty(prop.id, { config: { options: nextOptions } })
                        : undefined
                    }
                  />
                </td>
              ))}

              <td className="px-1.5 py-1 text-center">
                <button
                  type="button"
                  title="Move to Trash"
                  aria-label={`Move ${row.title || 'Untitled'} to Trash`}
                  onClick={() => onDeleteRow(row.id)}
                  className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity hover:bg-destructive/15 hover:text-destructive group-hover/row:opacity-100 focus-visible:opacity-100 cursor-pointer"
                >
                  <Trash2 className="size-3.5" />
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>

      <div className="flex items-center justify-between border-b border-border/60 px-2 py-1.5">
        <button
          type="button"
          onClick={onCreateRow}
          className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-[12.5px] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground cursor-pointer"
        >
          <Plus className="size-3.5" />
          New
        </button>
        <span className="px-2 text-[11.5px] text-muted-foreground/75">
          {rows.length} {rows.length === 1 ? 'item' : 'items'}
        </span>
      </div>
    </div>
  )
}
