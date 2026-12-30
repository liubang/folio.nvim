# folio.nvim

A high-performance, browser-level Markdown live preview plugin for Neovim.

Powered by a **Go sidecar** that parses Markdown and pushes rendered HTML to your
browser over WebSocket. The Lua plugin stays lean — no regex, no parsing, no
CPU-heavy work on the Neovim main thread. Styling uses a quiet
**Editorial Paper** design system (warm paper & charcoal ink, booktabs tables,
and manual or system light/dark mode).

## Features

- **Editorial Paper design system** — warm uncoated-paper light mode & warm
  charcoal dark mode (with System / Light / Dark switcher), clear book-style
  heading hierarchy, booktabs three-line tables, borderless code blocks,
  `==highlight==` marks, footnotes, and left-ruled callouts
- **Table of Contents (TOC) sidebar** — auto-generated from document headings
  with GitHub-style slug anchors, active-section tracking, and smooth navigation
- **Footnotes** — PHP Markdown Extra footnotes (`[^1]` / `[^1]: ...`) with
  backlinks and scroll-sync support
- **Syntax highlighting** — code blocks highlighted with
  [highlight.js](https://highlightjs.org/) (light + dark themes)
- **Math support** — inline (`$...$`, `\(...\)`) and display (`$$...$$`,
  `\[...\]`) math via [KaTeX](https://katex.org/), with server-side passthrough
  so Goldmark never mangles underscores or backslashes inside formulas
- **Diagram support** — [Mermaid](https://mermaid.js.org/) diagrams rendered
  client-side with a paper-matched pigment theme that live-re-renders on theme
  switches
- **Admonitions** — GitHub-flavored `> [!NOTE]`, `> [!TIP]`, `> [!WARNING]`,
  `> [!IMPORTANT]`, `> [!CAUTION]` callouts with unified stroke icons
- **Image lightbox** — click images to view full-size in an overlay
- **Code copy buttons** — hover over any code block to copy its contents
- **Scroll sync** — cursor movement in Neovim highlights and smoothly tracks
  the browser preview via `data-source-line` anchor interpolation (including
  individual list items, table rows, math blocks, and Mermaid diagrams)
- **Dynamic tab titles** — browser tab title reflects the active filename
  (`README.md — folio`) so multiple preview tabs stay easy to distinguish
- **Live reload & external file sync** — buffer changes are pushed instantly
  (debounced) while preserving expanded `<details>` states; external edits on
  disk (including atomic save-and-rename) are watched via libuv `fs_event`,
  automatically reloading unmodified buffers in Neovim and re-rendering the
  browser preview
- **Multi-buffer** — each Neovim buffer gets its own browser tab, cleaned up
  automatically on `:FolioClose`, `:bd`, or Neovim exit
- **Off-main-thread** — Markdown parsing and HTML generation run in a Go
  sidecar process; Neovim stays responsive
- **Self-contained & offline** — the frontend (HTML, CSS, highlight.js, KaTeX +
  fonts, Mermaid, DOMPurify) is embedded into the Go binary via `go:embed`; no
  CDN dependency, works fully offline
- **Hardened local server** — untrusted HTML is sanitized with
  [DOMPurify](https://github.com/cure53/DOMPurify), WebSocket origins are
  checked against the exact localhost port, and local asset serving is confined
  to the Markdown file's directory via `os.OpenRoot`
- **Graceful shutdown** — the Go process exits cleanly when Neovim closes stdin
  or detaches the last buffer; no zombie processes

## Requirements

- Neovim ≥ 0.10
- Go ≥ 1.26 (only for compiling the backend; pre-built binaries are attached to
  GitHub releases)
- A modern browser (Chrome, Firefox, Safari, Edge)

## Installation

### lazy.nvim

```lua
{
  "liubang/folio.nvim",
  cmd = { "FolioPreview", "FolioClose", "FolioCloseAll" },
  build = "make build",
  config = function()
    require("folio").setup({
      -- port = 0,           -- TCP port (0 = auto-assign)
      -- debounce_ms = 150,  -- content sync debounce in ms
      -- auto_start = false, -- auto-open preview for markdown buffers
      -- watch_file = true,  -- auto-reload buffer & preview on external edits
      -- filetypes = { "markdown" },
    })
  end,
  keys = {
    { "<Leader>mp", "<Cmd>FolioPreview<CR>", desc = "Markdown Preview" },
  },
}
```

## Commands

| Command          | Description                                |
| ---------------- | ------------------------------------------ |
| `:FolioPreview`  | Open the Markdown preview in a browser tab |
| `:FolioClose`    | Close the preview for the current buffer   |
| `:FolioCloseAll` | Close all Markdown previews                |

## API

```lua
-- Programmatic control
require("folio").open()       -- start preview for current buffer
require("folio").close()      -- stop preview for current buffer
require("folio").close_all()  -- stop preview for all buffers
require("folio").is_open()    -- returns true if preview is active
```

## Configuration

```lua
require("folio").setup({
  -- TCP port for the Go sidecar.  0 = auto-assign from the OS.
  port = 0,

  -- Debounce interval (milliseconds) for content synchronization.
  -- Lower values make preview updates more responsive but increase CPU usage.
  debounce_ms = 150,

  -- Path to the compiled Go binary.
  -- Defaults to <plugin-dir>/build/folio (or folio.exe on Windows).
  binary = nil,

  -- Automatically open the preview when entering a markdown buffer.
  auto_start = false,

  -- Watch the markdown file on disk via libuv fs_event and automatically reload
  -- unmodified buffers (and re-render the browser preview) on external edits.
  watch_file = true,

  -- Filetypes that folio treats as markdown.
  filetypes = { "markdown" },
})
```

## How It Works

```
┌──────────────┐   stdin (JSON)   ┌──────────────────┐   WebSocket   ┌───────────────┐
│  Neovim Lua  │ ───────────────> │   Go Sidecar     │ ────────────> │   Browser     │
│  (events)    │                  │  (goldmark + ws) │               │  (HTML + JS)  │
└──────────────┘                  └──────────────────┘               └───────────────┘
```

1. The Lua plugin listens to buffer changes (`nvim_buf_attach`), buffer
   deletions (`BufDelete` / `BufWipeout`), and cursor movements
   (`CursorMoved` / `CursorMovedI`).
2. Events are serialized as JSON and written to the Go sidecar's stdin.
3. The Go sidecar parses Markdown with a custom
   [Goldmark](https://github.com/yuin/goldmark) renderer that injects
   `data-source-line` attributes into block elements (headings, paragraphs,
   code blocks, list items, table rows, footnotes, and math blocks) and protects
   LaTeX math from Markdown inline parsing.
4. Rendered HTML is broadcast asynchronously to connected browsers over
   WebSocket.
5. The browser's JavaScript sanitizes the HTML with DOMPurify, renders Mermaid
   diagrams, syntax highlights code, renders KaTeX math, builds the TOC, and
   tracks cursor movement via anchor interpolation.

## Development

```bash
# Clone and enter the repo
git clone https://github.com/liubang/folio.nvim.git
cd folio.nvim

# Build the Go backend
make build

# Start the sidecar manually (useful for debugging)
make run

# Cross-compile for all platforms
make build-all

# Run tests with race detector
make test-race
```

For local development with Neovim, point lazy.nvim at your checkout:

```lua
{ "liubang/folio.nvim", dir = "~/workspace/liubang/folio.nvim" }
```

## License

Apache 2.0 — see [LICENSE](./LICENSE).
