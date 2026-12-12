import { Plus, Trash2 } from 'lucide-react'
import type { DatabaseProperty, DatabaseRow } from '@/api/client'
import { DocumentIcon } from '@/components/DocumentIcon'
import { PropertyDisplay } from '@/components/database/PropertyValueEditor'

interface ListViewProps {
  properties: DatabaseProperty[]
  rows: DatabaseRow[]
  onOpenRow: (rowId: string) => void
  onCreateRow: () => void
  onDeleteRow: (rowId: string) => void
}

export function ListView({
  properties,
  rows,
  onOpenRow,
  onCreateRow,
  onDeleteRow,
}: ListViewProps) {
  return (
    <div className="w-full divide-y divide-border/55">
      {rows.length === 0 ? (
        <div className="px-3 py-6 text-center text-xs text-muted-foreground">
          No items match this view yet.
        </div>
      ) : (
        rows.map((row) => (
          <div
            key={row.id}
            onClick={() => onOpenRow(row.id)}
            className="group/listrow flex items-center justify-between gap-3 px-2.5 py-2 transition-colors hover:bg-accent/55 cursor-pointer"
          >
            <div className="flex min-w-0 items-center gap-2">
              <DocumentIcon icon={row.icon} className="size-3.5 shrink-0" />
              <span className="truncate text-[13.5px] font-medium text-foreground">
                {row.title || 'Untitled'}
              </span>
            </div>

            <div className="flex shrink-0 items-center gap-2">
              <div className="hidden flex-wrap items-center justify-end gap-2 sm:flex">
                {properties.map((prop) => {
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
                  return (
                    <div key={prop.id} className="flex items-center">
                      <PropertyDisplay property={prop} value={val} />
                    </div>
                  )
                })}
              </div>

              <button
                type="button"
                title="Move to Trash"
                aria-label={`Move ${row.title || 'Untitled'} to Trash`}
                onClick={(e) => {
                  e.stopPropagation()
                  onDeleteRow(row.id)
                }}
                className="flex h-6 w-6 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity hover:bg-destructive/15 hover:text-destructive group-hover/listrow:opacity-100 focus-visible:opacity-100 cursor-pointer"
              >
                <Trash2 className="size-3.5" />
              </button>
            </div>
          </div>
        ))
      )}

      <div className="flex items-center justify-between px-2 py-1.5">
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
