# Design — T3 Software Factory

A locked Hallmark multi-page enterprise design system for the **T3 Software Factory** web control plane (`web/`). Every view, shell component, and future route reads this file before emitting code. Do not regenerate per page — extend or amend this file when the system needs to grow.

---

## Genre
`modern-minimal` — enterprise Cobalt instrument-panel register. Disciplined monochrome cool-slate paper hierarchy, ruler-sharp 1px hairlines, tight 6px–8px radii, zero ornament, and a single calibrated Cobalt signal accent.

## Macrostructure family
- **App pages (`web/src/views/*.tsx`)**: `Workbench` — fixed 248px desktop navigation rail (slide-over drawer on `< 768px`), sticky 56px utility header bar with `⌘K` command jump, crisp single-column section headers, tabular ledger KPI strips, dense operational tables, and a 680px slide-over inspector drawer.
- **Variation knobs across views**:
  - *Shop Floor*: 5-column KPI ledger strip + inline Quick Dispatch workbench + asymmetric 2-column live operations split (jobs/threads primary, schedules/audit rail secondary).
  - *Jobs & Threads*: Segmented view switch + filter toolbar + multi-repo sweep panel + full-width tabular data grid.
  - *Schedules*: Header action + collapsible schedule builder + full-width tabular schedule matrix.
  - *Blueprints*: Master-detail split (`290px` list + stage execution pipeline detail & inline runner).
  - *Repos & Fleet*: Repository registry table + 2-column linked environments & durable workflows grid + provider/model capability matrix.
  - *Connect & API*: Connection status & OAuth configuration card + 2-column agent integration code blocks + scoped API key ledger.

---

## Theme

Anchored at cool-slate hue **`255`** across both themes. Zero pure `#000000` or `#ffffff`. Every foreground/background pair is verified ≥ 5.0:1 WCAG contrast (exceeding the 4.5:1 body floor) and ≥ 3:1 UI/focus boundary contrast in both Light and Dark themes.

### Light theme (`:root`)
- `--color-paper` / `--bg-ground`: `oklch(0.978 0.003 255)` — cool alabaster workspace canvas
- `--color-paper-2` / `--bg-surface`: `oklch(0.998 0.001 255)` — crisp elevated card surface
- `--color-paper-3` / `--bg-subtle`: `oklch(0.955 0.005 255)` — subtle inset, table headers, segmented tracks
- `--bg-inset`: `oklch(0.935 0.006 255)` — recessed code & telemetry wells
- `--bg-hover`: `oklch(0.942 0.006 255)` — pointer hover surface shift
- `--color-rule` / `--border-hairline`: `oklch(0.885 0.008 255)` — sharp cool-slate 1px hairlines
- `--color-rule-2` / `--border-strong`: `oklch(0.735 0.012 255)` — interactive control borders
- `--color-ink` / `--ink-primary`: `oklch(0.185 0.015 255)` — primary operational ink (~17.5:1 on paper)
- `--color-ink-2` / `--ink-secondary`: `oklch(0.39 0.014 255)` — secondary labels (~9.0:1 on paper)
- `--color-neutral`: `oklch(0.44 0.013 255)` — mid-register supporting ink
- `--color-muted` / `--ink-muted`: `oklch(0.495 0.012 255)` — tertiary metadata (~5.4:1 on subtle)
- `--color-accent` / `--accent`: `oklch(0.51 0.175 258)` — enterprise Cobalt signal (≤ 5% viewport area)
- `--accent-hover`: `oklch(0.45 0.178 258)`
- `--accent-tint`: `oklch(0.948 0.024 255)`
- `--accent-border`: `oklch(0.82 0.065 258)`
- `--color-accent-ink` / `--accent-ink`: `oklch(0.99 0.002 255)` — verified 5.72:1 on `--accent`
- `--color-focus`: `oklch(0.51 0.175 258)` — 2px instant keyboard focus ring
- Semantic signals (all ≥ 5.9:1 on their tinted `-bg` surfaces):
  - Emerald OK: `--signal-ok: oklch(0.44 0.135 154)`, `--signal-ok-bg: oklch(0.952 0.026 154)`, `--signal-ok-border: oklch(0.835 0.068 154)`
  - Amber Warn: `--signal-warn: oklch(0.48 0.135 66)`, `--signal-warn-bg: oklch(0.962 0.032 82)`, `--signal-warn-border: oklch(0.84 0.085 78)`
  - Crimson Err: `--signal-err: oklch(0.49 0.19 25)`, `--signal-err-bg: oklch(0.958 0.028 24)`, `--signal-err-border: oklch(0.84 0.08 24)`
  - Cobalt Info: `--signal-info: oklch(0.47 0.145 252)`, `--signal-info-bg: oklch(0.95 0.024 252)`, `--signal-info-border: oklch(0.83 0.065 252)`

