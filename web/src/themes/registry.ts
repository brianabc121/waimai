// The store page's templates the shell can draw with (docs/STORE_THEME_DESIGN.md
// §4.3). The classic one comes with the shell: it is what a store starts with
// and what the shell falls back to when another cannot be shown. Every other
// is a file of its own, downloaded only when a store uses it.
import type { Component } from 'vue'
import ClassicHome from './classic/Home.vue'
import classicStrings from './classic/strings.json'
import type { ThemeStrings } from './sdk/shell'

export interface ThemeEntry { key: string; home: Component; strings: ThemeStrings }

export const CLASSIC: ThemeEntry = { key: 'classic', home: ClassicHome, strings: classicStrings }

// the others, by key: their page and their words (the platform's own, then
// those still being made). The starter is one still being made: only a
// server run with THEME_DEV=true offers it (the e2e and developers'
// machines), so it is downloaded nowhere else.
export const THEMES: Record<string, () => Promise<ThemeEntry>> = {
  gallery: async () => ({ key: 'gallery', home: (await import('./gallery/Home.vue')).default, strings: (await import('./gallery/strings.json')).default }),
  quick: async () => ({ key: 'quick', home: (await import('./quick/Home.vue')).default, strings: (await import('./quick/strings.json')).default }),
  story: async () => ({ key: 'story', home: (await import('./story/Home.vue')).default, strings: (await import('./story/strings.json')).default }),
  mart: async () => ({ key: 'mart', home: (await import('./mart/Home.vue')).default, strings: (await import('./mart/strings.json')).default }),
  night: async () => ({ key: 'night', home: (await import('./night/Home.vue')).default, strings: (await import('./night/strings.json')).default }),
  tablet: async () => ({ key: 'tablet', home: (await import('./tablet/Home.vue')).default, strings: (await import('./tablet/strings.json')).default }),
  starter: async () => ({ key: 'starter', home: (await import('./starter/Home.vue')).default, strings: (await import('./starter/strings.json')).default }),
}

// how long a template may take to come before the shell shows the classic one (§9)
export const THEME_WAIT_MS = 3000
