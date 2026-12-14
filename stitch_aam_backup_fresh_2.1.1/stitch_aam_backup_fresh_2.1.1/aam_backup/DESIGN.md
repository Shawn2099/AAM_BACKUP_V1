---
name: AAM Backup
colors:
  surface: '#f6fafe'
  surface-dim: '#d6dade'
  surface-bright: '#f6fafe'
  surface-container-lowest: '#ffffff'
  surface-container-low: '#f0f4f8'
  surface-container: '#eaeef2'
  surface-container-high: '#e4e9ed'
  surface-container-highest: '#dfe3e7'
  on-surface: '#171c1f'
  on-surface-variant: '#44474d'
  inverse-surface: '#2c3134'
  inverse-on-surface: '#edf1f5'
  outline: '#74777e'
  outline-variant: '#c4c6ce'
  surface-tint: '#4d607a'
  primary: '#00152d'
  on-primary: '#ffffff'
  primary-container: '#162a42'
  on-primary-container: '#7e92ae'
  inverse-primary: '#b4c8e7'
  secondary: '#096c43'
  on-secondary: '#ffffff'
  secondary-container: '#9ef5c1'
  on-secondary-container: '#167349'
  tertiary: '#000f42'
  on-tertiary: '#ffffff'
  tertiary-container: '#002071'
  on-tertiary-container: '#6989ff'
  error: '#ba1a1a'
  on-error: '#ffffff'
  error-container: '#ffdad6'
  on-error-container: '#93000a'
  primary-fixed: '#d3e4ff'
  primary-fixed-dim: '#b4c8e7'
  on-primary-fixed: '#061c34'
  on-primary-fixed-variant: '#354861'
  secondary-fixed: '#9ef5c1'
  secondary-fixed-dim: '#83d8a6'
  on-secondary-fixed: '#002111'
  on-secondary-fixed-variant: '#005231'
  tertiary-fixed: '#dce1ff'
  tertiary-fixed-dim: '#b7c4ff'
  on-tertiary-fixed: '#001551'
  on-tertiary-fixed-variant: '#0039b5'
  background: '#f6fafe'
  on-background: '#171c1f'
  surface-variant: '#dfe3e7'
typography:
  headline-lg:
    fontFamily: Inter
    fontSize: 36px
    fontWeight: '600'
    lineHeight: 44px
    letterSpacing: -0.02em
  headline-lg-mobile:
    fontFamily: Inter
    fontSize: 28px
    fontWeight: '600'
    lineHeight: 36px
    letterSpacing: -0.02em
  headline-md:
    fontFamily: Inter
    fontSize: 24px
    fontWeight: '600'
    lineHeight: 32px
    letterSpacing: -0.015em
  headline-sm:
    fontFamily: Inter
    fontSize: 20px
    fontWeight: '600'
    lineHeight: 28px
    letterSpacing: -0.01em
  title-lg:
    fontFamily: Inter
    fontSize: 18px
    fontWeight: '600'
    lineHeight: 26px
  body-lg:
    fontFamily: Inter
    fontSize: 17px
    fontWeight: '400'
    lineHeight: 26px
  body-md:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: '400'
    lineHeight: 24px
  body-sm:
    fontFamily: Inter
    fontSize: 15px
    fontWeight: '400'
    lineHeight: 22px
  label-lg:
    fontFamily: Inter
    fontSize: 16px
    fontWeight: '500'
    lineHeight: 22px
  label-md:
    fontFamily: Inter
    fontSize: 15px
    fontWeight: '500'
    lineHeight: 20px
rounded:
  sm: 0.25rem
  DEFAULT: 0.5rem
  md: 0.75rem
  lg: 1rem
  xl: 1.5rem
  full: 9999px
spacing:
  gutter: 1.25rem
  margin: 1.5rem
  space-xs: 0.25rem
  space-sm: 0.5rem
  space-md: 1rem
  space-lg: 1.5rem
  space-xl: 2rem
---

## Brand & Style

This design system is built for IT administrators, DevOps engineers, and operations teams who need immediate clarity and confidence when monitoring server backups. The interface evokes a sense of calm reliability, precision, and effortless control—removing visual noise so critical backup statuses and schedules are understood at a glance.

The visual language blends **Corporate / Modern** structure with **Minimalism**:
- **Daylight-first clarity:** Crisp white surfaces and warm-slate backgrounds create a fresh, approachable workspace suited for long monitoring sessions.
- **High-contrast legibility:** Generous 17px base typography, a strict 15px minimum font size, and tabular numbers ensure timestamps, storage metrics, and server identifiers remain scannable.
- **Generous ergonomics:** Every interactive control, button, and navigation item maintains a 44px+ minimum height for comfortable, error-free interaction across desktop and tablet viewports.

## Colors

The palette pairs a warm-slate and crisp-white daylight foundation with purposeful, high-contrast status and anchor colors:

- **Primary (`#162a42` — Deep Slate-Navy):** Used for primary server cards, active navigation indicators, and high-emphasis action buttons. On primary server cards, pair with crisp white (`#ffffff`) text and subtle translucent borders.
- **Secondary (`#0d6e45` — Forest-Emerald):** Dedicated exclusively to **Safe** backup statuses, verified integrity checks, and healthy system indicators.
- **Tertiary (`#1d4ed8` — Sapphire):** Dedicated to **Next / Scheduled** backup statuses, upcoming job indicators, and informational links.
- **Neutral (`#f1f5f9` — Warm-Slate):** Forms the daylight canvas background, paired with `#ffffff` for elevated cards and `#e2e8f0` for 1px subtle slate borders. Body text uses `#0f172a` for primary content and `#475569` for secondary metadata to guarantee WCAG AA/AAA contrast.

## Typography

**Inter** is used across all headlines, body copy, and interface labels for its neutral, systematic clarity and crisp screen rendering.

- **17px Base & 15px Floor:** Standard body copy (`body-lg`) is set at `17px` for effortless reading. No text element—including table headers, timestamps, or status badges—may drop below `15px`.
- **Tabular Numbers:** Apply `font-variant-numeric: tabular-nums` to all backup sizes, timestamps, durations, IP addresses, and server counts so columns align vertically and values do not jitter during live updates.
- **Responsive Scaling:** `headline-lg` scales down from `36px` on desktop to `28px` (`headline-lg-mobile`) on mobile viewports, while body and label sizes remain consistent across all devices.

## Layout & Spacing

This design system uses a **12-column fluid grid** on desktop (`>= 1024px`) with `20px` (`1.25rem`) gutters and `24px` (`1.5rem`) outer margins, ensuring dashboard cards breathe comfortably without wasting horizontal space.

- **Tablet (`768px – 1023px`):** Reflows to an 8-column fluid grid with `16px` gutters. Side navigation collapses into a compact top bar or slide-over drawer.
- **Mobile (`< 768px`):** Reflows to a 4-column fluid grid with `16px` gutters and `16px` outer margins. Server cards stack vertically at full width.
- **Touch & Click Targets:** All buttons, navigation links, and interactive list rows must enforce a minimum height of `44px` (`2.75rem`), using `space-sm` and `space-md` for internal padding.

## Elevation & Depth

Hierarchy is communicated through **low-contrast outlines** paired with **soft ambient shadows**:

- **Surface Borders:** Standard cards, input fields, and data tables use a crisp `1px solid #e2e8f0` subtle slate border to define boundaries cleanly against the warm-slate (`#f1f5f9`) background.
- **Ambient Shadows:** Elevated cards and popovers use a diffused, low-opacity shadow (`0 2px 8px -2px rgba(22, 42, 66, 0.06), 0 1px 3px 0 rgba(22, 42, 66, 0.04)`) tinted with the primary slate-navy hue.
- **Primary Server Cards:** Deep slate-navy (`#162a42`) cards rely on tonal contrast against the daylight canvas rather than heavy drop shadows, using a subtle `1px solid rgba(255, 255, 255, 0.12)` inner border for crisp edge definition.

## Shapes

A **Rounded** (`0.5rem` / `8px` base radius) shape language softens the technical nature of backup monitoring while preserving structural precision:

- **Controls & Inputs (`0.5rem` / `8px`):** Buttons, text inputs, and select menus use the base radius.
- **Cards & Panels (`1rem` / `16px`):** Server cards, summary panels, and modal dialogs use `rounded-lg` for a calm, approachable container silhouette.
- **Status Badges & Pills (`9999px`):** Status indicators (`Safe`, `Next`) use full pill rounding to distinguish them immediately from rectangular action buttons.

## Components

- **Buttons:** Minimum height of `44px` with `16px` horizontal padding and `label-lg` (`16px`, medium) typography. Primary buttons use `#162a42` with `#ffffff` text; secondary buttons use `#ffffff` with a `1px solid #cbd5e1` border and `#0f172a` text.
- **Status Chips:** Pill-shaped badges using `label-md` (`15px`, medium). **Safe** status uses `#0d6e45` text on a soft emerald tint (`#ecfdf5`) with a `1px solid #a7f3d0` border. **Next / Scheduled** status uses `#1d4ed8` text on a soft sapphire tint (`#eff6ff`) with a `1px solid #bfdbfe` border.
- **Server Cards:** Crisp `#ffffff` background, `1px solid #e2e8f0` border, `16px` (`rounded-lg`) radius, and `24px` (`space-lg`) internal padding. Primary or featured server cards invert to `#162a42` with `#ffffff` text.
- **Lists & Tables:** Row height of at least `52px` (ensuring `44px+` interactive targets), separated by `1px solid #e2e8f0` dividers. All numeric columns (sizes, timestamps, durations) use `tabular-nums`.
- **Input Fields:** Minimum height of `44px`, `#ffffff` background, `1px solid #cbd5e1` border, `8px` radius, and `16px` (`body-md`) text. Focus states apply a `2px` ring in `#1d4ed8`.
- **Checkboxes & Radio Buttons:** `20px × 20px` visual controls centered within a `44px × 44px` interactive hit area, using `#162a42` when checked.
- **Navigation Items:** Sidebar and top-bar links maintain a `44px+` minimum height, `12px` horizontal padding, and `8px` radius, with active states highlighted in `#162a42` or a soft slate tint (`#e2e8f0`).