### Dark theme (`[data-theme='dark']`)
- `--color-paper` / `--bg-ground`: `oklch(0.135 0.01 255)` — deep slate-obsidian ground
- `--color-paper-2` / `--bg-surface`: `oklch(0.172 0.011 255)` — elevated card surface (+3.7% lightness)
- `--color-paper-3` / `--bg-subtle`: `oklch(0.21 0.012 255)` — subtle tracks & table headers
- `--bg-inset`: `oklch(0.115 0.009 255)` — recessed code wells
- `--bg-hover`: `oklch(0.235 0.013 255)` — pointer hover lift
- `--color-rule` / `--border-hairline`: `oklch(0.275 0.014 255)` — crisp dark hairlines
- `--color-rule-2` / `--border-strong`: `oklch(0.38 0.016 255)` — interactive borders
- `--color-ink` / `--ink-primary`: `oklch(0.945 0.005 255)` (~17.0:1 on ground)
- `--color-ink-2` / `--ink-secondary`: `oklch(0.765 0.01 255)` (~9.0:1 on surface)
- `--color-neutral`: `oklch(0.70 0.011 255)`
- `--color-muted` / `--ink-muted`: `oklch(0.645 0.011 255)` (~5.4:1 on subtle)
- `--color-accent` / `--accent`: `oklch(0.68 0.155 252)` — lifted dark-mode Cobalt
- `--accent-hover`: `oklch(0.735 0.145 252)`
- `--accent-tint`: `oklch(0.235 0.042 255)`
- `--accent-border`: `oklch(0.38 0.095 254)`
- `--color-accent-ink` / `--accent-ink`: `oklch(0.135 0.012 255)` — verified 6.95:1 on dark `--accent`
- `--color-focus`: `oklch(0.74 0.155 252)`
- Semantic signals (all ≥ 6.5:1 on their tinted `-bg` surfaces):
  - Emerald OK: `--signal-ok: oklch(0.74 0.145 154)`, `--signal-ok-bg: oklch(0.225 0.042 154)`, `--signal-ok-border: oklch(0.36 0.085 154)`
  - Amber Warn: `--signal-warn: oklch(0.80 0.14 78)`, `--signal-warn-bg: oklch(0.24 0.042 74)`, `--signal-warn-border: oklch(0.39 0.085 74)`
  - Crimson Err: `--signal-err: oklch(0.73 0.17 25)`, `--signal-err-bg: oklch(0.235 0.048 25)`, `--signal-err-border: oklch(0.39 0.095 25)`
  - Cobalt Info: `--signal-info: oklch(0.74 0.13 250)`, `--signal-info-bg: oklch(0.225 0.04 252)`, `--signal-info-border: oklch(0.37 0.082 252)`

---

## Typography

Strict **2+1 font discipline** (zero banned defaults, zero italic headers):
- **Display** (`--font-display`): `"Space Grotesk", "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif` — weights `500`, `600`, `700`, `font-style: normal` exclusively.
- **Body** (`--font-body` / `--font-sans`): `"IBM Plex Sans", ui-sans-serif, -apple-system, BlinkMacSystemFont, sans-serif` — weights `400`, `500`, `600`, `700`.
- **Mono / Outlier** (`--font-outlier` / `--font-mono`): `"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace` — weights `400`, `500`, `600`, paired with `font-variant-numeric: tabular-nums` for job IDs, cron expressions, git branches, latencies, counts, code snippets, and keycaps.
- **Display tracking**: `-0.025em`
- **Label tracking**: `0.06em` (micro table headers & rail section labels only — never eyebrows above headings)
- **Type scale anchor**: Major-third (`1.25`) modular scale anchored on `1rem` (`16px`), with operational UI tokens (`--text-xs: 0.75rem`, `--text-sm: 0.875rem`, `--text-base: 1rem`, `--text-md: 1.125rem`, `--text-lg: 1.375rem`, `--text-xl: 1.75rem`, `--text-2xl: 2.25rem`, `--text-display: clamp(1.5rem, 2.2vw + 0.5rem, 2.25rem)`).

