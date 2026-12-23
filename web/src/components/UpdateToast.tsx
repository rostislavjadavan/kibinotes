import { useState } from 'react'
import { createPortal } from 'react-dom'
import { Loader2, RefreshCw, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { dismissUpdateToast, reloadForUpdate, useAppVersion } from '@/lib/appVersion'

export function UpdateToast() {
  const { updateAvailable, dismissed, currentVersion, latestVersion } = useAppVersion()
  const [reloading, setReloading] = useState(false)

  if (!updateAvailable || dismissed) return null
  if (typeof document === 'undefined') return null

  const showVersion = Boolean(latestVersion && latestVersion !== currentVersion)
  const title = showVersion
    ? `kibinotes ${latestVersion} is available`
    : 'New version available'

  const handleReload = () => {
    if (reloading) return
    setReloading(true)
    void reloadForUpdate()
  }

  return createPortal(
    <div
      role="status"
      aria-live="polite"
      className="fixed right-4 bottom-4 left-4 z-50 flex justify-end pointer-events-none sm:left-auto"
    >
      <div className="pointer-events-auto flex w-full max-w-sm items-center gap-3 rounded-lg border border-border bg-popover px-3.5 py-2.5 text-popover-foreground shadow-lg">
        <div
          aria-hidden="true"
          className="flex size-7 shrink-0 items-center justify-center rounded-md border border-border/70 bg-muted/60 text-foreground"
        >
          <RefreshCw className="size-3.5 shrink-0" />
        </div>
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-medium leading-tight text-foreground">
            {title}
          </p>
          <p className="mt-0.5 text-[12px] leading-snug text-muted-foreground">
            Reload to get the latest updates.
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button
            type="button"
            size="sm"
            disabled={reloading}
            onClick={handleReload}
            className="h-7 px-2.5 text-[12.5px]"
          >
            {reloading ? (
              <>
                <Loader2 className="size-3.5 shrink-0 animate-spin" />
                Reloading
              </>
            ) : (
              'Reload'
            )}
          </Button>
          <button
            type="button"
            onClick={dismissUpdateToast}
            disabled={reloading}
            aria-label="Dismiss update notification"
            className="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer disabled:opacity-50"
          >
            <X className="size-3.5 shrink-0" />
          </button>
        </div>
      </div>
    </div>,
    document.body,
  )
}
