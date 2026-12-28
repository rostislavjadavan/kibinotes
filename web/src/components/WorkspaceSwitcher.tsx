import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Check,
  ChevronsUpDown,
  Copy,
  Link2,
  Loader2,
  LogOut,
  Plus,
  Settings,
  Shield,
  SmilePlus,
  Trash2,
  Type,
  UserMinus,
  Users,
  X,
} from 'lucide-react'
import {
  api,
  type CreateWorkspaceInviteResponse,
  type Workspace,
  type WorkspaceInvite,
  type WorkspaceMember,
  type WorkspaceRole,
} from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog } from '@/components/ui/dialog'
import { DocumentIcon, hasCustomIcon, IconPicker } from '@/components/DocumentIcon'
import { cn } from '@/lib/utils'

export const WORKSPACE_COLORS = [
  { id: '', label: 'Default', badge: 'bg-primary text-primary-foreground', swatch: 'bg-primary' },
  { id: 'slate', label: 'Slate', badge: 'bg-slate-600 text-white', swatch: 'bg-slate-600' },
  { id: 'red', label: 'Red', badge: 'bg-red-600 text-white', swatch: 'bg-red-600' },
  { id: 'orange', label: 'Orange', badge: 'bg-orange-500 text-white', swatch: 'bg-orange-500' },
  { id: 'amber', label: 'Amber', badge: 'bg-amber-500 text-white', swatch: 'bg-amber-500' },
  { id: 'green', label: 'Green', badge: 'bg-emerald-600 text-white', swatch: 'bg-emerald-600' },
  { id: 'teal', label: 'Teal', badge: 'bg-teal-600 text-white', swatch: 'bg-teal-600' },
  { id: 'blue', label: 'Blue', badge: 'bg-blue-600 text-white', swatch: 'bg-blue-600' },
  { id: 'indigo', label: 'Indigo', badge: 'bg-indigo-600 text-white', swatch: 'bg-indigo-600' },
  { id: 'purple', label: 'Purple', badge: 'bg-purple-600 text-white', swatch: 'bg-purple-600' },
  { id: 'pink', label: 'Pink', badge: 'bg-pink-600 text-white', swatch: 'bg-pink-600' },
] as const

const WORKSPACE_COLOR_MAP: Record<string, string> = Object.fromEntries(
  WORKSPACE_COLORS.map((c) => [c.id, c.badge]),
)

interface WorkspaceAvatarProps {
  name: string
  icon?: string
  color?: string
  uploadIconUrl?: string
  size?: 'sm' | 'md' | 'lg'
  className?: string
}

export function WorkspaceAvatar({
  name,
  icon,
  color = '',
  uploadIconUrl,
  size = 'md',
  className,
}: WorkspaceAvatarProps) {
  const sizeClasses = {
    sm: 'size-5 rounded text-[11px]',
    md: 'size-6 rounded-md text-xs',
    lg: 'size-12 rounded-xl text-xl',
  }[size]

  const isUploadedIcon = Boolean(icon?.startsWith('upload:'))

  const iconSizeClasses =
    color === 'none'
      ? isUploadedIcon
        ? 'size-full rounded-[inherit]'
        : {
            sm: 'size-4',
            md: 'size-5',
            lg: 'size-9',
          }[size]
      : {
          sm: 'size-3.5',
          md: 'size-4',
          lg: 'size-7',
        }[size]

  const badgeColor =
    color === 'none'
      ? 'bg-transparent text-foreground'
      : (WORKSPACE_COLOR_MAP[color] ?? WORKSPACE_COLOR_MAP[''])

  if (hasCustomIcon(icon)) {
    return (
      <span
        className={cn(
          'flex shrink-0 items-center justify-center',
          isUploadedIcon && color === 'none' && 'overflow-hidden',
          sizeClasses,
          badgeColor,
          className,
        )}
      >
        <DocumentIcon
          icon={icon}
          inheritDefaultColor={color !== 'none'}
          uploadUrlOverride={uploadIconUrl}
          className={iconSizeClasses}
        />
      </span>
    )
  }

  const initial = (name.trim() || 'K').slice(0, 1).toUpperCase()
  const letterBadgeColor = WORKSPACE_COLOR_MAP[color] ?? WORKSPACE_COLOR_MAP['']

  return (
    <span
      className={cn(
        'flex shrink-0 items-center justify-center font-bold select-none',
        sizeClasses,
        letterBadgeColor,
        className,
      )}
    >
      {initial}
    </span>
  )
}