---

## Spacing
4-point named scale defined in `tokens.css` and `web/src/styles.css` (`--space-3xs: 0.25rem` through `--space-3xl: 7rem`). Named z-index layers: `--z-base: 0`, `--z-sticky: 20`, `--z-dropdown: 30`, `--z-drawer: 40`, `--z-modal: 50`, `--z-toast: 60`.

---

## Motion
- **Easings**:
  - `--ease-out: cubic-bezier(0.16, 1, 0.3, 1)` (entrances, hover lifts, drawer open)
  - `--ease-in: cubic-bezier(0.7, 0, 0.84, 0)` (exits)
  - `--ease-in-out: cubic-bezier(0.65, 0, 0.35, 1)` (symmetrical toggles)
- **Durations**: `--dur-micro: 100ms`, `--dur-short: 180ms`, `--dur-medium: 260ms`, `--dur-long: 380ms`.
- **Reveal pattern**: `none` — the enterprise workbench renders composed and immediately actionable without scroll-triggered fade-ups.
- **Reduced-motion fallback**: `@media (prefers-reduced-motion: reduce)` collapses transitions to ≤ 100ms opacity-only and halts continuous pulse/spin loops.
- **Banned**: `transition-all`, `hover:scale-105`, bouncy overshoot curves, and animated focus rings.

---

## Microinteractions stance
- **Silent success**: Visible state updates (dispatched job, toggled schedule, saved settings) do not emit celebratory toasts.
- **Instant focus rings**: `:focus-visible` outlines appear in `0ms` with ≥ 3:1 contrast against both element and surface.
- **Zero layout shift**: All buttons, inputs, and selects maintain constant `1px` border width across all 8 states; focus uses an independent `outline` slot.
- **Copy-to-clipboard**: Inline label/icon swap (`Copy` → `Copied`) for 2s; no toast.
- **Command palette (`⌘K`)**: Opens instantaneously, keeps search input focused, arrow keys move selection, Enter executes, Escape closes.
- **Minimum spinner visibility**: Manual refresh / sync indicators maintain a minimum `350ms` spin window so fast responses never flash.

---

## CTA voice
- **Primary CTA (`.btn-primary`)**: Cobalt fill (`var(--accent)`), crisp `var(--accent-ink)` label, `6px` radius, `36px` desktop height (`44px` on coarse touch pointers), `white-space: nowrap`, imperative verb copy (*Dispatch*, *New Schedule*, *New Blueprint*, *Connect T3 Code*).
- **Secondary CTA (`.btn-secondary`)**: Elevated surface (`var(--bg-surface)`), `1px` hairline border (`var(--border-hairline)`), subtle background shift on `@media (hover: hover)`.
- **Ghost CTA (`.btn-ghost`)**: Transparent resting fill for toolbar utilities and inline icon triggers.
- **Danger CTA (`.btn-danger`)**: Tinted crimson fill (`var(--signal-err-bg)`), crimson hairline (`var(--signal-err-border)`), crimson ink (`var(--signal-err)`).

---

## Reusable CSS Primitives (`web/src/styles.css`)
Views MUST compose these locked primitives instead of inventing ad-hoc colors or borders:
- Surfaces: `.surface`, `.surface-elevated`, `.surface-subtle`
- Controls (8-state): `.btn-primary`, `.btn-secondary`, `.btn-ghost`, `.btn-danger`, `.btn-icon`, `.input-field`, `.select-field`
- Data & Layout: `.kpi-grid`, `.kpi-card`, `.data-table-wrap`, `.data-table`, `.section-header`, `.segmented-control`, `.segmented-control__item`, `.code-block`, `.badge-mono`, `.kbd-chip`, `.alert-banner` (`--info`, `--warn`, `--error`, `--ok`), `.empty-state`
- Typography helpers: `.font-display`, `.font-mono-tabular`, `.tabular-nums`

