import {
  AlignLeft,
  Calendar,
  CheckSquare,
  CircleDot,
  Hash,
  Link2,
  ListChecks,
  Type,
} from 'lucide-react'
import type { DatabasePropertyType } from '@/api/client'
import { cn } from '@/lib/utils'

interface PropertyIconProps {
  type: DatabasePropertyType | 'title'
  className?: string
}

export function PropertyIcon({ type, className }: PropertyIconProps) {
  const cls = cn('size-3.5 shrink-0 text-muted-foreground', className)
  switch (type) {
    case 'title':
      return <Type className={cls} />
    case 'text':
      return <AlignLeft className={cls} />
    case 'number':
      return <Hash className={cls} />
    case 'checkbox':
      return <CheckSquare className={cls} />
    case 'select':
      return <CircleDot className={cls} />
    case 'multi_select':
      return <ListChecks className={cls} />
    case 'date':
      return <Calendar className={cls} />
    case 'url':
      return <Link2 className={cls} />
  }
}