function formatInviteExpiry(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

interface WorkspaceSwitcherProps {
  currentUserId: string
  workspaces: Workspace[]
  activeWorkspace: Workspace | null
  onSwitch: (ws: Workspace) => void
  onCreate: (name: string) => Promise<void>
  onUpdate: (
    workspaceId: string,
    patch: { name?: string; icon?: string; color?: string },
  ) => Promise<void>
  onDelete: (workspaceId: string) => Promise<void>
  onLeave: (workspaceId: string) => Promise<void>
  onWorkspacesRefresh: () => Promise<void>
}

export function WorkspaceSwitcher({
  currentUserId,
  workspaces,
  activeWorkspace,
  onSwitch,
  onCreate,
  onUpdate,
  onDelete,
  onLeave,
  onWorkspacesRefresh,
}: WorkspaceSwitcherProps) {
  const [menuOpen, setMenuOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [settingsTab, setSettingsTab] = useState<'general' | 'members'>('general')
  const [confirmingDelete, setConfirmingDelete] = useState(false)
  const [confirmingLeave, setConfirmingLeave] = useState(false)

  const [createName, setCreateName] = useState('')
  const [editName, setEditName] = useState('')
  const [editIcon, setEditIcon] = useState('')
  const [editColor, setEditColor] = useState('')

  const [error, setError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  // Members & invites tab state
  const [members, setMembers] = useState<WorkspaceMember[]>([])
  const [invites, setInvites] = useState<WorkspaceInvite[]>([])
  const [loadingMembers, setLoadingMembers] = useState(false)
  const [membersError, setMembersError] = useState<string | null>(null)
  const [inviteRole, setInviteRole] = useState<WorkspaceRole>('editor')
  const [creatingInvite, setCreatingInvite] = useState(false)
  const [createdInvite, setCreatedInvite] = useState<CreateWorkspaceInviteResponse | null>(null)
  const [copiedInvite, setCopiedInvite] = useState(false)
  const [busyMemberId, setBusyMemberId] = useState<string | null>(null)
  const [confirmRemoveId, setConfirmRemoveId] = useState<string | null>(null)
  const [revokingInviteId, setRevokingInviteId] = useState<string | null>(null)

  const containerRef = useRef<HTMLDivElement>(null)

  const isAdmin = activeWorkspace?.role === 'admin'
  const canDeleteOrLeave = workspaces.length > 1

  useEffect(() => {
    if (!menuOpen) return
    const handleOutside = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setMenuOpen(false)
      }
    }
    document.addEventListener('mousedown', handleOutside)
    return () => document.removeEventListener('mousedown', handleOutside)
  }, [menuOpen])

  const loadCollaborationData = useCallback(async () => {
    if (!activeWorkspace) return
    setLoadingMembers(true)
    setMembersError(null)
    try {
      const membersRes = await api.workspaces.listMembers(activeWorkspace.id)
      setMembers(membersRes.members)
      if (activeWorkspace.role === 'admin') {
        const invitesRes = await api.workspaces.listInvites(activeWorkspace.id)
        setInvites(invitesRes.invites)
      } else {
        setInvites([])
      }
    } catch (err) {
      setMembersError(err instanceof Error ? err.message : 'Failed to load workspace members')
    } finally {
      setLoadingMembers(false)
    }
  }, [activeWorkspace])

  useEffect(() => {
    if (settingsOpen && settingsTab === 'members') {
      void loadCollaborationData()
    }
  }, [settingsOpen, settingsTab, loadCollaborationData])

  const openSettings = (initialTab: 'general' | 'members' = 'general') => {
    if (!activeWorkspace) return
    setMenuOpen(false)
    setEditName(activeWorkspace.name)
    setEditIcon(activeWorkspace.icon || '')
    setEditColor(activeWorkspace.color || '')
    setConfirmingDelete(false)
    setConfirmingLeave(false)
    setConfirmRemoveId(null)
    setCreatedInvite(null)
    setCopiedInvite(false)
    setInviteRole('editor')
    setError(null)
    setMembersError(null)
    setSettingsTab(initialTab)
    setSettingsOpen(true)
  }

  const submitCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!createName.trim()) return
    setSubmitting(true)
    setError(null)
    try {
      await onCreate(createName.trim())
      setCreateOpen(false)
      setCreateName('')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create workspace')
    } finally {
      setSubmitting(false)
    }
  }

  const handleSelectWorkspaceIcon = (next: string) => {
    setEditIcon(next)
    if (!next) {
      if (editColor === 'none') setEditColor('')
      return
    }
    if (next.startsWith('upload:') && editColor === '') {
      setEditColor('none')
    }
  }

  const hasSettingsChanges = Boolean(
    activeWorkspace &&
      isAdmin &&
      (editName.trim() !== activeWorkspace.name ||
        editIcon !== (activeWorkspace.icon || '') ||
        editColor !== (activeWorkspace.color || '')),
  )

  const submitSettings = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!activeWorkspace || !isAdmin || !editName.trim()) return
    setSubmitting(true)
    setError(null)
    try {
      await onUpdate(activeWorkspace.id, {
        name: editName.trim(),
        icon: editIcon,
        color: editColor,
      })
      setSettingsOpen(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save workspace settings')
    } finally {
      setSubmitting(false)
    }
  }

  const handleDelete = async () => {
    if (!activeWorkspace || !isAdmin) return
    setSubmitting(true)
    setError(null)
    try {
      await onDelete(activeWorkspace.id)
      setSettingsOpen(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete workspace')
    } finally {
      setSubmitting(false)
    }
  }

  const handleLeave = async () => {
    if (!activeWorkspace) return
    setSubmitting(true)
    setError(null)
    setMembersError(null)
    try {
      await onLeave(activeWorkspace.id)
      setSettingsOpen(false)
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to leave workspace'
      setError(msg)
      setMembersError(msg)
    } finally {
      setSubmitting(false)
    }
  }

  const handleCreateInvite = async () => {
    if (!activeWorkspace || !isAdmin || creatingInvite) return
    setCreatingInvite(true)
    setMembersError(null)
    setCopiedInvite(false)
    try {
      const res = await api.workspaces.createInvite(activeWorkspace.id, inviteRole)
      setCreatedInvite(res)
      setInvites((prev) => [res.invite, ...prev])
    } catch (err) {
      setMembersError(err instanceof Error ? err.message : 'Failed to create invite link')
    } finally {
      setCreatingInvite(false)
    }
  }

  const handleCopyInviteLink = async (path: string) => {
    const fullUrl = `${window.location.origin}${path}`
    try {
      await navigator.clipboard.writeText(fullUrl)
      setCopiedInvite(true)
      window.setTimeout(() => setCopiedInvite(false), 2500)
    } catch {
      // Fallback: select input text if clipboard API unavailable
    }
  }

  const handleRevokeInvite = async (inviteId: string) => {
    if (!activeWorkspace || !isAdmin) return
    setRevokingInviteId(inviteId)
    setMembersError(null)
    try {
      await api.workspaces.revokeInvite(activeWorkspace.id, inviteId)
      setInvites((prev) => prev.filter((inv) => inv.id !== inviteId))
      if (createdInvite?.invite.id === inviteId) {
        setCreatedInvite(null)
      }
    } catch (err) {
      setMembersError(err instanceof Error ? err.message : 'Failed to revoke invite')
    } finally {
      setRevokingInviteId(null)
    }
  }

  const handleRoleChange = async (member: WorkspaceMember, nextRole: WorkspaceRole) => {
    if (!activeWorkspace || !isAdmin || member.role === nextRole) return
    setBusyMemberId(member.userId)
    setMembersError(null)
    try {
      const updated = await api.workspaces.updateMemberRole(
        activeWorkspace.id,
        member.userId,
        nextRole,
      )
      setMembers((prev) =>
        prev.map((m) => (m.userId === updated.userId ? updated : m)),
      )
      await onWorkspacesRefresh()
    } catch (err) {
      setMembersError(err instanceof Error ? err.message : 'Failed to update member role')
    } finally {
      setBusyMemberId(null)
    }
  }

  const handleRemoveMember = async (targetUserId: string) => {
    if (!activeWorkspace) return
    setBusyMemberId(targetUserId)
    setMembersError(null)
    try {
      if (targetUserId === currentUserId) {
        await onLeave(activeWorkspace.id)
        setSettingsOpen(false)
        return
      }
      await api.workspaces.removeMember(activeWorkspace.id, targetUserId)
      setMembers((prev) => prev.filter((m) => m.userId !== targetUserId))
      setConfirmRemoveId(null)
      await onWorkspacesRefresh()
    } catch (err) {
      setMembersError(err instanceof Error ? err.message : 'Failed to remove member')
    } finally {
      setBusyMemberId(null)
    }
  }

  const adminCount = members.filter((m) => m.role === 'admin').length

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        onClick={() => setMenuOpen((o) => !o)}
        className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm font-semibold hover:bg-accent cursor-pointer"
      >
        <span className="flex min-w-0 items-center gap-2">
          <WorkspaceAvatar
            name={activeWorkspace?.name ?? 'kibinotes'}
            icon={activeWorkspace?.icon}
            color={activeWorkspace?.color}
            size="md"
          />
          <span className="truncate">{activeWorkspace?.name ?? 'Workspace'}</span>
          {activeWorkspace && activeWorkspace.memberCount > 1 && (
            <span
              title={`Shared workspace (${activeWorkspace.memberCount} members)`}
              className="inline-flex shrink-0 items-center gap-0.5 rounded bg-muted px-1 py-0.5 text-[10px] font-medium text-muted-foreground"
            >
              <Users className="size-2.5" />
              {activeWorkspace.memberCount}
            </span>
          )}
        </span>
        <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
      </button>

      {menuOpen && (
        <div className="absolute left-0 right-0 top-full z-40 mt-1 rounded-lg border bg-popover p-1.5 text-popover-foreground shadow-lg">
          <div className="px-2 py-1 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
            Workspaces
          </div>
          <div className="max-h-48 space-y-0.5 overflow-y-auto">
            {workspaces.map((ws) => {
              const selected = ws.id === activeWorkspace?.id
              return (
                <button
                  key={ws.id}
                  type="button"
                  onClick={() => {
                    setMenuOpen(false)
                    if (!selected) onSwitch(ws)
                  }}
                  className={cn(
                    'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent cursor-pointer',
                    selected && 'bg-accent/70 font-medium',
                  )}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <WorkspaceAvatar
                      name={ws.name}
                      icon={ws.icon}
                      color={ws.color}
                      size="sm"
                    />
                    <span className="truncate">{ws.name}</span>
                    {ws.memberCount > 1 && (
                      <Users className="size-3 shrink-0 text-muted-foreground" />
                    )}
                  </span>
                  {selected && <Check className="size-3.5 shrink-0 text-foreground" />}
                </button>
              )
            })}
          </div>

          <div className="my-1.5 border-t" />

          {activeWorkspace && (
            <>
              <button
                type="button"
                onClick={() => openSettings('general')}
                className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent cursor-pointer"
              >
                <Settings className="size-3.5 text-muted-foreground" />
                Workspace settings
              </button>
              <button
                type="button"
                onClick={() => openSettings('members')}
                className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent cursor-pointer"
              >
                <span className="flex items-center gap-2">
                  <Users className="size-3.5 text-muted-foreground" />
                  {isAdmin ? 'Members & invites' : 'Members'}
                </span>
                {activeWorkspace.memberCount > 1 && (
                  <span className="text-xs text-muted-foreground">
                    {activeWorkspace.memberCount}
                  </span>
                )}
              </button>
            </>
          )}

          <button
            type="button"
            onClick={() => {
              setMenuOpen(false)
              setCreateName('')
              setError(null)
              setCreateOpen(true)
            }}
            className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent cursor-pointer"
          >
            <Plus className="size-3.5 text-muted-foreground" />
            New workspace
          </button>
        </div>
      )}

      {/* New workspace dialog */}
      <Dialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="New workspace"
        description="Workspaces keep separate document trees with their own root page."
      >
        <form onSubmit={submitCreate} className="space-y-4">
          <Input
            autoFocus
            value={createName}
            onChange={(e) => setCreateName(e.target.value)}
            placeholder="e.g. Engineering, Journal, Side Projects"
            maxLength={80}
          />
          {error && <p className="text-sm text-destructive">{error}</p>}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={submitting || !createName.trim()}>
              {submitting ? 'Creating…' : 'Create'}
            </Button>
          </div>
        </form>
      </Dialog>

      {/* Unified Workspace Settings dialog (General + Members) */}
      <Dialog
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
        title="Workspace settings"
        description={
          isAdmin
            ? 'Customize appearance, manage members, or delete this workspace.'
            : 'View workspace details and members.'
        }
        className="max-w-lg"
      >
        <div className="space-y-5">
          {/* Tabs */}
          <div className="flex items-center gap-1 border-b">
            <button
              type="button"
              onClick={() => setSettingsTab('general')}
              className={cn(
                '-mb-px border-b-2 px-3 py-2 text-[13px] font-medium transition-colors cursor-pointer',
                settingsTab === 'general'
                  ? 'border-foreground text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              General
            </button>
            <button
              type="button"
              onClick={() => setSettingsTab('members')}
              className={cn(
                '-mb-px inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-[13px] font-medium transition-colors cursor-pointer',
                settingsTab === 'members'
                  ? 'border-foreground text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              Members
              {activeWorkspace && (
                <span className="rounded-full bg-muted px-1.5 py-0.2 text-[11px] text-muted-foreground">
                  {activeWorkspace.memberCount}
                </span>
              )}
            </button>
          </div>

          {settingsTab === 'general' ? (
            isAdmin ? (
              <form onSubmit={submitSettings} className="space-y-5">
                {/* Icon & Letter Color section */}
                <div className="space-y-3">
                  <label className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
                    Icon &amp; badge
                  </label>
                  <div className="flex items-center gap-3">
                    <IconPicker
                      workspaceId={activeWorkspace?.id}
                      value={editIcon}
                      onSelect={handleSelectWorkspaceIcon}
                    >
                      <button
                        type="button"
                        title="Choose workspace icon"
                        aria-label="Choose workspace icon"
                        className="rounded-xl p-0.5 transition-opacity hover:opacity-85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring cursor-pointer"
                      >
                        <WorkspaceAvatar
                          name={editName || activeWorkspace?.name || 'kibinotes'}
                          icon={editIcon}
                          color={editColor}
                          size="lg"
                        />
                      </button>
                    </IconPicker>

                    <div className="flex flex-wrap items-center gap-2">
                      <IconPicker
                        workspaceId={activeWorkspace?.id}
                        value={editIcon}
                        onSelect={handleSelectWorkspaceIcon}
                      >
                        <Button type="button" variant="outline" size="sm">
                          <SmilePlus className="size-3.5" />
                          {editIcon ? 'Change icon' : 'Choose icon'}
                        </Button>
                      </IconPicker>
                      {editIcon && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => {
                            setEditIcon('')
                            if (editColor === 'none') setEditColor('')
                          }}
                        >
                          <Type className="size-3.5" />
                          Use letter
                        </Button>
                      )}
                    </div>
                  </div>

                  <div className="space-y-1.5">
                    <span className="text-xs text-muted-foreground">Background color</span>
                    <div className="flex flex-wrap items-center gap-2">
                      {editIcon && (
                        <button
                          type="button"
                          title="No background"
                          aria-label="Workspace color None"
                          onClick={() => setEditColor('none')}
                          className={cn(
                            'relative size-6 rounded-full border border-border bg-background transition-transform cursor-pointer overflow-hidden',
                            editColor === 'none'
                              ? 'scale-110 ring-2 ring-ring ring-offset-2 ring-offset-popover'
                              : 'opacity-80 hover:scale-105 hover:opacity-100',
                          )}
                        >
                          <span className="absolute inset-0 flex items-center justify-center">
                            <span className="h-0.5 w-6 -rotate-45 bg-destructive/75" />
                          </span>
                        </button>
                      )}
                      {WORKSPACE_COLORS.map((c) => {
                        const selected = editColor === c.id
                        return (
                          <button
                            key={c.id || 'default'}
                            type="button"
                            title={c.label}
                            aria-label={`Workspace color ${c.label}`}
                            onClick={() => setEditColor(c.id)}
                            className={cn(
                              'size-6 rounded-full transition-transform cursor-pointer',
                              c.swatch,
                              selected
                                ? 'scale-110 ring-2 ring-ring ring-offset-2 ring-offset-popover'
                                : 'opacity-80 hover:scale-105 hover:opacity-100',
                            )}
                          />
                        )
                      })}
                    </div>
                  </div>
                </div>

                {/* Name section */}
                <div className="space-y-1.5">
                  <label htmlFor="workspace-name-input" className="text-sm font-medium">
                    Name
                  </label>
                  <Input
                    id="workspace-name-input"
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                    maxLength={80}
                    placeholder="Workspace name"
                  />
                </div>

                {error && <p className="text-sm text-destructive">{error}</p>}

                <div className="flex justify-end gap-2">
                  <Button type="button" variant="outline" onClick={() => setSettingsOpen(false)}>
                    Cancel
                  </Button>
                  <Button
                    type="submit"
                    disabled={submitting || !editName.trim() || !hasSettingsChanges}
                  >
                    {submitting ? 'Saving…' : 'Save changes'}
                  </Button>
                </div>

                {/* Danger zone */}
                <div className="border-t pt-4">
                  <div className="flex items-center justify-between gap-3">
                    <div>
                      <div className="text-sm font-medium text-destructive">Delete workspace</div>
                      <p className="text-xs text-muted-foreground">
                        {canDeleteOrLeave
                          ? 'Permanently delete this workspace and all its documents.'
                          : 'You cannot delete your last remaining workspace.'}
                      </p>
                    </div>
                    {!confirmingDelete ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={!canDeleteOrLeave || submitting}
                        onClick={() => setConfirmingDelete(true)}
                        className="shrink-0 border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                      >
                        <Trash2 className="size-3.5" />
                        Delete
                      </Button>
                    ) : (
                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          disabled={submitting}
                          onClick={() => setConfirmingDelete(false)}
                        >
                          Cancel
                        </Button>
                        <Button
                          type="button"
                          variant="destructive"
                          size="sm"
                          disabled={submitting}
                          onClick={() => void handleDelete()}
                        >
                          {submitting ? 'Deleting…' : 'Confirm'}
                        </Button>
                      </div>
                    )}
                  </div>
                </div>
              </form>
            ) : (
              /* Read-only General view for Editors */
              <div className="space-y-5">
                <div className="flex items-center gap-3.5 rounded-lg border bg-muted/35 p-4">
                  <WorkspaceAvatar
                    name={activeWorkspace?.name ?? 'kibinotes'}
                    icon={activeWorkspace?.icon}
                    color={activeWorkspace?.color}
                    size="lg"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-sm font-semibold text-foreground">
                      {activeWorkspace?.name}
                    </div>
                    <div className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
                      <span className="inline-flex items-center gap-1 rounded-full border bg-background px-2 py-0.5 text-[11px] font-medium text-foreground">
                        Editor
                      </span>
                      <span>
                        {activeWorkspace?.memberCount}{' '}
                        {activeWorkspace?.memberCount === 1 ? 'member' : 'members'}
                      </span>
                    </div>
                  </div>
                </div>

                <p className="text-xs leading-relaxed text-muted-foreground">
                  As an <span className="font-medium text-foreground">Editor</span>, you can
                  create, edit, organize, and delete documents, databases, media, and Trash in
                  this workspace. Only workspace admins can change workspace settings or invite
                  new members.
                </p>

                {error && <p className="text-sm text-destructive">{error}</p>}

                <div className="border-t pt-4">
                  <div className="flex items-center justify-between gap-3">
                    <div>
                      <div className="text-sm font-medium text-destructive">Leave workspace</div>
                      <p className="text-xs text-muted-foreground">
                        {canDeleteOrLeave
                          ? 'Remove yourself from this shared workspace.'
                          : 'You cannot leave your last remaining workspace.'}
                      </p>
                    </div>
                    {!confirmingLeave ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={!canDeleteOrLeave || submitting}
                        onClick={() => setConfirmingLeave(true)}
                        className="shrink-0 border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                      >
                        <LogOut className="size-3.5" />
                        Leave
                      </Button>
                    ) : (
                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          disabled={submitting}
                          onClick={() => setConfirmingLeave(false)}
                        >
                          Cancel
                        </Button>
                        <Button
                          type="button"
                          variant="destructive"
                          size="sm"
                          disabled={submitting}
                          onClick={() => void handleLeave()}
                        >
                          {submitting ? 'Leaving…' : 'Confirm'}
                        </Button>
                      </div>
                    )}
                  </div>
                </div>
              </div>
            )
          ) : (
            /* Members & Invites Tab */
            <div className="space-y-5">
              {membersError && (
                <div className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                  {membersError}
                </div>
              )}

              {/* Admin invite link creator */}
              {isAdmin && (
                <div className="space-y-3 rounded-lg border bg-muted/30 p-3.5">
                  <div>
                    <div className="text-[13px] font-medium text-foreground">Invite via link</div>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      Generate a single-use invite link (valid 7 days). Recipients can join with an
                      existing account or create a new one.
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <select
                      aria-label="Invite role"
                      value={inviteRole}
                      onChange={(e) => setInviteRole(e.target.value as WorkspaceRole)}
                      className="h-8 rounded-md border border-input bg-background px-2.5 text-[13px] text-foreground focus:outline-none focus:ring-2 focus:ring-ring"
                    >
                      <option value="editor">Editor</option>
                      <option value="admin">Admin</option>
                    </select>
                    <Button
                      type="button"
                      size="sm"
                      disabled={creatingInvite}
                      onClick={() => void handleCreateInvite()}
                    >
                      {creatingInvite ? (
                        <Loader2 className="size-3.5 animate-spin" />
                      ) : (
                        <Link2 className="size-3.5" />
                      )}
                      Create invite link
                    </Button>
                  </div>

                  {createdInvite && (
                    <div className="space-y-1.5 rounded-md border bg-background p-2.5">
                      <div className="flex items-center justify-between gap-2 text-[11px] font-medium text-muted-foreground">
                        <span>
                          Shareable {createdInvite.invite.role === 'admin' ? 'Admin' : 'Editor'}{' '}
                          invite link (shown once)
                        </span>
                        <button
                          type="button"
                          aria-label="Dismiss invite link"
                          onClick={() => setCreatedInvite(null)}
                          className="rounded p-0.5 hover:bg-accent hover:text-foreground cursor-pointer"
                        >
                          <X className="size-3" />
                        </button>
                      </div>
                      <div className="flex items-center gap-1.5">
                        <Input
                          readOnly
                          value={`${window.location.origin}${createdInvite.path}`}
                          onFocus={(e) => e.currentTarget.select()}
                          className="h-8 font-mono text-xs"
                        />
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => void handleCopyInviteLink(createdInvite.path)}
                          className="shrink-0"
                        >
                          {copiedInvite ? (
                            <>
                              <Check className="size-3.5 text-emerald-600 dark:text-emerald-400" />
                              Copied
                            </>
                          ) : (
                            <>
                              <Copy className="size-3.5" />
                              Copy
                            </>
                          )}
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              )}

              {/* Members list */}
              <div className="space-y-2">
                <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                  Members ({members.length})
                </div>

                {loadingMembers ? (
                  <div className="flex items-center gap-2 py-4 text-xs text-muted-foreground">
                    <Loader2 className="size-3.5 animate-spin" />
                    Loading members…
                  </div>
                ) : (
                  <div className="divide-y rounded-lg border">
                    {members.map((member) => {
                      const isSelf = member.userId === currentUserId
                      const isSoleAdmin = member.role === 'admin' && adminCount <= 1
                      const busy = busyMemberId === member.userId
                      const canRemove = isAdmin && !isSelf && !isSoleAdmin
                      const canSelfLeave = isSelf && !isSoleAdmin && canDeleteOrLeave

                      return (
                        <div
                          key={member.userId}
                          className="flex items-center justify-between gap-2 px-3 py-2.5"
                        >
                          <div className="flex min-w-0 items-center gap-2">
                            <span className="truncate text-[13px] font-medium text-foreground">
                              @{member.username}
                            </span>
                            {isSelf && (
                              <span className="rounded bg-muted px-1.5 py-0.5 text-[10.5px] font-medium text-muted-foreground">
                                you
                              </span>
                            )}
                          </div>

                          <div className="flex shrink-0 items-center gap-2">
                            {isAdmin ? (
                              <select
                                aria-label={`Role for ${member.username}`}
                                value={member.role}
                                disabled={busy || isSoleAdmin}
                                title={
                                  isSoleAdmin
                                    ? 'Promote another member to admin before changing this role'
                                    : 'Change role'
                                }
                                onChange={(e) =>
                                  void handleRoleChange(member, e.target.value as WorkspaceRole)
                                }
                                className="h-7 rounded-md border border-input bg-background px-2 text-xs text-foreground disabled:opacity-60 focus:outline-none focus:ring-2 focus:ring-ring"
                              >
                                <option value="admin">Admin</option>
                                <option value="editor">Editor</option>
                              </select>
                            ) : (
                              <span className="inline-flex items-center gap-1 rounded-full border bg-muted/50 px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                                {member.role === 'admin' && <Shield className="size-3" />}
                                {member.role === 'admin' ? 'Admin' : 'Editor'}
                              </span>
                            )}

                            {canRemove &&
                              (confirmRemoveId === member.userId ? (
                                <div className="flex items-center gap-1">
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={busy}
                                    onClick={() => setConfirmRemoveId(null)}
                                    className="h-7 px-2 text-xs"
                                  >
                                    Cancel
                                  </Button>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="destructive"
                                    disabled={busy}
                                    onClick={() => void handleRemoveMember(member.userId)}
                                    className="h-7 px-2 text-xs"
                                  >
                                    Remove
                                  </Button>
                                </div>
                              ) : (
                                <button
                                  type="button"
                                  title={`Remove @${member.username}`}
                                  aria-label={`Remove ${member.username}`}
                                  disabled={busy}
                                  onClick={() => setConfirmRemoveId(member.userId)}
                                  className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive disabled:opacity-50 cursor-pointer"
                                >
                                  <UserMinus className="size-3.5" />
                                </button>
                              ))}

                            {canSelfLeave &&
                              (confirmRemoveId === member.userId ? (
                                <div className="flex items-center gap-1">
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={busy}
                                    onClick={() => setConfirmRemoveId(null)}
                                    className="h-7 px-2 text-xs"
                                  >
                                    Cancel
                                  </Button>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="destructive"
                                    disabled={busy}
                                    onClick={() => void handleRemoveMember(member.userId)}
                                    className="h-7 px-2 text-xs"
                                  >
                                    Leave
                                  </Button>
                                </div>
                              ) : (
                                <button
                                  type="button"
                                  title="Leave workspace"
                                  aria-label="Leave workspace"
                                  disabled={busy}
                                  onClick={() => setConfirmRemoveId(member.userId)}
                                  className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive disabled:opacity-50 cursor-pointer"
                                >
                                  <LogOut className="size-3.5" />
                                </button>
                              ))}
                          </div>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>

              {/* Active pending invites (admin only) */}
              {isAdmin && invites.length > 0 && (
                <div className="space-y-2">
                  <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                    Pending invite links ({invites.length})
                  </div>
                  <div className="divide-y rounded-lg border">
                    {invites.map((inv) => (
                      <div
                        key={inv.id}
                        className="flex items-center justify-between gap-2 px-3 py-2 text-xs"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="rounded bg-muted px-1.5 py-0.5 text-[11px] font-medium text-foreground">
                              {inv.role === 'admin' ? 'Admin' : 'Editor'}
                            </span>
                            <span className="truncate text-muted-foreground">
                              by @{inv.createdByUsername}
                            </span>
                          </div>
                          <div className="mt-0.5 text-[11px] text-muted-foreground/80">
                            Expires {formatInviteExpiry(inv.expiresAt)}
                          </div>
                        </div>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={revokingInviteId === inv.id}
                          onClick={() => void handleRevokeInvite(inv.id)}
                          className="h-7 px-2 text-xs text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        >
                          {revokingInviteId === inv.id ? (
                            <Loader2 className="size-3 animate-spin" />
                          ) : (
                            'Revoke'
                          )}
                        </Button>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </Dialog>
    </div>
  )
}