---

## Per-page allowances
- App pages MUST NOT use marketing enrichment (no hero illustrations, no decorative blobs, no fake browser/terminal window chrome).
- Data tables, live status badges, and inspector logs carry visual density cleanly through typographic hierarchy and 1px hairlines.

## What pages MUST share
- The geometric `T3` brand mark + `Space Grotesk` wordmark and `IBM Plex Mono` telemetry voice.
- The cool-slate neutral hierarchy and single Cobalt accent (≤ 5% per viewport).
- The 2+1 typography stack (`Space Grotesk` + `IBM Plex Sans` + `IBM Plex Mono`) with zero italic headings.
- The 8-state control voice (`.btn-*`, `.input-field`, `.select-field`, `.segmented-control`).
- Single-column `.section-header` rhythm (zero eyebrows, zero hanging left-column tags).

## What pages MAY differ on
- Internal workspace composition within the `Workbench` shell (KPI ledger + split floor, full-width filterable table, master-detail pipeline view, configuration & snippet cards).

---

## Exports

Drop-in formats for re-using this design system across toolchains.

### tokens.css
```css
:root {
  /* Hallmark core palette — Light (Cool Alabaster + Enterprise Cobalt) */
  --color-paper:      oklch(0.978 0.003 255);
  --color-paper-2:    oklch(0.998 0.001 255);
  --color-paper-3:    oklch(0.955 0.005 255);
  --color-rule:       oklch(0.885 0.008 255);
  --color-rule-2:     oklch(0.735 0.012 255);
  --color-muted:      oklch(0.495 0.012 255);
  --color-neutral:    oklch(0.44 0.013 255);
  --color-ink-2:      oklch(0.39 0.014 255);
  --color-ink:        oklch(0.185 0.015 255);
  --color-accent:     oklch(0.51 0.175 258);
  --color-accent-ink: oklch(0.99 0.002 255);
  --color-focus:      oklch(0.51 0.175 258);

  /* Extended surface & semantic signals */
  --bg-inset:           oklch(0.935 0.006 255);
  --bg-hover:           oklch(0.942 0.006 255);
  --accent-hover:       oklch(0.45 0.178 258);
  --accent-tint:        oklch(0.948 0.024 255);
  --accent-border:      oklch(0.82 0.065 258);
  --signal-ok:          oklch(0.44 0.135 154);
  --signal-ok-bg:       oklch(0.952 0.026 154);
  --signal-ok-border:   oklch(0.835 0.068 154);
  --signal-warn:        oklch(0.48 0.135 66);
  --signal-warn-bg:     oklch(0.962 0.032 82);
  --signal-warn-border: oklch(0.84 0.085 78);
  --signal-err:         oklch(0.49 0.19 25);
  --signal-err-bg:      oklch(0.958 0.028 24);
  --signal-err-border:  oklch(0.84 0.08 24);
  --signal-info:        oklch(0.47 0.145 252);
  --signal-info-bg:     oklch(0.95 0.024 252);
  --signal-info-border: oklch(0.83 0.065 252);

  /* Typography (2+1 discipline) */
  --font-display: "Space Grotesk", "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif;
  --font-body:    "IBM Plex Sans", ui-sans-serif, -apple-system, BlinkMacSystemFont, sans-serif;
  --font-outlier: "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace;

  --display-weight:   600;
  --display-style:    normal;
  --tracking-display: -0.025em;
  --tracking-label:   0.06em;

  /* Modular type scale (1.25 ratio + UI steps) */
  --text-xs:      0.75rem;
  --text-sm:      0.875rem;
  --text-base:    1rem;
  --text-md:      1.125rem;
  --text-lg:      1.375rem;
  --text-xl:      1.75rem;
  --text-2xl:     2.25rem;
  --text-display: clamp(1.5rem, 2.2vw + 0.5rem, 2.25rem);

  /* 4-point spacing scale */
  --space-3xs: 0.25rem;
  --space-2xs: 0.5rem;
  --space-xs:  0.75rem;
  --space-sm:  1rem;
  --space-md:  1.5rem;
  --space-lg:  2rem;
  --space-xl:  3rem;
  --space-2xl: 4.5rem;
  --space-3xl: 7rem;

  /* Geometry & elevation */
  --rule-hair:    1px;
  --rule-fine:    2px;
  --radius-sm:    4px;
  --radius-input: 6px;
  --radius-card:  8px;
  --radius-pill:  999px;
  --shadow-card:  0 1px 2px oklch(0.185 0.015 255 / 0.05), 0 1px 1px oklch(0.185 0.015 255 / 0.03);
  --shadow-float: 0 12px 32px oklch(0.185 0.015 255 / 0.14), 0 2px 6px oklch(0.185 0.015 255 / 0.06);

  /* Motion */
  --ease-out:    cubic-bezier(0.16, 1, 0.3, 1);
  --ease-in:     cubic-bezier(0.7, 0, 0.84, 0);
  --ease-in-out: cubic-bezier(0.65, 0, 0.35, 1);
  --dur-micro:   100ms;
  --dur-short:   180ms;
  --dur-medium:  260ms;
  --dur-long:    380ms;

  /* Z-index layers */
  --z-base:     0;
  --z-sticky:   20;
  --z-dropdown: 30;
  --z-drawer:   40;
  --z-modal:    50;
  --z-toast:    60;
}

[data-theme='dark'] {
  --color-paper:      oklch(0.135 0.01 255);
  --color-paper-2:    oklch(0.172 0.011 255);
  --color-paper-3:    oklch(0.21 0.012 255);
  --color-rule:       oklch(0.275 0.014 255);
  --color-rule-2:     oklch(0.38 0.016 255);
  --color-muted:      oklch(0.645 0.011 255);
  --color-neutral:    oklch(0.70 0.011 255);
  --color-ink-2:      oklch(0.765 0.01 255);
  --color-ink:        oklch(0.945 0.005 255);
  --color-accent:     oklch(0.68 0.155 252);
  --color-accent-ink: oklch(0.135 0.012 255);
  --color-focus:      oklch(0.74 0.155 252);

  --bg-inset:           oklch(0.115 0.009 255);
  --bg-hover:           oklch(0.235 0.013 255);
  --accent-hover:       oklch(0.735 0.145 252);
  --accent-tint:        oklch(0.235 0.042 255);
  --accent-border:      oklch(0.38 0.095 254);
  --signal-ok:          oklch(0.74 0.145 154);
  --signal-ok-bg:       oklch(0.225 0.042 154);
  --signal-ok-border:   oklch(0.36 0.085 154);
  --signal-warn:        oklch(0.80 0.14 78);
  --signal-warn-bg:     oklch(0.24 0.042 74);
  --signal-warn-border: oklch(0.39 0.085 74);
  --signal-err:         oklch(0.73 0.17 25);
  --signal-err-bg:      oklch(0.235 0.048 25);
  --signal-err-border:  oklch(0.39 0.095 25);
  --signal-info:        oklch(0.74 0.13 250);
  --signal-info-bg:     oklch(0.225 0.04 252);
  --signal-info-border: oklch(0.37 0.082 252);

  --shadow-card:  0 1px 2px oklch(0.06 0.008 255 / 0.35);
  --shadow-float: 0 16px 40px oklch(0.05 0.008 255 / 0.55), 0 2px 8px oklch(0.05 0.008 255 / 0.35);
}
```

