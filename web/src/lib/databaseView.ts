import type {
  DatabaseFilterRule,
  DatabaseProperty,
  DatabasePropertyType,
  DatabaseRow,
  DatabaseSortRule,
  DatabaseView,
  DatabaseViewConfig,
  SelectOption,
} from '@/api/client'

export const TAG_COLORS = [
  { id: 'gray', label: 'Gray', bg: 'bg-zinc-200/80 dark:bg-zinc-700/75', text: 'text-zinc-800 dark:text-zinc-100', dot: 'bg-zinc-400' },
  { id: 'brown', label: 'Brown', bg: 'bg-amber-900/12 dark:bg-amber-800/35', text: 'text-amber-950 dark:text-amber-200', dot: 'bg-amber-700' },
  { id: 'red', label: 'Red', bg: 'bg-red-500/14 dark:bg-red-500/25', text: 'text-red-800 dark:text-red-200', dot: 'bg-red-500' },
  { id: 'orange', label: 'Orange', bg: 'bg-orange-500/15 dark:bg-orange-500/25', text: 'text-orange-800 dark:text-orange-200', dot: 'bg-orange-500' },
  { id: 'yellow', label: 'Yellow', bg: 'bg-yellow-500/20 dark:bg-yellow-500/25', text: 'text-yellow-900 dark:text-yellow-200', dot: 'bg-yellow-500' },
  { id: 'green', label: 'Green', bg: 'bg-emerald-500/15 dark:bg-emerald-500/25', text: 'text-emerald-800 dark:text-emerald-200', dot: 'bg-emerald-500' },
  { id: 'blue', label: 'Blue', bg: 'bg-sky-500/15 dark:bg-sky-500/25', text: 'text-sky-800 dark:text-sky-200', dot: 'bg-sky-500' },
  { id: 'purple', label: 'Purple', bg: 'bg-violet-500/15 dark:bg-violet-500/25', text: 'text-violet-800 dark:text-violet-200', dot: 'bg-violet-500' },
  { id: 'pink', label: 'Pink', bg: 'bg-pink-500/15 dark:bg-pink-500/25', text: 'text-pink-800 dark:text-pink-200', dot: 'bg-pink-500' },
] as const

export type TagColorId = (typeof TAG_COLORS)[number]['id']

export function getTagColor(color?: string) {
  return TAG_COLORS.find((c) => c.id === color) ?? TAG_COLORS[0]
}

export function nextTagColor(existingCount: number): TagColorId {
  const palette: TagColorId[] = ['blue', 'green', 'orange', 'purple', 'pink', 'yellow', 'red', 'brown', 'gray']
  return palette[existingCount % palette.length]
}

export const PROPERTY_TYPES: Array<{ type: DatabasePropertyType; label: string }> = [
  { type: 'text', label: 'Text' },
  { type: 'number', label: 'Number' },
  { type: 'select', label: 'Select' },
  { type: 'multi_select', label: 'Multi-select' },
  { type: 'checkbox', label: 'Checkbox' },
  { type: 'date', label: 'Date' },
  { type: 'url', label: 'URL' },
]

export function getSelectOptions(prop: DatabaseProperty): SelectOption[] {
  const raw = prop.config?.options
  if (!Array.isArray(raw)) return []
  return raw.filter((o): o is SelectOption => Boolean(o && typeof o.id === 'string' && typeof o.label === 'string'))
}

export function getVisibleProperties(
  properties: DatabaseProperty[],
  view: DatabaseView | undefined,
): DatabaseProperty[] {
  const byId = new Map(properties.map((p) => [p.id, p]))
  const visIds = view?.config?.visiblePropertyIds
  if (!Array.isArray(visIds)) {
    return properties
  }
  const out: DatabaseProperty[] = []
  const seen = new Set<string>()
  for (const id of visIds) {
    const p = byId.get(id)
    if (p && !seen.has(p.id)) {
      seen.add(p.id)
      out.push(p)
    }
  }
  return out
}

