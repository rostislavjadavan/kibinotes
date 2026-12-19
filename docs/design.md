# Design Guidelines — kibinotes

Visual and interaction standards for **kibinotes**. Every new feature, custom block, modal, popover, and editor control should follow these rules so the app stays calm, compact, and cohesive.

---

## 1. Visual Philosophy

- **Editorial & calm:** Warm paper light palette anchored to the brand's warm charcoal (`#38382e`) for foregrounds and primary actions, paired with a low-glare charcoal dark palette (`#23231e` canvas / `#1e1e1a` sidebar / `#38382e` accents — never harsh pitch black or stark neon chrome).
- **Content first:** Borders are subtle (`border-border/70`–`border-border/80`), actions stay quiet until hovered or focused, and chrome never competes with written notes.
- **No un-themed colors:** Always use CSS theme tokens (`bg-background`, `bg-popover`, `bg-card`, `bg-muted`, `bg-accent`, `text-foreground`, `text-muted-foreground`, `border-border`) rather than hardcoded grays or black/white.

---

## 2. Typography Scale

Keep a clear separation between **UI Chrome** (compact, scannable) and **Document Content** (generous editorial reading size).

### UI Chrome (Sidebar, Top Bar, Popovers, Slash Menu, Database Controls)
| Role | Size | Weight / Style | Examples |
|---|---|---|---|
| Section / group header | `11px` (`text-[11px]`) | `font-semibold uppercase tracking-[0.05em] text-muted-foreground` | Sidebar `PAGES`, slash menu group headers, popover headings |
| Secondary / meta / subtext | `11.5px–12px` (`text-[11.5px]`, `text-xs`) | `font-normal` or `font-medium` (`text-muted-foreground`) | Slash menu descriptions, save status, tag pills, row counts, dates |
| Primary controls & menu items | `12.5px–13.5px` (`text-[12.5px]`, `text-[13px]`, `text-[13.5px]`) | `font-medium` for interactive items, `font-normal` for inputs/cells | Sidebar tree rows, breadcrumbs, slash menu titles, database view tabs, table cells, list items, board cards |
| Inline block / section title | `15px` (`text-[15px]`) | `font-semibold` | Inline database title |
| Monospace / numeric cells | `12px–13px` | `font-mono tabular-nums` | Database number cells, keyboard shortcuts, inline code |

### Document Content (BlockNote Reading Canvas)
- **Page title:** `2rem` → `2.35rem` (`32px–37.5px`), `font-bold`, `tracking-[-0.03em]`.
- **Headings:** H1 `26px`, H2 `21px`, H3 `17.5px`, H4 `15.6px` (always visually subordinate to the page title).
- **Body text:** `15.5px` (`0.96875rem`), `line-height: 1.68`, `Inter Variable`.

---

## 3. Icon Sizing & Proportion Rules

Icons should sit **just slightly taller than the x-height/cap-height of their paired text**—never chunky or oversized.

> [!IMPORTANT]
> **Always use Tailwind `size-*` classes (`size-3`, `size-3.5`, `size-4`) on `<svg>` / Lucide / Iconify icons—never `h-* w-*` alone.**
> `@blocknote/shadcn` ships `.bn-shadcn svg:not([class*=size-]) { width: revert; height: revert; }`, which silently inflates any SVG inside the editor that lacks a `size-*` class back to `24px × 24px`.

| Context | Paired Text | Icon Class | Pixel Size |
|---|---|---|---|
| Micro badges, clear `×`, hover trash/reorder buttons, external link indicators | `11px–12px` | `size-3` | `12px` |
| Standard UI controls: sidebar items, breadcrumbs, toolbar buttons, filter/sort/view tabs, property icons, database row/card icons, slash menu glyphs | `12.5px–13.5px` | `size-3.5` | `14px` |
| Inline block headers (e.g., database title), dialog headers, standalone icon buttons | `14px–16px` | `size-4` | `16px` |
| Page hero icon (above page title) | `32px–37.5px` | `size-10` | `40px` |

- Always include `shrink-0` on icons inside flex rows so long titles truncate cleanly instead of squishing the icon.
- `DocumentIcon` defaults to `size-3.5` so emojis, Fluent icons, Lucide icons, and Tech icons match `13px–13.5px` rows consistently across the sidebar, breadcrumbs, quick search, and databases.

---

## 4. Menus, Popovers & Modals

- **Slash Command Menu (`.bn-suggestion-menu`):** Styled in [styles.css](../web/src/styles.css) to match app chrome—`11px` uppercase group labels, `13px` medium item titles, `11.5px` muted subtext, and compact `26×26px` bordered icon chips housing `14px` icons.
- **Popovers:** `rounded-lg border border-border bg-popover p-1.5 text-popover-foreground shadow-lg`, always closing on outside `mousedown` and `Escape`, and stopping `mousedown` / `keydown` propagation when rendered inside BlockNote custom blocks.
- **Modals:** Always render through `components/ui/dialog.tsx` (`createPortal(..., document.body)`) so sidebar transforms or block stacking contexts never trap fixed overlays.

---

## 5. Interactive Polish & Layout

- **Pointer cursors:** Explicit `cursor-pointer` on clickable buttons/rows/cards, `cursor-text` on inline-editable titles and table cells.
- **Hover-revealed chrome:** Secondary per-row/per-block actions (`Open`, `Trash`, toolbar overlays) use `opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100` so resting views stay uncluttered while remaining keyboard-accessible.
- **Color tags:** Reuse the shared 9-tone light/dark tag palette (`gray`, `brown`, `red`, `orange`, `yellow`, `green`, `blue`, `purple`, `pink`) across Callout, Child Pages, and Database `select`/`multi_select` pills.
- **Canvas width:** Standard pages center at `max-w-[900px]` (`px-6 sm:px-14 md:px-20`); pages with **Full width** enabled expand to `max-w-full` (`px-6 sm:px-10 md:px-14`).
- **Custom block margins & Side Menu alignment:** Apply vertical spacing between custom blocks on `.bn-block-outer` (not `my-*` on the inner block root) so BlockNote's six-dots side menu aligns cleanly with the block's top edge, and register custom vertical offsets in `getSideMenuCrossAxisOffset` inside `DocumentEditor.tsx`.
