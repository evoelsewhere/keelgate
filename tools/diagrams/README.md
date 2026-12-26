# Architecture diagram pipeline

Each architecture diagram is a self-contained diagram-design
page, `docs/diagrams/<name>.html`, with one inline `<svg>`. That page is the source
of truth. `make diagrams` exports its `<svg>` to a committed sibling `<name>.svg`,
which the docs embed.

## Editing

Edit `docs/diagrams/<name>.html` in place (or redraw it with the diagram-design
skill), then export:

```bash
make diagrams
```

The skin is Evo's achromatic palette with one blue accent: paper `#FAFAFA`, ink
`#171717`, muted `#4D4D4D`, soft `#666666`, accent `#0072F5`, link `#067A6E`.
Names are Geist, sublabels and arrow labels Geist Mono, the page title Instrument
Serif. Keep to the skill's rules: 4px grid, orthogonal connectors with r=8 corners,
labels on opaque masks, at most two focal nodes.

## How it works

- `make diagrams` (`export.mjs`) takes the `<svg>` of each page, outlines every
  `<text>` with Geist (`outline.mjs`), and stamps the page sha256 into the SVG. The
  outlines make the SVG render the same on GitHub with no font installed. Geist has
  no arrow glyph, so `outline.mjs` draws `→` itself. No browser and no network are
  needed.
- `make check` runs `check.mjs`: a pure sha compare that fails when an SVG is
  missing or stale.
- `preview.mjs` renders a page or an SVG to a PNG at natural size for visual review
  while drafting. It is a review aid, not part of `make check`.

  ```bash
  node tools/diagrams/preview.mjs docs/diagrams/<name>.html out.png
  ```

## The diagrams of the READMEs

`readme.mjs` draws "How it works", the factory, the platforms and the harnesses, in the light and the dark theme. Edit
it and run `node tools/diagrams/readme.mjs`; do not edit the SVGs.

## Setup (once)

```bash
cd tools/diagrams && npm install && npm exec playwright install chromium
```

Chromium is only needed for `preview.mjs`.
