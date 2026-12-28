import { reportServerVersion } from '@/lib/appVersion'

export const CLIENT_ID =
  typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `tab-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`

export interface User {
  id: string
  username: string
  createdAt: string
}

export type WorkspaceRole = 'admin' | 'editor'

export interface Workspace {
  id: string
  ownerId: string
  name: string
  icon: string
  color: string
  rootDocumentId: string
  role: WorkspaceRole
  memberCount: number
  createdAt: string
  updatedAt: string
}

export interface WorkspaceMember {
  userId: string
  username: string
  role: WorkspaceRole
  createdAt: string
}

export interface WorkspaceInvite {
  id: string
  workspaceId: string
  role: WorkspaceRole
  createdByUsername: string
  expiresAt: string
  createdAt: string
}

export interface CreateWorkspaceInviteResponse {
  invite: WorkspaceInvite
  token: string
  path: string
}

export interface InvitePreview {
  workspaceId: string
  workspaceName: string
  workspaceIcon: string
  workspaceColor: string
  role: WorkspaceRole
  invitedBy: string
  expiresAt: string
  alreadyMember: boolean
}

export interface DocumentTreeItem {
  id: string
  workspaceId: string
  parentId: string | null
  isRoot: boolean
  title: string
  icon: string
  position: number
  version: number
  updatedAt: string
}

export type DatabasePropertyType =
  | 'text'
  | 'number'
  | 'checkbox'
  | 'select'
  | 'multi_select'
  | 'date'
  | 'url'

export type DatabaseViewType = 'table' | 'list' | 'board'

export interface SelectOption {
  id: string
  label: string
  color: string
}

export interface DatabasePropertyConfig {
  options?: SelectOption[]
}

export interface DatabaseProperty {
  id: string
  databaseId: string
  name: string
  type: DatabasePropertyType
  config: DatabasePropertyConfig
  position: number
  createdAt?: string
  updatedAt?: string
}

export interface DatabaseFilterRule {
  propertyId: string
  op: string
  value?: string | number | boolean | null
}

export interface DatabaseSortRule {
  propertyId: string
  direction: 'asc' | 'desc'
}

export interface DatabaseViewConfig {
  visiblePropertyIds?: string[]
  filters?: DatabaseFilterRule[]
  sorts?: DatabaseSortRule[]
  groupByPropertyId?: string
}

export interface DatabaseView {
  id: string
  databaseId: string
  name: string
  type: DatabaseViewType
  config: DatabaseViewConfig
  position: number
  createdAt: string
  updatedAt: string
}

export interface DatabaseRecord {
  id: string
  workspaceId: string
  documentId: string
  title: string
  showTitle: boolean
  createdAt: string
  updatedAt: string
}

export interface DatabaseRow {
  id: string
  databaseId: string
  title: string
  icon: string
  position: number
  properties: Record<string, unknown>
  createdAt: string
  updatedAt: string
}

export interface DatabaseDetail {
  database: DatabaseRecord
  properties: DatabaseProperty[]
  views: DatabaseView[]
  rows: DatabaseRow[]
}

export interface DocumentDatabaseContext {
  id: string
  title: string
  hostDocumentId: string
  properties: DatabaseProperty[]
}

export interface DocumentDetail extends DocumentTreeItem {
  fullWidth: boolean
  databaseId?: string
  properties?: Record<string, unknown>
  databaseContext?: DocumentDatabaseContext
  contentJson: string
  contentText: string
  createdAt: string
}

export type RevisionReason =
  | 'auto'
  | 'device_switch'
  | 'api_mcp'
  | 'before_overwrite'
  | 'before_restore'
  | 'manual'

export interface DocumentRevisionSummary {
  id: string
  documentId: string
  workspaceId: string
  version: number
  title: string
  icon: string
  reason: RevisionReason | string
  actor?: string
  createdAt: string
}

export interface DocumentRevision extends DocumentRevisionSummary {
  contentJson: string
  contentText: string
}

export interface SearchResult {
  id: string
  parentId: string | null
  title: string
  icon: string
  snippet: string
}