### Tailwind v4 `@theme`
```css
@theme {
  --color-paper:      oklch(0.978 0.003 255);
  --color-paper-2:    oklch(0.998 0.001 255);
  --color-paper-3:    oklch(0.955 0.005 255);
  --color-rule:       oklch(0.885 0.008 255);
  --color-rule-2:     oklch(0.735 0.012 255);
  --color-muted:      oklch(0.495 0.012 255);
  --color-neutral:    oklch(0.44 0.013 255);
  --color-ink-2:      oklch(0.39 0.014 255);
  --color-ink:        oklch(0.185 0.015 255);
  --color-accent:     oklch(0.51 0.175 258);
  --color-accent-ink: oklch(0.99 0.002 255);
  --color-focus:      oklch(0.51 0.175 258);

  --font-display: "Space Grotesk", "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif;
  --font-body:    "IBM Plex Sans", ui-sans-serif, -apple-system, BlinkMacSystemFont, sans-serif;
  --font-outlier: "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace;

  --spacing-3xs: 0.25rem;
  --spacing-2xs: 0.5rem;
  --spacing-xs:  0.75rem;
  --spacing-sm:  1rem;
  --spacing-md:  1.5rem;
  --spacing-lg:  2rem;
  --spacing-xl:  3rem;
  --spacing-2xl: 4.5rem;
  --spacing-3xl: 7rem;

  --text-xs:   0.75rem;
  --text-sm:   0.875rem;
  --text-base: 1rem;
  --text-md:   1.125rem;
  --text-lg:   1.375rem;
  --text-xl:   1.75rem;
  --text-2xl:  2.25rem;

  --radius-sm:    4px;
  --radius-input: 6px;
  --radius-card:  8px;
  --radius-pill:  999px;

  --ease-out:    cubic-bezier(0.16, 1, 0.3, 1);
  --ease-in:     cubic-bezier(0.7, 0, 0.84, 0);
  --ease-in-out: cubic-bezier(0.65, 0, 0.35, 1);
}
```

