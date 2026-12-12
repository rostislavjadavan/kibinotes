import { useEffect, useRef, useState } from 'react'
import { createExtension } from '@blocknote/core'
import { createReactBlockSpec } from '@blocknote/react'
import { NodeSelection, Plugin, PluginKey, TextSelection } from 'prosemirror-state'
import { Palette } from 'lucide-react'
import { cn } from '@/lib/utils'

export const CALLOUT_COLORS = [
  { id: 'gray', label: 'Gray', swatch: 'var(--bn-colors-highlights-gray-background)' },
  { id: 'default', label: 'Default', swatch: 'var(--background)' },
  { id: 'brown', label: 'Brown', swatch: 'var(--bn-colors-highlights-brown-background)' },
  { id: 'red', label: 'Red', swatch: 'var(--bn-colors-highlights-red-background)' },
  { id: 'orange', label: 'Orange', swatch: 'var(--bn-colors-highlights-orange-background)' },
  { id: 'yellow', label: 'Yellow', swatch: 'var(--bn-colors-highlights-yellow-background)' },
  { id: 'green', label: 'Green', swatch: 'var(--bn-colors-highlights-green-background)' },
  { id: 'blue', label: 'Blue', swatch: 'var(--bn-colors-highlights-blue-background)' },
  { id: 'purple', label: 'Purple', swatch: 'var(--bn-colors-highlights-purple-background)' },
  { id: 'pink', label: 'Pink', swatch: 'var(--bn-colors-highlights-pink-background)' },
] as const

export type CalloutColorId = (typeof CALLOUT_COLORS)[number]['id']

const CALLOUT_COLOR_VALUES = [
  'gray',
  'default',
  'brown',
  'red',
  'orange',
  'yellow',
  'green',
  'blue',
  'purple',
  'pink',
] as const

const VALID_CALLOUT_COLORS = new Set<string>(CALLOUT_COLOR_VALUES)

