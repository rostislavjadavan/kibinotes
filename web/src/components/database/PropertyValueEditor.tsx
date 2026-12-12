import { useEffect, useRef, useState } from 'react'
import { Check, ExternalLink, Plus, Trash2, X } from 'lucide-react'
import type { DatabaseProperty, SelectOption } from '@/api/client'
import {
  formatDateDisplay,
  getSelectOptions,
  getTagColor,
  makeOptionId,
  nextTagColor,
  normalizeUrl,
  TAG_COLORS,
} from '@/lib/databaseView'
import { cn } from '@/lib/utils'

interface PropertyBadgeProps {
  property: DatabaseProperty
  value: unknown
  compact?: boolean
}

/** Read-only compact renderer for List and Board cards. */
export function PropertyDisplay({ property, value, compact = true }: PropertyBadgeProps) {
  if (property.type === 'checkbox') {
    const checked = Boolean(value)
    return (
      <span
        className={cn(
          'inline-flex items-center gap-1 text-[11.5px]',
          checked ? 'text-foreground/85' : 'text-muted-foreground/65',
        )}
      >
        <span
          className={cn(
            'inline-flex h-3.5 w-3.5 items-center justify-center rounded-[3px] border',
            checked
              ? 'border-foreground/80 bg-foreground text-background'
              : 'border-border bg-transparent',
          )}
        >
          {checked && <Check className="size-2.5 stroke-[3]" />}
        </span>
        {!compact && <span>{property.name}</span>}
      </span>
    )
  }

  if (value === null || value === undefined || value === '') return null

  if (property.type === 'select') {
    const options = getSelectOptions(property)
    const opt = options.find((o) => o.id === value)
    if (!opt) return null
    const tone = getTagColor(opt.color)
    return (
      <span
        className={cn(
          'inline-flex max-w-full items-center truncate rounded px-1.5 py-0.5 text-[11.5px] font-medium leading-tight',
          tone.bg,
          tone.text,
        )}
      >
        <span className="truncate">{opt.label}</span>
      </span>
    )
  }

  if (property.type === 'multi_select') {
    if (!Array.isArray(value) || value.length === 0) return null
    const options = getSelectOptions(property)
    const selected = value
      .map((id) => options.find((o) => o.id === id))
      .filter((o): o is SelectOption => Boolean(o))
    if (selected.length === 0) return null
    return (
      <span className="inline-flex flex-wrap items-center gap-1">
        {selected.map((opt) => {
          const tone = getTagColor(opt.color)
          return (
            <span
              key={opt.id}
              className={cn(
                'inline-flex max-w-[140px] items-center truncate rounded px-1.5 py-0.5 text-[11.5px] font-medium leading-tight',
                tone.bg,
                tone.text,
              )}
            >
              <span className="truncate">{opt.label}</span>
            </span>
          )
        })}
      </span>
    )
  }

  if (property.type === 'date') {
    return (
      <span className="text-[12px] text-muted-foreground">
        {formatDateDisplay(String(value))}
      </span>
    )
  }

  if (property.type === 'url') {
    const href = normalizeUrl(String(value))
    return (
      <a
        href={href}
        target="_blank"
        rel="noopener noreferrer"
        onClick={(e) => e.stopPropagation()}
        className="inline-flex max-w-[180px] items-center gap-1 truncate text-[12px] text-[var(--link)] underline decoration-[var(--link-underline)] underline-offset-2 hover:opacity-80"
      >
        <span className="truncate">{String(value).replace(/^https?:\/\//i, '')}</span>
        <ExternalLink className="size-3 shrink-0" />
      </a>
    )
  }

  if (property.type === 'number') {
    return (
      <span className="font-mono text-[12px] text-foreground/85 tabular-nums">
        {String(value)}
      </span>
    )
  }

  return (
    <span className="max-w-[200px] truncate text-[12.5px] text-foreground/85">
      {String(value)}
    </span>
  )
}

interface PropertyValueEditorProps {
  property: DatabaseProperty
  value: unknown
  onChange: (nextValue: unknown) => void
  onUpdateOptions?: (nextOptions: SelectOption[]) => Promise<void> | void
  placeholder?: string
  compact?: boolean
}

export function PropertyValueEditor({
  property,
  value,
  onChange,
  onUpdateOptions,
  placeholder = 'Empty',
  compact = false,
}: PropertyValueEditorProps) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [popoverOpen, setPopoverOpen] = useState(false)
  const [optionQuery, setOptionQuery] = useState('')
  const [editingColorOptionId, setEditingColorOptionId] = useState<string | null>(null)
  const wrapRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!popoverOpen) return
    const onMouseDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setPopoverOpen(false)
        setOptionQuery('')
        setEditingColorOptionId(null)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setPopoverOpen(false)
        setOptionQuery('')
        setEditingColorOptionId(null)
      }
    }
    document.addEventListener('mousedown', onMouseDown)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onMouseDown)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [popoverOpen])

  useEffect(() => {
    if (editing || popoverOpen) {
      window.setTimeout(() => inputRef.current?.focus(), 0)
    }
  }, [editing, popoverOpen])

  if (property.type === 'checkbox') {
    const checked = Boolean(value)
    return (
      <button
        type="button"
        role="checkbox"
        aria-checked={checked}
        onClick={(e) => {
          e.stopPropagation()
          onChange(!checked)
        }}
        className={cn(
          'inline-flex items-center justify-center rounded transition-colors cursor-pointer',
          compact ? 'h-6 w-6 hover:bg-accent/70' : 'h-7 px-1.5 hover:bg-accent/70',
        )}
      >
        <span
          className={cn(
            'inline-flex h-4 w-4 items-center justify-center rounded-[4px] border transition-colors',
            checked
              ? 'border-[var(--checkbox-checked-bg)] bg-[var(--checkbox-checked-bg)] text-[var(--checkbox-checked-fg)]'
              : 'border-[var(--checkbox-border)] bg-transparent',
          )}
        >
          {checked && <Check className="size-3 stroke-[3]" />}
        </span>
      </button>
    )
  }

  if (property.type === 'select' || property.type === 'multi_select') {
    const isMulti = property.type === 'multi_select'
    const options = getSelectOptions(property)
    const selectedIds = isMulti
      ? Array.isArray(value)
        ? value.map(String)
        : []
      : typeof value === 'string' && value
        ? [value]
        : []
    const selectedOptions = selectedIds
      .map((id) => options.find((o) => o.id === id))
      .filter((o): o is SelectOption => Boolean(o))

    const trimmedQuery = optionQuery.trim()
    const filteredOptions = trimmedQuery
      ? options.filter((o) => o.label.toLowerCase().includes(trimmedQuery.toLowerCase()))
      : options
    const exactMatch = options.some(
      (o) => o.label.toLowerCase() === trimmedQuery.toLowerCase(),
    )

    const toggleOption = (optId: string) => {
      if (isMulti) {
        const next = selectedIds.includes(optId)
          ? selectedIds.filter((id) => id !== optId)
          : [...selectedIds, optId]
        onChange(next.length > 0 ? next : null)
      } else {
        onChange(selectedIds[0] === optId ? null : optId)
        setPopoverOpen(false)
        setOptionQuery('')
      }
    }

    const createAndSelectOption = async () => {
      if (!trimmedQuery || !onUpdateOptions) return
      const newOpt: SelectOption = {
        id: makeOptionId(),
        label: trimmedQuery,
        color: nextTagColor(options.length),
      }
      const nextOptions = [...options, newOpt]
      await onUpdateOptions(nextOptions)
      if (isMulti) {
        onChange([...selectedIds, newOpt.id])
      } else {
        onChange(newOpt.id)
        setPopoverOpen(false)
      }
      setOptionQuery('')
    }

    const changeOptionColor = async (optId: string, color: string) => {
      if (!onUpdateOptions) return
      const nextOptions = options.map((o) => (o.id === optId ? { ...o, color } : o))
      await onUpdateOptions(nextOptions)
      setEditingColorOptionId(null)
    }

    const deleteOption = async (optId: string) => {
      if (!onUpdateOptions) return
      const nextOptions = options.filter((o) => o.id !== optId)
      await onUpdateOptions(nextOptions)
      if (selectedIds.includes(optId)) {
        if (isMulti) {
          const next = selectedIds.filter((id) => id !== optId)
          onChange(next.length > 0 ? next : null)
        } else {
          onChange(null)
        }
      }
    }

    return (
      <div
        ref={wrapRef}
        className="relative w-full"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <button
          type="button"
          onClick={() => setPopoverOpen((prev) => !prev)}
          className={cn(
            'flex min-h-[28px] w-full flex-wrap items-center gap-1 rounded px-1.5 py-1 text-left transition-colors hover:bg-accent/70 cursor-pointer',
            compact && 'min-h-[26px] py-0.5',
          )}
        >
          {selectedOptions.length > 0 ? (
            selectedOptions.map((opt) => {
              const tone = getTagColor(opt.color)
              return (
                <span
                  key={opt.id}
                  className={cn(
                    'inline-flex max-w-full items-center gap-1 truncate rounded px-1.5 py-0.5 text-[12px] font-medium leading-tight',
                    tone.bg,
                    tone.text,
                  )}
                >
                  <span className="truncate">{opt.label}</span>
                  {isMulti && (
                    <span
                      role="button"
                      tabIndex={-1}
                      onClick={(e) => {
                        e.stopPropagation()
                        toggleOption(opt.id)
                      }}
                      className="opacity-65 hover:opacity-100"
                    >
                      <X className="size-3" />
                    </span>
                  )}
                </span>
              )
            })
          ) : (
            <span className="text-[12.5px] text-muted-foreground/50">{placeholder}</span>
          )}
        </button>

        {popoverOpen && (
          <div className="absolute left-0 top-full z-40 mt-1 w-56 rounded-lg border border-border bg-popover p-1.5 text-popover-foreground shadow-lg">
            <input
              ref={inputRef}
              type="text"
              value={optionQuery}
              onChange={(e) => setOptionQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  if (trimmedQuery && !exactMatch && onUpdateOptions) {
                    void createAndSelectOption()
                  } else if (filteredOptions.length === 1) {
                    toggleOption(filteredOptions[0].id)
                  }
                }
              }}
              placeholder={onUpdateOptions ? 'Select or create option…' : 'Search options…'}
              className="mb-1.5 w-full rounded-md border border-border/80 bg-background px-2 py-1 text-xs outline-none focus:border-ring"
            />

            <div className="max-h-52 space-y-0.5 overflow-y-auto">
              {filteredOptions.map((opt) => {
                const tone = getTagColor(opt.color)
                const isSelected = selectedIds.includes(opt.id)
                return (
                  <div key={opt.id} className="group/opt relative">
                    <div className="flex items-center justify-between gap-1 rounded px-1.5 py-1 hover:bg-accent/70">
                      <button
                        type="button"
                        onClick={() => toggleOption(opt.id)}
                        className="flex min-w-0 flex-1 items-center gap-1.5 text-left cursor-pointer"
                      >
                        <span
                          className={cn(
                            'inline-flex max-w-[140px] items-center truncate rounded px-1.5 py-0.5 text-[12px] font-medium leading-tight',
                            tone.bg,
                            tone.text,
                          )}
                        >
                          <span className="truncate">{opt.label}</span>
                        </span>
                        {isSelected && (
                          <Check className="size-3.5 shrink-0 text-foreground/80" />
                        )}
                      </button>

                      {onUpdateOptions && (
                        <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover/opt:opacity-100">
                          <button
                            type="button"
                            title="Change color"
                            onClick={(e) => {
                              e.stopPropagation()
                              setEditingColorOptionId((cur) => (cur === opt.id ? null : opt.id))
                            }}
                            className="flex h-5 w-5 items-center justify-center rounded hover:bg-background cursor-pointer"
                          >
                            <span className={cn('h-2.5 w-2.5 rounded-full', tone.dot)} />
                          </button>
                          <button
                            type="button"
                            title="Delete option"
                            onClick={(e) => {
                              e.stopPropagation()
                              void deleteOption(opt.id)
                            }}
                            className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-destructive/15 hover:text-destructive cursor-pointer"
                          >
                            <Trash2 className="size-3" />
                          </button>
                        </div>
                      )}
                    </div>

                    {editingColorOptionId === opt.id && (
                      <div className="flex flex-wrap gap-1 px-2 py-1">
                        {TAG_COLORS.map((c) => (
                          <button
                            key={c.id}
                            type="button"
                            title={c.label}
                            onClick={() => void changeOptionColor(opt.id, c.id)}
                            className={cn(
                              'h-4 w-4 rounded-full border border-black/10 transition-transform hover:scale-110 cursor-pointer',
                              c.dot,
                              opt.color === c.id && 'ring-2 ring-ring ring-offset-1',
                            )}
                          />
                        ))}
                      </div>
                    )}
                  </div>
                )
              })}

              {trimmedQuery && !exactMatch && onUpdateOptions && (
                <button
                  type="button"
                  onClick={() => void createAndSelectOption()}
                  className="flex w-full items-center gap-1.5 rounded px-2 py-1.5 text-left text-xs text-foreground hover:bg-accent cursor-pointer"
                >
                  <Plus className="size-3.5 text-muted-foreground" />
                  <span>Create</span>
                  <span className="truncate rounded bg-muted px-1.5 py-0.5 font-medium">
                    {trimmedQuery}
                  </span>
                </button>
              )}

              {filteredOptions.length === 0 && !trimmedQuery && (
                <div className="px-2 py-2 text-xs text-muted-foreground">
                  Type to create an option…
                </div>
              )}
            </div>

            {!isMulti && selectedIds.length > 0 && (
              <button
                type="button"
                onClick={() => {
                  onChange(null)
                  setPopoverOpen(false)
                }}
                className="mt-1 flex w-full items-center gap-1.5 border-t border-border/60 px-2 pt-1.5 pb-0.5 text-left text-xs text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <X className="size-3" />
                Clear selection
              </button>
            )}
          </div>
        )}
      </div>
    )
  }

  if (property.type === 'date') {
    const strVal = typeof value === 'string' ? value : ''
    return (
      <div className="flex items-center gap-1">
        <input
          type="date"
          value={strVal}
          onChange={(e) => onChange(e.target.value || null)}
          onClick={(e) => e.stopPropagation()}
          className={cn(
            'w-full rounded bg-transparent px-1.5 py-0.5 text-[12.5px] text-foreground outline-none transition-colors hover:bg-accent/70 focus:bg-accent/70',
            !strVal && 'text-muted-foreground/55',
          )}
        />
        {strVal && (
          <button
            type="button"
            title="Clear date"
            onClick={(e) => {
              e.stopPropagation()
              onChange(null)
            }}
            className="rounded p-0.5 text-muted-foreground/60 hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <X className="size-3" />
          </button>
        )}
      </div>
    )
  }

  // text | number | url
  const commitDraft = () => {
    setEditing(false)
    const trimmed = draft.trim()
    if (property.type === 'number') {
      if (trimmed === '') {
        if (value !== null && value !== undefined) onChange(null)
        return
      }
      const num = Number(trimmed)
      if (!Number.isNaN(num) && num !== value) {
        onChange(num)
      }
      return
    }
    const nextVal = trimmed === '' ? null : trimmed
    if (nextVal !== (value ?? null)) {
      onChange(nextVal)
    }
  }

  if (editing) {
    return (
      <input
        ref={inputRef}
        type={property.type === 'number' ? 'number' : property.type === 'url' ? 'url' : 'text'}
        step="any"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={commitDraft}
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            commitDraft()
          } else if (e.key === 'Escape') {
            setEditing(false)
          }
        }}
        placeholder={property.type === 'url' ? 'https://…' : placeholder}
        className="w-full rounded bg-accent/80 px-1.5 py-0.5 text-[13px] text-foreground outline-none ring-1 ring-ring/50"
      />
    )
  }

  const hasValue = value !== null && value !== undefined && String(value).trim() !== ''
  const startEdit = (e: React.MouseEvent) => {
    e.stopPropagation()
    setDraft(hasValue ? String(value) : '')
    setEditing(true)
  }

  if (property.type === 'url' && hasValue) {
    const href = normalizeUrl(String(value))
    return (
      <div
        onClick={startEdit}
        className="group/url flex min-h-[28px] w-full items-center justify-between gap-1 rounded px-1.5 py-0.5 transition-colors hover:bg-accent/70 cursor-text"
      >
        <a
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          onClick={(e) => e.stopPropagation()}
          className="truncate text-[13px] text-[var(--link)] underline decoration-[var(--link-underline)] underline-offset-2 hover:opacity-80"
        >
          {String(value).replace(/^https?:\/\//i, '')}
        </a>
        <a
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          onClick={(e) => e.stopPropagation()}
          title="Open link"
          className="shrink-0 text-muted-foreground opacity-0 transition-opacity hover:text-foreground group-hover/url:opacity-100"
        >
          <ExternalLink className="size-3.5" />
        </a>
      </div>
    )
  }

  return (
    <button
      type="button"
      onClick={startEdit}
      className={cn(
        'flex min-h-[28px] w-full items-center truncate rounded px-1.5 py-0.5 text-left text-[13px] transition-colors hover:bg-accent/70 cursor-text',
        compact && 'min-h-[26px]',
        hasValue
          ? property.type === 'number'
            ? 'font-mono text-foreground tabular-nums'
            : 'text-foreground'
          : 'text-muted-foreground/50',
      )}
    >
      <span className="truncate">{hasValue ? String(value) : placeholder}</span>
    </button>
  )
}