### DTCG `tokens.json`
```json
{
  "$schema": "https://design-tokens.github.io/community-group/format/",
  "color": {
    "paper":      { "$value": "oklch(0.978 0.003 255)", "$type": "color" },
    "paper-2":    { "$value": "oklch(0.998 0.001 255)", "$type": "color" },
    "paper-3":    { "$value": "oklch(0.955 0.005 255)", "$type": "color" },
    "rule":       { "$value": "oklch(0.885 0.008 255)", "$type": "color" },
    "rule-2":     { "$value": "oklch(0.735 0.012 255)", "$type": "color" },
    "muted":      { "$value": "oklch(0.495 0.012 255)", "$type": "color" },
    "neutral":    { "$value": "oklch(0.44 0.013 255)",  "$type": "color" },
    "ink-2":      { "$value": "oklch(0.39 0.014 255)",  "$type": "color" },
    "ink":        { "$value": "oklch(0.185 0.015 255)", "$type": "color" },
    "accent":     { "$value": "oklch(0.51 0.175 258)",  "$type": "color" },
    "accent-ink": { "$value": "oklch(0.99 0.002 255)",  "$type": "color" },
    "focus":      { "$value": "oklch(0.51 0.175 258)",  "$type": "color" },
    "signal": {
      "ok":   { "$value": "oklch(0.44 0.135 154)", "$type": "color" },
      "warn": { "$value": "oklch(0.48 0.135 66)",  "$type": "color" },
      "err":  { "$value": "oklch(0.49 0.19 25)",   "$type": "color" },
      "info": { "$value": "oklch(0.47 0.145 252)", "$type": "color" }
    }
  },
  "font": {
    "display": { "$value": "Space Grotesk, IBM Plex Sans, ui-sans-serif, system-ui, sans-serif", "$type": "fontFamily" },
    "body":    { "$value": "IBM Plex Sans, ui-sans-serif, -apple-system, BlinkMacSystemFont, sans-serif", "$type": "fontFamily" },
    "outlier": { "$value": "IBM Plex Mono, ui-monospace, SFMono-Regular, Menlo, monospace", "$type": "fontFamily" }
  },
  "size": {
    "text-xs":   { "$value": "0.75rem",  "$type": "dimension" },
    "text-sm":   { "$value": "0.875rem", "$type": "dimension" },
    "text-base": { "$value": "1rem",     "$type": "dimension" },
    "text-md":   { "$value": "1.125rem", "$type": "dimension" },
    "text-lg":   { "$value": "1.375rem", "$type": "dimension" },
    "text-xl":   { "$value": "1.75rem",  "$type": "dimension" },
    "text-2xl":  { "$value": "2.25rem",  "$type": "dimension" }
  },
  "space": {
    "3xs": { "$value": "0.25rem", "$type": "dimension" },
    "2xs": { "$value": "0.5rem",  "$type": "dimension" },
    "xs":  { "$value": "0.75rem", "$type": "dimension" },
    "sm":  { "$value": "1rem",    "$type": "dimension" },
    "md":  { "$value": "1.5rem",  "$type": "dimension" },
    "lg":  { "$value": "2rem",    "$type": "dimension" },
    "xl":  { "$value": "3rem",    "$type": "dimension" },
    "2xl": { "$value": "4.5rem",  "$type": "dimension" },
    "3xl": { "$value": "7rem",    "$type": "dimension" }
  },
  "radius": {
    "sm":    { "$value": "4px",   "$type": "dimension" },
    "input": { "$value": "6px",   "$type": "dimension" },
    "card":  { "$value": "8px",   "$type": "dimension" },
    "pill":  { "$value": "999px", "$type": "dimension" }
  },
  "duration": {
    "micro":  { "$value": "100ms", "$type": "duration" },
    "short":  { "$value": "180ms", "$type": "duration" },
    "medium": { "$value": "260ms", "$type": "duration" },
    "long":   { "$value": "380ms", "$type": "duration" }
  }
}
```

