import {
  BlockNoteSchema,
  createCodeBlockSpec,
  defaultBlockSpecs,
  defaultInlineContentSpecs,
  type PartialBlock,
} from '@blocknote/core'
import { codeBlockOptions } from '@blocknote/code-block'
import { withMultiColumn } from '@blocknote/xl-multi-column'
import { CalloutBlock } from '@/components/CalloutBlock'
import { ChildPagesBlock } from '@/components/ChildPagesBlock'
import { DatabaseBlock } from '@/components/database/DatabaseBlock'
import { PageLinkInline } from '@/components/PageLinkInline'
import { createEmbeddableVideoBlockSpec } from '@/lib/videoEmbed'

const SUPPORTED_CODE_LANGUAGES = codeBlockOptions.supportedLanguages ?? {}

const CODE_LANGUAGE_LOOKUP: Map<string, string> = (() => {
  const map = new Map<string, string>()
  for (const [id, spec] of Object.entries(SUPPORTED_CODE_LANGUAGES)) {
    map.set(id.toLowerCase(), id)
    if (Array.isArray(spec.aliases)) {
      for (const alias of spec.aliases) {
        map.set(alias.toLowerCase(), id)
      }
    }
  }
  if ('text' in SUPPORTED_CODE_LANGUAGES) {
    map.set('plaintext', 'text')
    map.set('none', 'text')
  }
  if ('shellscript' in SUPPORTED_CODE_LANGUAGES) {
    map.set('console', 'shellscript')
    map.set('terminal', 'shellscript')
  }
  return map
})()

export function normalizeCodeBlockLanguage(raw: unknown): string {
  if (typeof raw === 'string') {
    const key = raw.trim().toLowerCase()
    if (key) {
      const matched = CODE_LANGUAGE_LOOKUP.get(key)
      if (matched) return matched
    }
  }
  return 'text' in SUPPORTED_CODE_LANGUAGES
    ? 'text'
    : (codeBlockOptions.defaultLanguage ?? 'text')
}

function createSafeCodeBlockSpec() {
  const baseSpec = createCodeBlockSpec(codeBlockOptions)
  const baseRender = baseSpec.implementation.render
  const baseParse = baseSpec.implementation.parse

  const safeSpec: typeof baseSpec = {
    ...baseSpec,
    implementation: {
      ...baseSpec.implementation,
      meta: {
        ...baseSpec.implementation.meta,
        highlight: (block) => normalizeCodeBlockLanguage(block.props.language),
      },
      parse: baseParse
        ? (element) => {
            const parsed = baseParse(element)
            if (!parsed) return parsed
            return {
              ...parsed,
              ...(parsed.language !== undefined
                ? { language: normalizeCodeBlockLanguage(parsed.language) }
                : {}),
            }
          }
        : undefined,
      render: baseRender
        ? function (block, editor) {
            const safeLang = normalizeCodeBlockLanguage(block.props.language)
            const safeBlock =
              safeLang === block.props.language
                ? block
                : { ...block, props: { ...block.props, language: safeLang } }
            return baseRender.call(this, safeBlock, editor)
          }
        : undefined,
    },
  }
  return safeSpec
}

export const kibinotesSchema = withMultiColumn(
  BlockNoteSchema.create({
    blockSpecs: {
      ...defaultBlockSpecs,
      video: createEmbeddableVideoBlockSpec(),
      codeBlock: createSafeCodeBlockSpec(),
      callout: CalloutBlock(),
      childPages: ChildPagesBlock(),
      database: DatabaseBlock(),
    },
    inlineContentSpecs: {
      ...defaultInlineContentSpecs,
      pageLink: PageLinkInline,
    },
  }),
)

export type KibinotesPartialBlock = PartialBlock<
  typeof kibinotesSchema.blockSchema,
  typeof kibinotesSchema.inlineContentSchema,
  typeof kibinotesSchema.styleSchema
>

