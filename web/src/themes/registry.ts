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

// a template's page and its words, downloaded side by side: one after the
// other they were a round trip more before a store's goods showed (the
// quick template's phone, MB9)
async function both(key: string, home: Promise<{ default: Component }>, strings: Promise<{ default: ThemeStrings }>): Promise<ThemeEntry> {
  const [h, s] = await Promise.all([home, strings])
  return { key, home: h.default, strings: s.default }
}

// the others, by key: their page and their words (the platform's own, then
// those still being made). The starter is one still being made: only a
// server run with THEME_DEV=true offers it (the e2e and developers'
// machines), so it is downloaded nowhere else.
export const THEMES: Record<string, () => Promise<ThemeEntry>> = {
  gallery: () => both('gallery', import('./gallery/Home.vue'), import('./gallery/strings.json')),
  quick: () => both('quick', import('./quick/Home.vue'), import('./quick/strings.json')),
  story: () => both('story', import('./story/Home.vue'), import('./story/strings.json')),
  mart: () => both('mart', import('./mart/Home.vue'), import('./mart/strings.json')),
  night: () => both('night', import('./night/Home.vue'), import('./night/strings.json')),
  tablet: () => both('tablet', import('./tablet/Home.vue'), import('./tablet/strings.json')),
  starter: () => both('starter', import('./starter/Home.vue'), import('./starter/strings.json')),
}

// how long a template may take to come before the shell shows the classic one (§9)
export const THEME_WAIT_MS = 3000