export interface TrashItem {
  id: string
  workspaceId: string
  parentId: string | null
  title: string
  icon: string
  deletedAt: string
  expiresAt: string
  descendantCount: number
}

export interface SignupResponse {
  user: User
  defaultWorkspaceId: string
  defaultDocumentId: string
}

export interface ApiKey {
  id: string
  name: string
  keyPrefix: string
  allowApi: boolean
  allowMcp: boolean
  permission: 'read' | 'write'
  allWorkspaces: boolean
  workspaceIds: string[]
  lastUsedAt?: string
  createdAt: string
}

export interface CreateApiKeyInput {
  name: string
  allowApi: boolean
  allowMcp: boolean
  permission: 'read' | 'write'
  allWorkspaces: boolean
  workspaceIds?: string[]
}

export interface CreateApiKeyResponse {
  key: ApiKey
  secret: string
}

export interface UploadRecord {
  id: string
  workspaceId: string
  kind?: 'media' | 'icon'
  filename: string
  mimeType: string
  sizeBytes: number
  url: string
  inline: boolean
  createdAt: string
}

export class ApiError extends Error {
  status: number
  code?: string
  data?: unknown
  constructor(status: number, message: string, code?: string, data?: unknown) {
    super(message)
    this.status = status
    this.code = code
    this.data = data
  }
}

