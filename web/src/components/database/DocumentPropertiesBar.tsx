import { useEffect, useRef, useState } from 'react'
import { Database, Plus } from 'lucide-react'
import {
  api,
  type DatabaseProperty,
  type DatabasePropertyType,
  type DocumentDatabaseContext,
  type DocumentDetail,
  type SelectOption,
} from '@/api/client'
import { PropertyIcon } from '@/components/database/PropertyIcon'
import { PropertyValueEditor } from '@/components/database/PropertyValueEditor'
import { PROPERTY_TYPES } from '@/lib/databaseView'

interface DocumentPropertiesBarProps {
  workspaceId: string
  docId: string
  databaseContext: DocumentDatabaseContext
  initialValues: Record<string, unknown>
  onNavigateDoc: (docId: string) => void
  onDocumentUpdated?: (doc: DocumentDetail) => void
}

export function DocumentPropertiesBar({
  workspaceId,
  docId,
  databaseContext,
  initialValues,
  onNavigateDoc,
  onDocumentUpdated,
}: DocumentPropertiesBarProps) {
  const [properties, setProperties] = useState<DatabaseProperty[]>(databaseContext.properties)
  const [values, setValues] = useState<Record<string, unknown>>(initialValues)
  const [addingProp, setAddingProp] = useState(false)
  const [newPropName, setNewPropName] = useState('')
  const [newPropType, setNewPropType] = useState<DatabasePropertyType>('text')
  const [creating, setCreating] = useState(false)
  const addPopoverRef = useRef<HTMLDivElement>(null)
  const addInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    setProperties(databaseContext.properties)
  }, [databaseContext.properties])

  useEffect(() => {
    setValues(initialValues)
  }, [initialValues, docId])

  useEffect(() => {
    if (!addingProp) return
    window.setTimeout(() => addInputRef.current?.focus(), 0)
    const onMouseDown = (e: MouseEvent) => {
      if (addPopoverRef.current && !addPopoverRef.current.contains(e.target as Node)) {
        setAddingProp(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setAddingProp(false)
    }
    document.addEventListener('mousedown', onMouseDown)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onMouseDown)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [addingProp])

  const handleChangeValue = async (propId: string, nextVal: unknown) => {
    setValues((prev) => {
      const next = { ...prev }
      if (nextVal === null || nextVal === undefined) {
        delete next[propId]
      } else {
        next[propId] = nextVal
      }
      return next
    })
    try {
      const updated = await api.documents.update(workspaceId, docId, {
        properties: { [propId]: nextVal ?? null },
      })
      onDocumentUpdated?.(updated)
    } catch {
      // Keep UI responsive; next reload syncs canonical state
    }
  }

  const handleUpdateOptions = async (prop: DatabaseProperty, nextOptions: SelectOption[]) => {
    setProperties((prev) =>
      prev.map((p) => (p.id === prop.id ? { ...p, config: { ...p.config, options: nextOptions } } : p)),
    )
    try {
      const updated = await api.databases.updateProperty(
        workspaceId,
        databaseContext.id,
        prop.id,
        { config: { options: nextOptions } },
      )
      setProperties((prev) => prev.map((p) => (p.id === prop.id ? updated : p)))
    } catch {
      // ignore
    }
  }

  const handleAddProperty = async (e: React.FormEvent) => {
    e.preventDefault()
    const name = newPropName.trim()
    if (!name || creating) return
    setCreating(true)
    try {
      const created = await api.databases.createProperty(workspaceId, databaseContext.id, {
        name,
        type: newPropType,
      })
      setProperties((prev) => [...prev, created])
      setNewPropName('')
      setNewPropType('text')
      setAddingProp(false)
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="mb-6 border-y border-border/60 py-3">
      <div className="mb-2 flex items-center justify-between">
        <button
          type="button"
          onClick={() => onNavigateDoc(databaseContext.hostDocumentId)}
          className="inline-flex items-center gap-1.5 rounded-md px-1.5 py-0.5 text-[11.5px] font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
        >
          <Database className="size-3" />
          <span>{databaseContext.title || 'Untitled database'}</span>
        </button>
      </div>

      <div className="space-y-0.5">
        {properties.map((prop) => (
          <div
            key={prop.id}
            className="grid grid-cols-[140px_minmax(0,1fr)] items-center gap-2 sm:grid-cols-[168px_minmax(0,1fr)]"
          >
            <div className="flex min-w-0 items-center gap-2 rounded px-1.5 py-1 text-[13px] text-muted-foreground">
              <PropertyIcon type={prop.type} />
              <span className="truncate">{prop.name}</span>
            </div>
            <div className="min-w-0">
              <PropertyValueEditor
                property={prop}
                value={values[prop.id]}
                onChange={(val) => void handleChangeValue(prop.id, val)}
                onUpdateOptions={
                  prop.type === 'select' || prop.type === 'multi_select'
                    ? (opts) => handleUpdateOptions(prop, opts)
                    : undefined
                }
              />
            </div>
          </div>
        ))}
      </div>

      <div ref={addPopoverRef} className="relative mt-1.5">
        <button
          type="button"
          onClick={() => setAddingProp((prev) => !prev)}
          className="inline-flex items-center gap-1.5 rounded-md px-1.5 py-1 text-[12.5px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
        >
          <Plus className="size-3.5" />
          Add a property
        </button>

        {addingProp && (
          <form
            onSubmit={(e) => void handleAddProperty(e)}
            className="absolute left-0 top-full z-40 mt-1 w-64 space-y-2 rounded-lg border border-border bg-popover p-2.5 text-popover-foreground shadow-lg"
          >
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              New property
            </div>
            <input
              ref={addInputRef}
              type="text"
              value={newPropName}
              onChange={(e) => setNewPropName(e.target.value)}
              placeholder="Property name"
              maxLength={80}
              className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
            />
            <select
              value={newPropType}
              onChange={(e) => setNewPropType(e.target.value as DatabasePropertyType)}
              className="w-full rounded-md border border-border bg-background px-2 py-1 text-xs outline-none focus:border-ring"
            >
              {PROPERTY_TYPES.map((pt) => (
                <option key={pt.type} value={pt.type}>
                  {pt.label}
                </option>
              ))}
            </select>
            <div className="flex justify-end gap-1.5 pt-0.5">
              <button
                type="button"
                onClick={() => setAddingProp(false)}
                className="rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={!newPropName.trim() || creating}
                className="rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:opacity-40 cursor-pointer"
              >
                Add
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  )
}