export const CalloutBlock = createReactBlockSpec(
  {
    type: 'callout',
    propSchema: {
      backgroundColor: {
        default: 'gray' as const,
        values: CALLOUT_COLOR_VALUES,
      },
    },
    content: 'none',
    layoutOnly: true,
    children: { allow: 'blocks' },
  },
  {
    parse: (el) => {
      if (!el.classList.contains('kibinotes-callout')) return undefined
      const raw = el.getAttribute('data-background-color') ?? 'gray'
      const backgroundColor = VALID_CALLOUT_COLORS.has(raw)
        ? (raw as CalloutColorId)
        : 'gray'
      return { backgroundColor }
    },
    renderFrame: ({ block, editor, slotRef }) => {
      const [pickerOpen, setPickerOpen] = useState(false)
      const pickerRef = useRef<HTMLDivElement>(null)
      const bgColor = (block.props.backgroundColor || 'gray') as CalloutColorId

      useEffect(() => {
        if (!pickerOpen) return
        const onMouseDown = (e: MouseEvent) => {
          if (pickerRef.current && !pickerRef.current.contains(e.target as Node)) {
            setPickerOpen(false)
          }
        }
        const onKeyDown = (e: KeyboardEvent) => {
          if (e.key === 'Escape') {
            setPickerOpen(false)
          }
        }
        document.addEventListener('mousedown', onMouseDown)
        window.addEventListener('keydown', onKeyDown)
        return () => {
          document.removeEventListener('mousedown', onMouseDown)
          window.removeEventListener('keydown', onKeyDown)
        }
      }, [pickerOpen])

      const selectColor = (next: CalloutColorId) => {
        editor.updateBlock(block, {
          props: { backgroundColor: next },
        })
        setPickerOpen(false)
      }

      return (
        <div
          className="kibinotes-callout group/callout relative rounded-lg px-4 py-3 transition-colors"
          data-background-color={bgColor}
        >
          {editor.isEditable && (
            <div
              ref={pickerRef}
              contentEditable={false}
              onMouseDown={(e) => e.stopPropagation()}
              className={cn(
                'bn-drag-exclude absolute right-2 top-2 transition-opacity',
                pickerOpen
                  ? 'z-30 opacity-100'
                  : 'z-10 opacity-0 group-hover/callout:opacity-100 focus-within:opacity-100',
              )}
            >
              <button
                type="button"
                title="Change background color"
                aria-label="Change callout background color"
                aria-expanded={pickerOpen}
                onClick={(e) => {
                  e.stopPropagation()
                  setPickerOpen((o) => !o)
                }}
                className={cn(
                  'flex h-6 w-6 items-center justify-center rounded-md border border-border/70 bg-background/80 text-muted-foreground backdrop-blur-xs transition-colors hover:bg-background hover:text-foreground cursor-pointer',
                  pickerOpen && 'bg-background text-foreground',
                )}
              >
                <Palette className="size-3.5" />
              </button>

              {pickerOpen && (
                <div
                  role="radiogroup"
                  aria-label="Callout background color"
                  className="absolute right-0 top-full mt-1.5 flex items-center gap-1.5 rounded-lg border bg-popover p-1.5 shadow-md"
                >
                  {CALLOUT_COLORS.map((c) => {
                    const selected = bgColor === c.id
                    return (
                      <button
                        key={c.id}
                        type="button"
                        role="radio"
                        aria-checked={selected}
                        title={c.label}
                        aria-label={`${c.label} background`}
                        onClick={(e) => {
                          e.stopPropagation()
                          selectColor(c.id)
                        }}
                        style={{ backgroundColor: c.swatch }}
                        className={cn(
                          'h-5 w-5 rounded-full border border-foreground/20 transition-transform cursor-pointer',
                          selected
                            ? 'scale-110 ring-2 ring-ring ring-offset-2 ring-offset-popover'
                            : 'hover:scale-105',
                        )}
                      />
                    )
                  })}
                </div>
              )}
            </div>
          )}

          <div ref={slotRef} className="kibinotes-callout-slot min-w-0" />
        </div>
      )
    },
  },
  [
    createExtension(({ editor }) => {
      type AnyBlock = {
        id: string
        type: string
        content?: unknown
        children?: AnyBlock[]
      }

      const isBlockEmpty = (b: AnyBlock): boolean => {
        if (b.type === 'paragraph') {
          const hasChildren = Array.isArray(b.children) && b.children.length > 0
          if (hasChildren) return false
          if (!b.content) return true
          return Array.isArray(b.content) && b.content.length === 0
        }
        return false
      }

      const collectIds = (b: AnyBlock, out: Set<string>) => {
        out.add(b.id)
        if (Array.isArray(b.children)) {
          for (const child of b.children) {
            collectIds(child, out)
          }
        }
      }

      const collectRemovedBlocks = (
        blocks: AnyBlock[],
        removeIds: Set<string>,
        out: AnyBlock[],
      ) => {
        for (const b of blocks) {
          if (removeIds.has(b.id)) {
            out.push(b)
          } else if (Array.isArray(b.children) && b.children.length > 0) {
            collectRemovedBlocks(b.children, removeIds, out)
          }
        }
      }

      const hasRemainingNonEmptyChild = (
        children: AnyBlock[],
        removeIds: Set<string>,
      ): boolean => {
        for (const child of children) {
          if (removeIds.has(child.id)) continue
          if (!isBlockEmpty(child)) return true
        }
        return false
      }

      const hasAnyRemovedDescendant = (
        children: AnyBlock[],
        removeIds: Set<string>,
      ): boolean => {
        for (const child of children) {
          if (removeIds.has(child.id)) return true
          if (
            Array.isArray(child.children) &&
            hasAnyRemovedDescendant(child.children, removeIds)
          ) {
            return true
          }
        }
        return false
      }

      return {
        key: 'calloutPersistence',
        mount() {
          const originalRemoveBlocks = editor.removeBlocks.bind(editor)

          editor.removeBlocks = ((blocksToRemove: Parameters<typeof editor.removeBlocks>[0]) => {
            const removeIds = new Set(
              blocksToRemove.map((b) => (typeof b === 'string' ? b : b.id)),
            )
            if (removeIds.size === 0) {
              return originalRemoveBlocks(blocksToRemove)
            }

            const protectedCallouts: AnyBlock[] = []
            const handledIds = new Set<string>()

            const scan = (blocks: AnyBlock[]) => {
              for (const block of blocks) {
                // If the callout itself is being removed, let BlockNote delete it normally.
                if (removeIds.has(block.id)) continue

                const children = Array.isArray(block.children) ? block.children : []
                if (
                  block.type === 'callout' &&
                  hasAnyRemovedDescendant(children, removeIds) &&
                  !hasRemainingNonEmptyChild(children, removeIds)
                ) {
                  protectedCallouts.push(block)
                  for (const child of children) {
                    collectIds(child, handledIds)
                  }
                  continue
                }

                if (children.length > 0) {
                  scan(children)
                }
              }
            }

            scan(editor.document as unknown as AnyBlock[])

            if (protectedCallouts.length === 0) {
              return originalRemoveBlocks(blocksToRemove)
            }

            const remainingToRemove = blocksToRemove.filter((b) => {
              const id = typeof b === 'string' ? b : b.id
              return !handledIds.has(id)
            })

            const removedFromCallouts: AnyBlock[] = []
            for (const callout of protectedCallouts) {
              collectRemovedBlocks(callout.children ?? [], removeIds, removedFromCallouts)
            }

            let removedOutside: ReturnType<typeof originalRemoveBlocks> = []
            editor.transact(() => {
              if (remainingToRemove.length > 0) {
                removedOutside = originalRemoveBlocks(remainingToRemove)
              }
              for (const callout of protectedCallouts) {
                editor.updateBlock(callout.id, {
                  children: [{ type: 'paragraph' }],
                })
              }
            })

            return [
              ...removedOutside,
              ...(removedFromCallouts as unknown as ReturnType<typeof originalRemoveBlocks>),
            ]
          }) as typeof editor.removeBlocks

          return () => {
            editor.removeBlocks = originalRemoveBlocks
          }
        },
        prosemirrorPlugins: [
          new Plugin({
            key: new PluginKey('kibinotesCalloutPersistence'),
            props: {
              handleKeyDown(view, event) {
                if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) {
                  return false
                }
                const { state } = view
                const { selection } = state
                const { callout, blockContainer, paragraph } = state.schema.nodes
                if (!callout || !blockContainer || !paragraph) return false

                // 1) Backspace/Delete on a NodeSelection of the sole direct child inside a callout:
                // replace that child with an empty paragraph instead of dissolving the callout.
                if (
                  (event.key === 'Backspace' || event.key === 'Delete') &&
                  selection instanceof NodeSelection
                ) {
                  const $from = selection.$from
                  const isDirectChild =
                    $from.depth >= 1 && $from.node($from.depth).type === callout
                  const isDirectBlockContent =
                    $from.depth >= 2 &&
                    $from.node($from.depth).type === blockContainer &&
                    $from.node($from.depth).childCount === 1 &&
                    $from.node($from.depth - 1).type === callout
                  const calloutDepth = isDirectChild
                    ? $from.depth
                    : isDirectBlockContent
                      ? $from.depth - 1
                      : -1

                  if (calloutDepth >= 1 && $from.node(calloutDepth).childCount === 1) {
                    const calloutStart = $from.start(calloutDepth)
                    const calloutEnd = $from.end(calloutDepth)
                    const tr = state.tr.replaceWith(
                      calloutStart,
                      calloutEnd,
                      blockContainer.create(undefined, paragraph.create()),
                    )
                    const target = Math.min(calloutStart + 2, tr.doc.content.size)
                    tr.setSelection(TextSelection.near(tr.doc.resolve(target)))
                    view.dispatch(tr)
                    return true
                  }
                  return false
                }

                // 2) Backspace at offset 0 of the first plain paragraph inside a callout:
                // stay inside the callout instead of lifting the paragraph out and dissolving it.
                if (event.key === 'Backspace' && selection.empty) {
                  const { $from } = selection
                  if ($from.parentOffset !== 0 || $from.parent.type !== paragraph) {
                    return false
                  }
                  if ($from.depth < 2) return false
                  const container = $from.node($from.depth - 1)
                  const parentLayout = $from.node($from.depth - 2)
                  if (
                    container.type === blockContainer &&
                    parentLayout.type === callout &&
                    $from.index($from.depth - 2) === 0
                  ) {
                    return true
                  }
                  return false
                }

                // 3) Forward Delete at the end of a block right before an empty callout:
                // don't pull the callout's sole empty paragraph out and dissolve the callout.
                if (event.key === 'Delete' && selection.empty) {
                  const { $from } = selection
                  if ($from.parentOffset !== $from.parent.content.size || $from.depth < 2) {
                    return false
                  }
                  const container = $from.node($from.depth - 1)
                  if (container.type !== blockContainer) return false
                  const afterContainer = state.doc.resolve($from.after($from.depth - 1))
                  const nextNode = afterContainer.nodeAfter
                  if (
                    nextNode &&
                    nextNode.type === callout &&
                    nextNode.childCount === 1 &&
                    nextNode.firstChild?.type === blockContainer &&
                    nextNode.firstChild.childCount === 1 &&
                    nextNode.firstChild.firstChild?.type === paragraph &&
                    nextNode.firstChild.firstChild.content.size === 0
                  ) {
                    return true
                  }
                }

                return false
              },
            },
            appendTransaction(transactions, oldState, newState) {
              if (!transactions.some((tr) => tr.docChanged)) return null
              if (transactions.some((tr) => tr.getMeta('history$'))) return null

              // Only recover callouts dissolved by native ProseMirror drag-out / cut
              // where the old selection was strictly inside the callout (not selecting the callout itself).
              const isDropOrCut = transactions.some((tr) => {
                const uiEvent = tr.getMeta('uiEvent')
                return uiEvent === 'drop' || uiEvent === 'cut'
              })
              if (!isDropOrCut) return null

              const { callout, blockContainer, paragraph } = newState.schema.nodes
              if (!callout || !blockContainer || !paragraph) return null

              const survivingIds = new Set<string>()
              newState.doc.descendants((node) => {
                if (node.type === callout && typeof node.attrs.id === 'string') {
                  survivingIds.add(node.attrs.id)
                }
                return true
              })

              const oldSelFrom = oldState.selection.from
              const oldSelTo = oldState.selection.to
              const vanished: Array<{ pos: number; attrs: Record<string, unknown> }> = []

              oldState.doc.descendants((node, pos) => {
                if (node.type === callout) {
                  const id = typeof node.attrs.id === 'string' ? node.attrs.id : ''
                  const end = pos + node.nodeSize
                  if (
                    id &&
                    !survivingIds.has(id) &&
                    oldSelFrom > pos &&
                    oldSelTo < end
                  ) {
                    vanished.push({ pos, attrs: { ...node.attrs } })
                  }
                }
                return true
              })

              if (vanished.length === 0) return null

              const tr = newState.tr
              for (let i = vanished.length - 1; i >= 0; i--) {
                let mappedPos = vanished[i].pos
                for (const t of transactions) {
                  mappedPos = t.mapping.map(mappedPos, -1)
                }
                mappedPos = Math.max(0, Math.min(mappedPos, tr.doc.content.size))
                const $pos = tr.doc.resolve(mappedPos)
                const restored = callout.create(
                  vanished[i].attrs,
                  blockContainer.create(undefined, paragraph.create()),
                )
                if ($pos.parent.canReplaceWith($pos.index(), $pos.index(), callout)) {
                  tr.insert(mappedPos, restored)
                }
              }

              return tr.docChanged ? tr : null
            },
          }),
        ],
      }
    })(),
  ],
)