export function isVersionConflictError(
  err: unknown,
): err is ApiError & { data: { current: DocumentDetail } } {
  if (!(err instanceof ApiError)) return false
  if (err.status !== 409 || err.code !== 'version_conflict') return false
  const data = err.data as { current?: DocumentDetail } | undefined
  return Boolean(data && data.current && typeof data.current.id === 'string')
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const isFormData = typeof FormData !== 'undefined' && init?.body instanceof FormData
  const res = await fetch(path, {
    credentials: 'same-origin',
    headers: {
      'X-Kibinotes-Client-ID': CLIENT_ID,
      ...(init?.body && !isFormData ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers ?? {}),
    },
    ...init,
  })

  reportServerVersion({
    version: res.headers.get('X-Kibinotes-Version'),
    buildId: res.headers.get('X-Kibinotes-Build'),
  })

  if (!res.ok) {
    let message = res.statusText || 'Request failed'
    let code: string | undefined
    let data: unknown
    try {
      const parsed = (await res.json()) as { message?: string; code?: string }
      data = parsed
      if (parsed?.message) message = parsed.message
      if (parsed?.code) code = parsed.code
    } catch {
      // ignore non-JSON error body
    }
    throw new ApiError(res.status, message, code, data)
  }

  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

export const api = {
  auth: {
    config: () => request<{ allowSignup: boolean }>('/api/auth/config'),
    me: () => request<{ user: User }>('/api/auth/me'),
    signup: (username: string, password: string) =>
      request<SignupResponse>('/api/auth/signup', {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      }),
    login: (username: string, password: string) =>
      request<{ user: User }>('/api/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      }),
    logout: () => request<void>('/api/auth/logout', { method: 'POST' }),
    updatePassword: (currentPassword: string, newPassword: string) =>
      request<void>('/api/auth/password', {
        method: 'PATCH',
        body: JSON.stringify({ currentPassword, newPassword }),
      }),
    deleteAccount: () => request<void>('/api/auth/me', { method: 'DELETE' }),
  },
  workspaces: {
    list: () => request<{ workspaces: Workspace[] }>('/api/workspaces'),
    create: (name: string) =>
      request<Workspace>('/api/workspaces', {
        method: 'POST',
        body: JSON.stringify({ name }),
      }),
    update: (
      workspaceId: string,
      patch: { name?: string; icon?: string; color?: string },
    ) =>
      request<Workspace>(`/api/workspaces/${encodeURIComponent(workspaceId)}`, {
        method: 'PATCH',
        body: JSON.stringify(patch),
      }),
    delete: (workspaceId: string) =>
      request<void>(`/api/workspaces/${encodeURIComponent(workspaceId)}`, {
        method: 'DELETE',
      }),
    listMembers: (workspaceId: string) =>
      request<{ members: WorkspaceMember[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/members`,
      ),
    updateMemberRole: (workspaceId: string, userId: string, role: WorkspaceRole) =>
      request<WorkspaceMember>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/members/${encodeURIComponent(userId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify({ role }),
        },
      ),
    removeMember: (workspaceId: string, userId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/members/${encodeURIComponent(userId)}`,
        { method: 'DELETE' },
      ),
    listInvites: (workspaceId: string) =>
      request<{ invites: WorkspaceInvite[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/invites`,
      ),
    createInvite: (workspaceId: string, role: WorkspaceRole = 'editor') =>
      request<CreateWorkspaceInviteResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/invites`,
        {
          method: 'POST',
          body: JSON.stringify({ role }),
        },
      ),
    revokeInvite: (workspaceId: string, inviteId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/invites/${encodeURIComponent(inviteId)}`,
        { method: 'DELETE' },
      ),
  },
  invites: {
    preview: (token: string) =>
      request<InvitePreview>(`/api/invites/${encodeURIComponent(token)}`),
    accept: (token: string) =>
      request<{ workspace: Workspace }>(`/api/invites/${encodeURIComponent(token)}/accept`, {
        method: 'POST',
      }),
    signup: (token: string, username: string, password: string) =>
      request<SignupResponse>(`/api/invites/${encodeURIComponent(token)}/signup`, {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      }),
  },
  documents: {
    listTree: (workspaceId: string) =>
      request<{ documents: DocumentTreeItem[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents`,
      ),
    create: (
      workspaceId: string,
      parentId: string,
      title = 'Untitled',
      extra?: { icon?: string; contentJson?: string; contentText?: string },
    ) =>
      request<DocumentDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents`,
        {
          method: 'POST',
          body: JSON.stringify({ parentId, title, ...(extra ?? {}) }),
        },
      ),
    get: (workspaceId: string, docId: string) =>
      request<DocumentDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}`,
      ),
    update: (
      workspaceId: string,
      docId: string,
      patch: {
        title?: string
        icon?: string
        fullWidth?: boolean
        properties?: Record<string, unknown>
        contentJson?: string
        contentText?: string
        expectedVersion?: number
        snapshotReason?: 'before_overwrite'
      },
      options?: { keepalive?: boolean },
    ) =>
      request<DocumentDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify(patch),
          keepalive: options?.keepalive,
        },
      ),
    move: (
      workspaceId: string,
      docId: string,
      parentId: string,
      position: number,
    ) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}/move`,
        {
          method: 'POST',
          body: JSON.stringify({ parentId, position }),
        },
      ),
    delete: (workspaceId: string, docId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}`,
        { method: 'DELETE' },
      ),
    search: (workspaceId: string, query: string) =>
      request<{ results: SearchResult[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/search?q=${encodeURIComponent(query)}`,
      ),
    listRevisions: (workspaceId: string, docId: string) =>
      request<{ revisions: DocumentRevisionSummary[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}/revisions`,
      ),
    getRevision: (workspaceId: string, docId: string, revisionId: string) =>
      request<DocumentRevision>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}/revisions/${encodeURIComponent(revisionId)}`,
      ),
    createRevision: (workspaceId: string, docId: string) =>
      request<DocumentRevisionSummary>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}/revisions`,
        { method: 'POST' },
      ),
    restoreRevision: (workspaceId: string, docId: string, revisionId: string) =>
      request<DocumentDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/documents/${encodeURIComponent(docId)}/revisions/${encodeURIComponent(revisionId)}/restore`,
        { method: 'POST' },
      ),
  },
  databases: {
    create: (
      workspaceId: string,
      input: { documentId: string; title?: string; initialViewType?: DatabaseViewType },
    ) =>
      request<DatabaseDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases`,
        {
          method: 'POST',
          body: JSON.stringify(input),
        },
      ),
    get: (workspaceId: string, databaseId: string) =>
      request<DatabaseDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}`,
      ),
    update: (
      workspaceId: string,
      databaseId: string,
      patch: { title?: string; showTitle?: boolean },
    ) =>
      request<DatabaseRecord>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify(patch),
        },
      ),
    delete: (workspaceId: string, databaseId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}`,
        { method: 'DELETE' },
      ),
    createProperty: (
      workspaceId: string,
      databaseId: string,
      input: { name: string; type: DatabasePropertyType; config?: DatabasePropertyConfig },
    ) =>
      request<DatabaseProperty>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/properties`,
        {
          method: 'POST',
          body: JSON.stringify(input),
        },
      ),
    updateProperty: (
      workspaceId: string,
      databaseId: string,
      propertyId: string,
      patch: { name?: string; type?: DatabasePropertyType; config?: DatabasePropertyConfig },
    ) =>
      request<DatabaseProperty>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/properties/${encodeURIComponent(propertyId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify(patch),
        },
      ),
    deleteProperty: (workspaceId: string, databaseId: string, propertyId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/properties/${encodeURIComponent(propertyId)}`,
        { method: 'DELETE' },
      ),
    reorderProperties: (workspaceId: string, databaseId: string, propertyIds: string[]) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/properties/reorder`,
        {
          method: 'POST',
          body: JSON.stringify({ propertyIds }),
        },
      ),
    createView: (
      workspaceId: string,
      databaseId: string,
      input: { name?: string; type: DatabaseViewType; config?: DatabaseViewConfig },
    ) =>
      request<DatabaseView>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/views`,
        {
          method: 'POST',
          body: JSON.stringify(input),
        },
      ),
    updateView: (
      workspaceId: string,
      databaseId: string,
      viewId: string,
      patch: { name?: string; type?: DatabaseViewType; config?: DatabaseViewConfig },
    ) =>
      request<DatabaseView>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/views/${encodeURIComponent(viewId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify(patch),
        },
      ),
    deleteView: (workspaceId: string, databaseId: string, viewId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/views/${encodeURIComponent(viewId)}`,
        { method: 'DELETE' },
      ),
    createRow: (
      workspaceId: string,
      databaseId: string,
      input?: { title?: string; icon?: string; properties?: Record<string, unknown> },
    ) =>
      request<DatabaseRow>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/rows`,
        {
          method: 'POST',
          body: JSON.stringify(input ?? {}),
        },
      ),
    updateRow: (
      workspaceId: string,
      databaseId: string,
      rowId: string,
      patch: {
        title?: string
        icon?: string
        properties?: Record<string, unknown>
        position?: number
      },
    ) =>
      request<DatabaseRow>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/databases/${encodeURIComponent(databaseId)}/rows/${encodeURIComponent(rowId)}`,
        {
          method: 'PATCH',
          body: JSON.stringify(patch),
        },
      ),
  },
  trash: {
    list: (workspaceId: string) =>
      request<{ documents: TrashItem[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/trash`,
      ),
    restore: (workspaceId: string, docId: string) =>
      request<DocumentDetail>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/trash/${encodeURIComponent(docId)}/restore`,
        { method: 'POST' },
      ),
    permanentDelete: (workspaceId: string, docId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/trash/${encodeURIComponent(docId)}`,
        { method: 'DELETE' },
      ),
    empty: (workspaceId: string) =>
      request<void>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/trash`,
        { method: 'DELETE' },
      ),
  },
  keys: {
    list: () => request<{ keys: ApiKey[] }>('/api/keys'),
    create: (input: CreateApiKeyInput) =>
      request<CreateApiKeyResponse>('/api/keys', {
        method: 'POST',
        body: JSON.stringify(input),
      }),
    delete: (keyId: string) =>
      request<void>(`/api/keys/${encodeURIComponent(keyId)}`, {
        method: 'DELETE',
      }),
  },
  uploads: {
    upload: (
      workspaceId: string,
      file: File,
      options?: { kind?: 'media' | 'icon' },
    ) => {
      const form = new FormData()
      form.append('file', file, file.name)
      const qs = options?.kind ? `?kind=${encodeURIComponent(options.kind)}` : ''
      return request<UploadRecord>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/uploads${qs}`,
        {
          method: 'POST',
          body: form,
        },
      )
    },
    listIcons: (workspaceId: string) =>
      request<{ uploads: UploadRecord[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/uploads?kind=icon`,
      ),
  },
}
