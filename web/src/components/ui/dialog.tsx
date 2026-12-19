import * as React from 'react'
import { createPortal } from 'react-dom'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'

interface DialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title?: string
  description?: string
  headerIcon?: React.ReactNode
  children: React.ReactNode
  className?: string
  hideHeader?: boolean
}

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  headerIcon,
  children,
  className,
  hideHeader = false,
}: DialogProps) {
  React.useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onOpenChange(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onOpenChange])

  if (!open) return null

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/45 p-4 pt-[6vh] pb-6 backdrop-blur-[1px]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onOpenChange(false)
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        className={cn(
          'relative flex max-h-[88vh] w-full max-w-md flex-col rounded-lg border bg-popover text-popover-foreground shadow-lg',
          className,
        )}
      >
        {!hideHeader && (
          <div className="flex shrink-0 items-start justify-between gap-3 border-b px-5 py-4">
            <div className="flex min-w-0 items-center gap-3">
              {headerIcon}
              <div className="min-w-0">
                {title && <h2 className="text-base font-semibold leading-tight">{title}</h2>}
                {description && (
                  <p className="mt-1 text-sm text-muted-foreground">{description}</p>
                )}
              </div>
            </div>
            <button
              type="button"
              aria-label="Close dialog"
              onClick={() => onOpenChange(false)}
              className="rounded-sm p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <X className="size-4" />
            </button>
          </div>
        )}
        <div
          className={cn(
            'min-h-0 flex-1',
            hideHeader ? 'flex flex-col overflow-hidden' : 'overflow-y-auto p-5',
          )}
        >
          {children}
        </div>
      </div>
    </div>,
    document.body,
  )
}