function normalizeInitialBlocks(blocks: unknown[]): KibinotesPartialBlock[] {
  return blocks.map((raw) => {
    if (!raw || typeof raw !== 'object') return raw as KibinotesPartialBlock
    const block = raw as Record<string, unknown>
    const rawChildren = Array.isArray(block.children) ? block.children : undefined
    if (block.type === 'callout') {
      const normalizedChildren =
        rawChildren && rawChildren.length > 0
          ? normalizeInitialBlocks(rawChildren)
          : [{ type: 'paragraph' as const }]
      return { ...block, children: normalizedChildren } as KibinotesPartialBlock
    }
    if (block.type === 'codeBlock') {
      const props =
        block.props && typeof block.props === 'object'
          ? (block.props as Record<string, unknown>)
          : {}
      const normalizedProps = {
        ...props,
        language: normalizeCodeBlockLanguage(props.language),
      }
      return {
        ...block,
        props: normalizedProps,
        ...(rawChildren ? { children: normalizeInitialBlocks(rawChildren) } : {}),
      } as KibinotesPartialBlock
    }
    if (rawChildren) {
      return { ...block, children: normalizeInitialBlocks(rawChildren) } as KibinotesPartialBlock
    }
    return block as KibinotesPartialBlock
  })
}

export function parseInitialBlocks(contentJson: string): KibinotesPartialBlock[] | undefined {
  if (!contentJson || contentJson.trim() === '' || contentJson.trim() === '[]') {
    return undefined
  }
  try {
    const parsed = JSON.parse(contentJson)
    if (Array.isArray(parsed) && parsed.length > 0) {
      return normalizeInitialBlocks(parsed)
    }
  } catch {
    // Fallback to empty editor if malformed
  }
  return undefined
}

function collectInlineText(content: unknown, out: string[]): void {
  if (typeof content === 'string') {
    if (content.trim()) out.push(content)
    return
  }
  if (Array.isArray(content)) {
    for (const item of content) {
      collectInlineText(item, out)
    }
    return
  }
  if (content && typeof content === 'object') {
    const obj = content as Record<string, unknown>
    if (obj.type === 'pageLink' && obj.props && typeof obj.props === 'object') {
      const props = obj.props as { label?: unknown; fallbackTitle?: unknown }
      const text =
        (typeof props.label === 'string' && props.label.trim()) ||
        (typeof props.fallbackTitle === 'string' && props.fallbackTitle.trim()) ||
        ''
      if (text) out.push(text)
    }
    if (typeof obj.text === 'string' && obj.text.trim()) {
      out.push(obj.text)
    }
    if (obj.content) {
      collectInlineText(obj.content, out)
    }
    if (Array.isArray(obj.rows)) {
      for (const row of obj.rows as Array<{ cells?: unknown[] }>) {
        if (Array.isArray(row?.cells)) {
          for (const cell of row.cells) {
            collectInlineText(cell, out)
          }
        }
      }
    }
  }
}

export function extractPlainText(blocks: unknown): string {
  if (!Array.isArray(blocks)) return ''
  const parts: string[] = []
  const visit = (items: unknown[]) => {
    for (const block of items) {
      if (!block || typeof block !== 'object') continue
      const b = block as {
        type?: unknown
        props?: Record<string, unknown>
        content?: unknown
        children?: unknown[]
      }
      if (
        (b.type === 'image' || b.type === 'video' || b.type === 'audio' || b.type === 'file') &&
        b.props &&
        typeof b.props === 'object'
      ) {
        if (typeof b.props.name === 'string' && b.props.name.trim()) {
          parts.push(b.props.name.trim())
        }
        if (typeof b.props.caption === 'string' && b.props.caption.trim()) {
          parts.push(b.props.caption.trim())
        }
      }
      if (b.content) {
        collectInlineText(b.content, parts)
      }
      if (Array.isArray(b.children) && b.children.length > 0) {
        visit(b.children)
      }
    }
  }
  visit(blocks)
  return parts.join(' ').replace(/\s+/g, ' ').trim()
}
