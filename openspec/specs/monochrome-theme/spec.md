# monochrome-theme Specification

## Purpose

TBD - created by archiving change monochrome-liquid-glass-web. Update Purpose after archive.

## Requirements

### Requirement: Pure Neutral Monochrome Default Desktop Palette
Carrel's default desktop palette (`internal/desktop/colors.go`) SHALL use pure neutral Zinc monochrome gray and primary scales in both dark and light modes, eliminating blue-purple tints from the default theme while preserving readable foreground contrast on primary controls and semantic status hues.

#### Scenario: Default dark and light palettes render monochrome high-contrast tokens
- **WHEN** Carrel initializes with the default palette (`""` / `"Carrel"`) in dark mode or light mode
- **THEN** `gray` and `primary` resolve to neutral monochrome scales (`#09090B`–`#FAFAFA` dark, `#FFFFFF`–`#09090B` light)
- **AND** `onAccent` automatically selects high-contrast dark ink on light monochrome primary fills and white ink on dark monochrome primary fills
- **AND** optional named color presets remain available in Settings.