export function getFilterOperators(type: DatabasePropertyType | 'title'): Array<{ op: string; label: string; needsValue: boolean }> {
  switch (type) {
    case 'title':
    case 'text':
    case 'url':
      return [
        { op: 'contains', label: 'Contains', needsValue: true },
        { op: 'not_contains', label: 'Does not contain', needsValue: true },
        { op: 'is', label: 'Is', needsValue: true },
        { op: 'is_empty', label: 'Is empty', needsValue: false },
        { op: 'is_not_empty', label: 'Is not empty', needsValue: false },
      ]
    case 'number':
      return [
        { op: 'eq', label: '=', needsValue: true },
        { op: 'neq', label: '≠', needsValue: true },
        { op: 'gt', label: '>', needsValue: true },
        { op: 'gte', label: '≥', needsValue: true },
        { op: 'lt', label: '<', needsValue: true },
        { op: 'lte', label: '≤', needsValue: true },
        { op: 'is_empty', label: 'Is empty', needsValue: false },
        { op: 'is_not_empty', label: 'Is not empty', needsValue: false },
      ]
    case 'checkbox':
      return [
        { op: 'is_checked', label: 'Is checked', needsValue: false },
        { op: 'is_unchecked', label: 'Is unchecked', needsValue: false },
      ]
    case 'select':
      return [
        { op: 'is', label: 'Is', needsValue: true },
        { op: 'is_not', label: 'Is not', needsValue: true },
        { op: 'is_empty', label: 'Is empty', needsValue: false },
        { op: 'is_not_empty', label: 'Is not empty', needsValue: false },
      ]
    case 'multi_select':
      return [
        { op: 'contains', label: 'Contains', needsValue: true },
        { op: 'not_contains', label: 'Does not contain', needsValue: true },
        { op: 'is_empty', label: 'Is empty', needsValue: false },
        { op: 'is_not_empty', label: 'Is not empty', needsValue: false },
      ]
    case 'date':
      return [
        { op: 'is', label: 'Is', needsValue: true },
        { op: 'before', label: 'Is before', needsValue: true },
        { op: 'after', label: 'Is after', needsValue: true },
        { op: 'is_empty', label: 'Is empty', needsValue: false },
        { op: 'is_not_empty', label: 'Is not empty', needsValue: false },
      ]
  }
}

function isEmptyValue(propType: DatabasePropertyType | 'title', val: unknown): boolean {
  if (val === null || val === undefined) return true
  if (propType === 'multi_select') return !Array.isArray(val) || val.length === 0
  if (propType === 'number') return typeof val !== 'number' || Number.isNaN(val)
  if (propType === 'checkbox') return !val
  return String(val).trim() === ''
}

function matchesFilter(
  row: DatabaseRow,
  rule: DatabaseFilterRule,
  propById: Map<string, DatabaseProperty>,
): boolean {
  const isTitle = rule.propertyId === 'title'
  const prop = isTitle ? undefined : propById.get(rule.propertyId)
  if (!isTitle && !prop) return true

  const type: DatabasePropertyType | 'title' = isTitle ? 'title' : prop!.type
  const rawVal = isTitle ? row.title : row.properties?.[rule.propertyId]

  switch (rule.op) {
    case 'is_empty':
      return isEmptyValue(type, rawVal)
    case 'is_not_empty':
      return !isEmptyValue(type, rawVal)
    case 'is_checked':
      return Boolean(rawVal) === true
    case 'is_unchecked':
      return Boolean(rawVal) === false
    default:
      break
  }

  if (type === 'title' || type === 'text' || type === 'url') {
    const str = (rawVal == null ? '' : String(rawVal)).toLowerCase()
    const target = (rule.value == null ? '' : String(rule.value)).trim().toLowerCase()
    if (!target) return true
    if (rule.op === 'contains') return str.includes(target)
    if (rule.op === 'not_contains') return !str.includes(target)
    if (rule.op === 'is') return str.trim() === target
    return true
  }

  if (type === 'number') {
    const target = Number(rule.value)
    if (rule.value === '' || rule.value == null || Number.isNaN(target)) return true
    if (typeof rawVal !== 'number' || Number.isNaN(rawVal)) return false
    if (rule.op === 'eq') return rawVal === target
    if (rule.op === 'neq') return rawVal !== target
    if (rule.op === 'gt') return rawVal > target
    if (rule.op === 'gte') return rawVal >= target
    if (rule.op === 'lt') return rawVal < target
    if (rule.op === 'lte') return rawVal <= target
    return true
  }

  if (type === 'select') {
    const target = String(rule.value ?? '')
    if (!target) return true
    const current = typeof rawVal === 'string' ? rawVal : ''
    if (rule.op === 'is') return current === target
    if (rule.op === 'is_not') return current !== target
    return true
  }

  if (type === 'multi_select') {
    const target = String(rule.value ?? '')
    if (!target) return true
    const current = Array.isArray(rawVal) ? rawVal.map(String) : []
    if (rule.op === 'contains') return current.includes(target)
    if (rule.op === 'not_contains') return !current.includes(target)
    return true
  }

  if (type === 'date') {
    const target = String(rule.value ?? '').trim()
    if (!target) return true
    const current = typeof rawVal === 'string' ? rawVal.trim() : ''
    if (!current) return false
    if (rule.op === 'is') return current === target
    if (rule.op === 'before') return current < target
    if (rule.op === 'after') return current > target
    return true
  }

  return true
}

