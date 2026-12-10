# modern-web-client Specification

## Purpose

TBD - created by archiving change monochrome-liquid-glass-web. Update Purpose after archive.

## Requirements

### Requirement: Modern Monochrome Liquid Glass Web Client with Smooth Motion
The standalone `web/` application SHALL implement Carrel's Noise-encrypted multi-device remote client using React, TypeScript, Tailwind CSS, Framer Motion, and Vaul with pure neutral monochrome styling, Apple Liquid Glass floating chrome, and spring-animated transitions.

#### Scenario: Mobile and desktop responsive workbench with in-place device switching
- **WHEN** a user opens the hosted `web/` app on mobile (`< 768px`) or desktop browser (`>= 768px`)
- **THEN** mobile renders a single-column view with a Liquid Glass top device capsule, Vaul Bottom Sheet device switcher, and floating bottom tab bar, while desktop browser renders a 3-pane workbench (Sidebar, Chat/Terminal, Read-only Remote Inspector)
- **AND** switching paired desktops happens in place over Noise-encrypted WebSockets without reloading the hosted origin.

#### Scenario: Remote read-only inspector and Cloudflare Pages deployment
- **WHEN** connected to a desktop host advertising `files/1` and `git/1`
- **THEN** the web client allows browsing remote directories, previewing files, inspecting Git changes/diffs, and viewing commit history
- **AND** `scripts/deploy-pages.ps1` and `scripts/deploy-pages.sh` build `web/` and deploy `web/dist` (including `_headers`) to Cloudflare Pages.
