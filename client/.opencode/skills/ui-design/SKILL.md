---
name: rossete-ui-style
description: Build and refine Rossete interfaces using a calm, dark, compact, card-centric worldbuilding workspace aesthetic inspired by vvd. Use for application screens, navigation, editors, cards, panels, tool surfaces, dialogs, and responsive layouts.
---

# Rossete UI Style Skill

## Purpose

Create a cohesive Rossete interface for worldbuilders, writers, game directors, and historians. The visual direction takes cues from vvd's quiet, dark, workspace-first product design: the interface should organize complex worlds without competing with their content.

This is a design-language reference, not a request to reproduce vvd's logo, proprietary assets, exact screens, or source code. Use Rossete's own identity and product vocabulary.

## Core design principles

1. **Content is the hero.** Cards, documents, maps, timelines, and story material should dominate. Chrome stays quiet.
2. **Workspace, not dashboard.** Prefer persistent navigation, tabs, side panels, and focused work surfaces over large KPI tiles or oversized hero sections.
3. **Dense but breathable.** Support large worlds and long lists. Use compact controls and rows, but preserve clear grouping and comfortable reading.
4. **Subtle surfaces.** Separate regions with small tonal shifts and thin borders, not heavy shadows, bright outlines, or excessive cards-within-cards.
5. **One visual grammar.** Cards, folders, documents, tabs, menus, and tool panels should share radii, border colors, typography, and interaction states.
6. **Worlds can have their own identity.** The application shell remains recognizable while world content may use a user-selected theme. Never hard-code every surface to the global accent.
7. **Functional before decorative.** Avoid ornamental gradients, glassmorphism, oversized icons, and needless animation.

## Visual direction

### Default palette

Use the Tailwind theme file `tailwind-theme.css` as the source of truth.

- App background: deep blue-charcoal, not pure black.
- Main surfaces: slightly lighter blue-charcoal.
- Elevated surfaces: a modestly brighter navy/slate.
- Borders: low-contrast blue-gray.
- Main text: soft near-white, not pure white.
- Secondary text: muted cool gray.
- Accent: restrained ancient/archival blue with a subtle teal bias.
- Semantic colors: muted, readable, and reserved for status or meaning.

Avoid using the accent for every button, icon, and border. Primary actions may use the accent; secondary actions should usually be neutral.

### Typography

- UI font: `Inter`, with system sans-serif fallback.
- Reading/editorial font: `Georgia` or a configured serif only where long-form prose benefits from it.
- Monospace: system monospace for IDs, technical metadata, and code.
- Use a compact hierarchy: 12px metadata, 13–14px controls and secondary UI, 14–15px default interface text, 20–24px page or document titles.
- Do not make every section heading large or bold.
- Use medium weights (500–600) for labels and headings. Reserve 700 for rare emphasis.
- Keep prose line length comfortable; do not force the compact UI scale onto long-form writing.

### Shape, spacing, and depth

- Standard control radius: 6–8px.
- Cards and panels: 8–10px.
- Dialogs and large overlays: 10–12px.
- Prefer 1px borders and flat surfaces.
- Use shadows only for overlays, menus, and dialogs; keep them soft and restrained.
- Base spacing on a 4px grid. Common gaps: 4, 8, 12, 16, 20, 24.
- Use 32–40px row heights for dense navigation; 36–40px for standard controls; larger touch targets on tablet/mobile.
- Keep panel padding consistent (12–16px compact, 20–24px spacious).

## Application shell

A typical desktop Rossete workspace should use:

- A narrow global rail for switching worlds, account access, and global destinations.
- A persistent world sidebar for folders, cards, documents, and tool navigation.
- A slim top bar for world identity, tabs, search/command access, and contextual actions.
- A central work surface that receives most of the available width.
- Optional contextual inspector/details panel on the right.

Do not force every screen into all five regions. Hide or collapse secondary panels when the active task benefits from focus.

### Navigation

- Use quiet icon-and-label navigation.
- Selected items receive a subtle surface tint and stronger text, not a glowing accent border.
- Nested folders should have clear indentation and disclosure controls.
- Keep row actions hidden until hover/focus where practical, but ensure keyboard users can reach them.
- Support pinned and recently used destinations without making the sidebar visually noisy.
- Use tooltips for icon-only controls.

### Tabs and workspace switching

- Tabs should feel like compact workspace tabs, not browser chrome.
- Active tab: brighter text and a restrained surface/underline cue.
- Inactive tabs: muted text with clear hover feedback.
- Avoid oversized pills and large colored tab backgrounds.
- Preserve clear close, add, and overflow affordances.

## Content patterns

### Cards and structured entries

- Card header: title, type marker, optional cover/media, and concise actions.
- Metadata and properties should be scannable, aligned, and visually quieter than the title.
- Use type colors sparingly as small markers, badges, or accents; do not flood entire cards with category colors.
- Content blocks should feel modular and reorderable.
- References to other Cards should be recognizable inline links with subtle accent treatment.
- Empty states should explain what belongs here and offer one clear next action.

