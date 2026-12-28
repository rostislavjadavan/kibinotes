import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { AlertCircle, ArrowRight, CheckCircle2, Loader2, Shield, Users } from 'lucide-react'
import { api, ApiError, type InvitePreview, type User } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { PasswordInput } from '@/components/ui/password-input'
import { WorkspaceAvatar } from '@/components/WorkspaceSwitcher'
import { cn } from '@/lib/utils'
import kibinotesIcon from '@/assets/kibinotes-icon.png'

interface InvitePageProps {
  user: User | null
  onAuthenticated: (user: User) => void
}

function formatExpiry(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

export function InvitePage({ user, onAuthenticated }: InvitePageProps) {
  const { token } = useParams<{ token: string }>()
  const navigate = useNavigate()

  const [preview, setPreview] = useState<InvitePreview | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)

  const [authTab, setAuthTab] = useState<'signup' | 'login'>('signup')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)

  useEffect(() => {
    if (!token) {
      setLoadError('Invalid invite link.')
      setLoading(false)
      return
    }
    let cancelled = false
    setLoading(true)
    setLoadError(null)
    api.invites
      .preview(token)
      .then((res) => {
        if (!cancelled) {
          setPreview(res)
          setLoading(false)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setLoadError(
            err instanceof ApiError && err.status === 404
              ? 'This invite link is invalid, has already been used, or has expired.'
              : 'Could not load this invite link.',
          )
          setLoading(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [token, user?.id])

  const handleAccept = async () => {
    if (!token || submitting) return
    setSubmitting(true)
    setActionError(null)
    try {
      const res = await api.invites.accept(token)
      navigate(`/w/${res.workspace.id}/d/${res.workspace.rootDocumentId}`, { replace: true })
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Failed to join workspace.')
      setSubmitting(false)
    }
  }

  const handleAuthSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || submitting) return
    setSubmitting(true)
    setActionError(null)
    try {
      if (authTab === 'signup') {
        const res = await api.invites.signup(token, username, password)
        onAuthenticated(res.user)
        navigate(`/w/${res.defaultWorkspaceId}/d/${res.defaultDocumentId}`, { replace: true })
      } else {
        const loginRes = await api.auth.login(username, password)
        const accepted = await api.invites.accept(token)
        onAuthenticated(loginRes.user)
        navigate(`/w/${accepted.workspace.id}/d/${accepted.workspace.rootDocumentId}`, {
          replace: true,
        })
      }
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Could not complete invitation.')
      setSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-12">
      <div className="w-full max-w-sm space-y-6">
        <div className="flex flex-col items-center text-center">
          <img
            src={kibinotesIcon}
            alt="kibinotes"
            className="mb-4 size-12 rounded-xl object-contain"
          />
          <h1 className="text-xl font-semibold tracking-tight text-foreground">
            Workspace invitation
          </h1>
        </div>

        <div className="rounded-xl border bg-card p-6 text-card-foreground shadow-sm">
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
              Checking invitation…
            </div>
          ) : loadError || !preview ? (
            <div className="space-y-4 text-center">
              <div className="mx-auto flex size-10 items-center justify-center rounded-full bg-destructive/10 text-destructive">
                <AlertCircle className="size-5" />
              </div>
              <div className="space-y-1">
                <p className="text-sm font-medium text-foreground">Invite unavailable</p>
                <p className="text-xs text-muted-foreground">{loadError}</p>
              </div>
              <Link
                to={user ? '/' : '/login'}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-foreground underline underline-offset-4 hover:opacity-80"
              >
                {user ? 'Go to your workspace' : 'Go to sign in'}
              </Link>
            </div>
          ) : (
            <div className="space-y-5">
              {/* Workspace preview card */}
              <div className="flex items-center gap-3.5 rounded-lg border bg-muted/40 p-3.5">
                <WorkspaceAvatar
                  name={preview.workspaceName}
                  icon={preview.workspaceIcon}
                  color={preview.workspaceColor}
                  uploadIconUrl={
                    token && preview.workspaceIcon.startsWith('upload:')
                      ? `/api/invites/${encodeURIComponent(token)}/icon?v=${encodeURIComponent(preview.workspaceIcon.slice(7))}`
                      : undefined
                  }
                  size="lg"
                />
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-semibold text-foreground">
                    {preview.workspaceName}
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                    <span className="inline-flex items-center gap-1 rounded-full border bg-background px-2 py-0.5 text-[11px] font-medium text-foreground">
                      {preview.role === 'admin' ? (
                        <Shield className="size-3" />
                      ) : (
                        <Users className="size-3" />
                      )}
                      {preview.role === 'admin' ? 'Admin' : 'Editor'}
                    </span>
                    <span>by @{preview.invitedBy}</span>
                  </div>
                  {preview.expiresAt && (
                    <p className="mt-1 text-[11px] text-muted-foreground/80">
                      Expires {formatExpiry(preview.expiresAt)}
                    </p>
                  )}
                </div>
              </div>

              {user ? (
                preview.alreadyMember ? (
                  <div className="space-y-3 text-center">
                    <div className="flex items-center justify-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400">
                      <CheckCircle2 className="size-4" />
                      You are already a member as @{user.username}
                    </div>
                    <Button
                      className="w-full"
                      onClick={() => navigate(`/w/${preview.workspaceId}`, { replace: true })}
                    >
                      Open workspace
                      <ArrowRight className="size-4" />
                    </Button>
                  </div>
                ) : (
                  <div className="space-y-3">
                    <p className="text-center text-xs text-muted-foreground">
                      Joining as <span className="font-medium text-foreground">@{user.username}</span>
                    </p>
                    {actionError && (
                      <p className="rounded-md bg-destructive/10 px-3 py-2 text-xs text-destructive">
                        {actionError}
                      </p>
                    )}
                    <Button className="w-full" disabled={submitting} onClick={() => void handleAccept()}>
                      {submitting ? (
                        <>
                          <Loader2 className="size-4 animate-spin" />
                          Joining…
                        </>
                      ) : (
                        <>
                          Join workspace
                          <ArrowRight className="size-4" />
                        </>
                      )}
                    </Button>
                  </div>
                )
              ) : (
                <div className="space-y-4">
                  <div className="grid grid-cols-2 rounded-lg bg-muted p-0.5 text-xs">
                    <button
                      type="button"
                      onClick={() => {
                        setAuthTab('signup')
                        setActionError(null)
                      }}
                      className={cn(
                        'rounded-md py-1.5 font-medium transition-colors cursor-pointer',
                        authTab === 'signup'
                          ? 'bg-background text-foreground shadow-xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      Create account
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setAuthTab('login')
                        setActionError(null)
                      }}
                      className={cn(
                        'rounded-md py-1.5 font-medium transition-colors cursor-pointer',
                        authTab === 'login'
                          ? 'bg-background text-foreground shadow-xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      Sign in
                    </button>
                  </div>

                  <form onSubmit={handleAuthSubmit} className="space-y-3">
                    <div className="space-y-1.5">
                      <label htmlFor="invite-username" className="text-xs font-medium text-foreground">
                        Username
                      </label>
                      <Input
                        id="invite-username"
                        name="username"
                        autoComplete="username"
                        required
                        value={username}
                        onChange={(e) => setUsername(e.target.value)}
                        placeholder={authTab === 'signup' ? 'Choose a username' : 'Your username'}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <label htmlFor="invite-password" className="text-xs font-medium text-foreground">
                        Password
                      </label>
                      <PasswordInput
                        id="invite-password"
                        name="password"
                        autoComplete={authTab === 'signup' ? 'new-password' : 'current-password'}
                        required
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder={authTab === 'signup' ? 'At least 8 characters' : 'Your password'}
                      />
                    </div>

                    {actionError && (
                      <p className="rounded-md bg-destructive/10 px-3 py-2 text-xs text-destructive">
                        {actionError}
                      </p>
                    )}

                    <Button type="submit" className="w-full" disabled={submitting}>
                      {submitting ? (
                        <>
                          <Loader2 className="size-4 animate-spin" />
                          {authTab === 'signup' ? 'Creating account…' : 'Signing in…'}
                        </>
                      ) : authTab === 'signup' ? (
                        'Create account & join'
                      ) : (
                        'Sign in & join'
                      )}
                    </Button>
                  </form>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