### shadcn/ui CSS variables
```css
:root {
  --background:             97.8% 0.003 255;  /* paper */
  --foreground:             18.5% 0.015 255;  /* ink */
  --card:                   99.8% 0.001 255;  /* paper-2 */
  --card-foreground:        18.5% 0.015 255;  /* ink */
  --popover:                99.8% 0.001 255;  /* paper-2 */
  --popover-foreground:     18.5% 0.015 255;  /* ink */
  --primary:                51%   0.175 258;  /* accent */
  --primary-foreground:     99%   0.002 255;  /* accent-ink */
  --secondary:              95.5% 0.005 255;  /* paper-3 */
  --secondary-foreground:   39%   0.014 255;  /* ink-2 */
  --muted:                  95.5% 0.005 255;  /* paper-3 */
  --muted-foreground:       49.5% 0.012 255;  /* muted */
  --accent:                 94.8% 0.024 255;  /* accent-tint */
  --accent-foreground:      51%   0.175 258;  /* accent */
  --destructive:            49%   0.19  25;   /* signal-err */
  --destructive-foreground: 99%   0.002 255;  /* accent-ink */
  --border:                 88.5% 0.008 255;  /* rule */
  --input:                  73.5% 0.012 255;  /* rule-2 */
  --ring:                   51%   0.175 258;  /* focus */
  --radius:                 8px;
}

.dark,
[data-theme='dark'] {
  --background:             13.5% 0.01  255;  /* paper */
  --foreground:             94.5% 0.005 255;  /* ink */
  --card:                   17.2% 0.011 255;  /* paper-2 */
  --card-foreground:        94.5% 0.005 255;  /* ink */
  --popover:                17.2% 0.011 255;  /* paper-2 */
  --popover-foreground:     94.5% 0.005 255;  /* ink */
  --primary:                68%   0.155 252;  /* accent */
  --primary-foreground:     13.5% 0.012 255;  /* accent-ink */
  --secondary:              21%   0.012 255;  /* paper-3 */
  --secondary-foreground:   76.5% 0.01  255;  /* ink-2 */
  --muted:                  21%   0.012 255;  /* paper-3 */
  --muted-foreground:       64.5% 0.011 255;  /* muted */
  --accent:                 23.5% 0.042 255;  /* accent-tint */
  --accent-foreground:      68%   0.155 252;  /* accent */
  --destructive:            73%   0.17  25;   /* signal-err */
  --destructive-foreground: 13.5% 0.012 255;  /* accent-ink */
  --border:                 27.5% 0.014 255;  /* rule */
  --input:                  38%   0.016 255;  /* rule-2 */
  --ring:                   74%   0.155 252;  /* focus */
  --radius:                 8px;
}
```