### Documents and writing

- Give long-form writing a calmer, wider reading column than the surrounding UI.
- Keep formatting controls compact and contextual.
- Avoid excessive borders around every paragraph or block.
- Separate editor chrome from the writing canvas.
- Use the serif reading font only when it improves sustained reading; retain the UI sans-serif for controls and metadata.
- Inline Card references should be clear but not visually louder than the prose.

### Tool surfaces: maps, timelines, graphs, canvas

- The tool surface should own the visual focus.
- Keep toolbars compact and group related actions.
- Use the same neutral panel and control system as the rest of the app.
- On graph/canvas surfaces, use low-contrast grid or guide lines; emphasize selected nodes and active connections only.
- Do not add a heavy enclosing card if the tool itself already fills the workspace.
- Use semantic colors consistently for node types, timeline categories, and map layers.

### Tables and data-heavy views

- Use subtle row separators, restrained header contrast, and compact row heights.
- Keep column labels readable and allow horizontal overflow when necessary.
- Highlight selection and hover states with surface changes, not bright fills.
- Numeric and technical values may use tabular or monospace numerals.

## Components

### Buttons
- Primary: solid accent background, high-contrast text, modest radius.
- Secondary: neutral surface with a thin border.
- Ghost: transparent until hover/focus.
- Destructive: muted red treatment; do not use red for ordinary actions.
- Keep button heights consistent and labels concise.

### Inputs
- Use a slightly elevated surface, thin border, and clear focus ring.
- Placeholder text must remain distinguishable from disabled text.
- Focus should be visible and accessible without being neon.
- Validation messages sit close to the relevant field.

### Menus and popovers
- Use elevated surface, border, and restrained shadow.
- Group related commands with subtle dividers.
- Menu rows should have clear hover, focus, disabled, and destructive states.
- Avoid giant menus; use submenus or searchable pickers for long lists.

### Dialogs and drawers
- Use a clear title, concise explanation, focused content, and predictable footer actions.
- Keep destructive confirmation visually distinct.
- Prefer drawers for contextual details and dialogs for focused decisions.

### Badges and status
- Small, low-emphasis labels.
- Use semantic colors only when the state carries meaning.
- Avoid turning every Card type or metadata field into a bright pill.

## Interaction and motion

- Use short, purposeful transitions (roughly 120–180ms).
- Animate opacity, surface color, and small positional changes; avoid springy or bouncy motion.
- Reordering should feel smooth but not theatrical.
- Provide hover, focus-visible, pressed, selected, disabled, loading, and error states.
- Preserve keyboard navigation and visible focus.
- Respect `prefers-reduced-motion`.
- Do not make hover the only way to reveal an essential action.

## Responsive behavior

### Desktop
- Use the multi-panel workspace when there is room.
- Allow sidebars and inspectors to resize or collapse.
- Avoid excessive max-width constraints on tool surfaces.

### Tablet
- Preserve side-by-side work where practical.
- Increase touch targets and spacing.
- Convert secondary panels into drawers when needed.

### Mobile
- Prioritize the active document or tool.
- Use one primary navigation surface at a time.
- Move inspectors and folder trees into drawers/sheets.
- Do not simply shrink the desktop multi-column layout.

## Accessibility requirements

- Maintain WCAG AA contrast for normal text and interactive controls.
- Never communicate status using color alone.
- Use semantic HTML and correct labels.
- Provide visible keyboard focus.
- Ensure icon-only buttons have accessible names.
- Keep touch targets comfortably sized on touch devices.
- Support reduced motion and browser zoom.

## Implementation rules for AI coding agents

1. Read `tailwind-theme.css` before introducing colors, font families, radii, shadows, or spacing values.
2. Use theme tokens or semantic CSS variables. Do not scatter raw hex values through components.
3. Prefer existing shared components and variants. Do not create a new button/input/card style for every screen.
4. Build layouts from the workspace shell patterns above, adapting only where the task requires it.
5. Keep the content surface visually dominant and the application chrome quiet.
6. Use the world theme for world-owned content surfaces where appropriate; preserve readable contrast and global navigation consistency.
7. Do not add gradients, glass effects, decorative noise, or large drop shadows unless explicitly requested.
8. Do not imitate vvd's logo, exact illustrations, proprietary icons, or branded assets.
9. When a design decision is ambiguous, choose the simpler, quieter, more consistent option.
10. Before finishing, check all states: default, hover, focus, selected, disabled, empty, loading, error, and narrow viewport.

## Tailwind usage

The companion `tailwind-theme.css` targets Tailwind CSS v4 and defines:
- `@theme` design tokens for colors, fonts, radii, shadows, and spacing.
- Semantic CSS variables for dark and light application modes.
- Shared component-level variables for surfaces, borders, text, and focus.
- A world-theme override layer that can be populated per Rossete World.

For Tailwind CSS v3, port the token values into `theme.extend` in `tailwind.config.js`; do not maintain two independent sources of truth.
