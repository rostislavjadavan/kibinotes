import * as React from 'react'
import { Eye, EyeOff } from 'lucide-react'
import { cn } from '@/lib/utils'

export type PasswordInputProps = Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'>

/**
 * Password input with a dedicated sibling visibility toggle button outside the
 * <input> element's right edge so browser/extension password managers (1Password,
 * Bitwarden, iCloud Keychain, etc.) anchor their icon inside the <input> without
 * colliding with the eye toggle.
 */
export const PasswordInput = React.forwardRef<HTMLInputElement, PasswordInputProps>(
  ({ className, ...props }, ref) => {
    const [visible, setVisible] = React.useState(false)

    return (
      <div
        className={cn(
          'flex h-9 w-full items-center overflow-hidden rounded-md border border-input bg-background shadow-xs transition-colors focus-within:ring-2 focus-within:ring-ring has-[input:disabled]:cursor-not-allowed has-[input:disabled]:opacity-50',
          className,
        )}
      >
        <input
          ref={ref}
          type={visible ? 'text' : 'password'}
          className="h-full min-w-0 flex-1 bg-transparent px-3 py-1 text-sm placeholder:text-muted-foreground focus:outline-none disabled:cursor-not-allowed"
          {...props}
        />
        <button
          type="button"
          onClick={() => setVisible((v) => !v)}
          aria-label={visible ? 'Hide password' : 'Show password'}
          aria-pressed={visible}
          title={visible ? 'Hide password' : 'Show password'}
          className="flex h-full shrink-0 items-center justify-center border-l border-input/60 px-2.5 text-muted-foreground transition-colors hover:bg-accent/60 hover:text-foreground focus-visible:bg-accent/60 focus-visible:text-foreground focus-visible:outline-none cursor-pointer"
        >
          {visible ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
        </button>
      </div>
    )
  },
)
PasswordInput.displayName = 'PasswordInput'
