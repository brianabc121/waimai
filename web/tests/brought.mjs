// What a page's file brings with it: its imports, all the way down, but for
// what is fetched later (import(…)). For the tests that keep a page from
// downloading another one's words and code.
import { existsSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'

function importsOf(file) {
  let s = readFileSync(file, 'utf8')
  if (file.endsWith('.vue')) s = [...s.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)].map(m => m[1]).join('\n')
  const out = []
  for (const m of s.matchAll(/^\s*(?:import|export)\s+(type\s+)?([^'"]*?from\s*)?['"](\.[^'"]+)['"]/gm)) {
    // types are gone once built
    const names = /^\s*\{([\s\S]*?)\}\s*from/.exec(m[2] ?? '')?.[1].split(',').map(x => x.trim()).filter(Boolean)
    if (m[1] || names?.length && names.every(x => x.startsWith('type '))) continue
    const p = join(dirname(file), m[3])
    const f = [p, p + '.ts', p + '/index.ts'].find(x => existsSync(x) && /\.(ts|vue)$/.test(x))
    if (f) out.push(f)
  }
  return out
}

/** every file the page has from the start, and which one brought it */
export function broughtBy(page) {
  const by = new Map([[page, null]])
  for (const f of by.keys()) for (const g of importsOf(f)) if (!by.has(g)) by.set(g, f)
  return by
}