function getSortComparable(
  row: DatabaseRow,
  propertyId: string,
  propById: Map<string, DatabaseProperty>,
): string | number | null {
  if (propertyId === 'title') return (row.title || '').toLowerCase()
  if (propertyId === 'created_at') return row.createdAt || ''
  if (propertyId === 'updated_at') return row.updatedAt || ''

  const prop = propById.get(propertyId)
  if (!prop) return null
  const val = row.properties?.[propertyId]
  if (val === null || val === undefined || val === '') return null

  switch (prop.type) {
    case 'number':
      return typeof val === 'number' && !Number.isNaN(val) ? val : null
    case 'checkbox':
      return val ? 1 : 0
    case 'select': {
      const opts = getSelectOptions(prop)
      const idx = opts.findIndex((o) => o.id === val)
      return idx >= 0 ? idx : null
    }
    case 'multi_select': {
      if (!Array.isArray(val) || val.length === 0) return null
      const opts = getSelectOptions(prop)
      const labels = val
        .map((id) => opts.find((o) => o.id === id)?.label)
        .filter(Boolean)
        .join(', ')
      return labels ? labels.toLowerCase() : null
    }
    case 'date':
    case 'text':
    case 'url':
      return String(val).toLowerCase()
  }
}

export function applyViewFilterAndSort(
  rows: DatabaseRow[],
  properties: DatabaseProperty[],
  config: DatabaseViewConfig | undefined,
): DatabaseRow[] {
  const propById = new Map(properties.map((p) => [p.id, p]))
  const filters = Array.isArray(config?.filters) ? config!.filters : []
  const sorts = Array.isArray(config?.sorts) ? config!.sorts : []

  let result = filters.length > 0
    ? rows.filter((row) => filters.every((rule) => matchesFilter(row, rule, propById)))
    : [...rows]

  if (sorts.length === 0) {
    result.sort((a, b) => a.position - b.position || a.createdAt.localeCompare(b.createdAt))
    return result
  }

  result.sort((a, b) => {
    for (const sort of sorts) {
      const va = getSortComparable(a, sort.propertyId, propById)
      const vb = getSortComparable(b, sort.propertyId, propById)
      if (va === null && vb === null) continue
      if (va === null) return 1
      if (vb === null) return -1
      let cmp = 0
      if (typeof va === 'number' && typeof vb === 'number') {
        cmp = va - vb
      } else {
        cmp = String(va).localeCompare(String(vb), undefined, { numeric: true })
      }
      if (cmp !== 0) {
        return sort.direction === 'desc' ? -cmp : cmp
      }
    }
    return a.position - b.position
  })

  return result
}

export interface BoardGroup {
  id: string // option.id or '__empty__'
  label: string
  color: string
  isEmptyGroup: boolean
  rows: DatabaseRow[]
}

export function groupRowsForBoard(
  rows: DatabaseRow[],
  groupProperty: DatabaseProperty | undefined,
): BoardGroup[] {
  if (!groupProperty || groupProperty.type !== 'select') {
    return []
  }
  const options = getSelectOptions(groupProperty)
  const buckets = new Map<string, DatabaseRow[]>()
  for (const opt of options) {
    buckets.set(opt.id, [])
  }
  const emptyRows: DatabaseRow[] = []

  for (const row of rows) {
    const val = row.properties?.[groupProperty.id]
    if (typeof val === 'string' && buckets.has(val)) {
      buckets.get(val)!.push(row)
    } else {
      emptyRows.push(row)
    }
  }

  const groups: BoardGroup[] = options.map((opt) => ({
    id: opt.id,
    label: opt.label,
    color: opt.color,
    isEmptyGroup: false,
    rows: buckets.get(opt.id) ?? [],
  }))

  // Show the "No <Prop>" lane if any rows have no value or if there are no options yet.
  if (emptyRows.length > 0 || groups.length === 0) {
    groups.push({
      id: '__empty__',
      label: `No ${groupProperty.name}`,
      color: 'gray',
      isEmptyGroup: true,
      rows: emptyRows,
    })
  }

  return groups
}

export function makeOptionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `opt_${Date.now()}_${Math.random().toString(36).slice(2, 9)}`
}

export function formatDateDisplay(raw: string): string {
  if (!raw) return ''
  const parts = raw.split('-')
  if (parts.length !== 3) return raw
  const [y, m, d] = parts.map(Number)
  if (!y || !m || !d) return raw
  const date = new Date(Date.UTC(y, m - 1, d))
  return date.toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    timeZone: 'UTC',
  })
}

export function normalizeUrl(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''
  if (/^https?:\/\//i.test(trimmed) || /^mailto:/i.test(trimmed)) return trimmed
  return `https://${trimmed}`
}
