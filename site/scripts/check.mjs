// After the build: every internal link points at a page that exists, and every
// page has a title and a description. Fails the build otherwise.
import { readFileSync, readdirSync, statSync, existsSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { madeUpHost, standInHost } from '../src/standInHosts.mjs'

const dist = fileURLToPath(new URL('../dist/', import.meta.url))
const pages = []
const walk = d => readdirSync(d).forEach(n => { const p = join(d, n); statSync(p).isDirectory() ? walk(p) : n.endsWith('.html') && pages.push(p) })
walk(dist)
const bad = []
for (const p of pages) {
  const html = readFileSync(p, 'utf8'), at = '/' + relative(dist, p)
  if (!/<title>[^<]+<\/title>/.test(html)) bad.push(`${at}: no title`)
  if (!at.endsWith('/index.html') || at === '/index.html' || at.startsWith('/404')) { /* root redirect and 404 */ }
  else if (!/<meta name="description" content="[^"]+"/.test(html)) bad.push(`${at}: no description`)
  // A form that the browser could submit by itself must not put what the
  // visitor typed into the address (CODE_REVIEW_FIX_PLAN M17).
  for (const [tag] of html.matchAll(/<form\b[^>]*>/g)) if (!/\bmethod="post"/i.test(tag)) bad.push(`${at}: a form without method="post"`)
  for (const [, link] of html.matchAll(/(?:href|src)="(\/[^"#?]*)"/g)) {
    if (link.startsWith('/api/') || link.startsWith('//')) continue
    const file = link.endsWith('/') ? join(dist, link, 'index.html') : join(dist, link)
    if (!existsSync(file)) bad.push(`${at}: broken link ${link}`)
  }
}
if (bad.length) { console.error(bad.join('\n')); process.exit(1) }
console.log(`checked ${pages.length} pages: titles, descriptions and links are fine`)
// Built without the website's own address: said, so it is not found out from
// a search engine. Every page is marked noindex and the stand-in's address is
// written nowhere (src/siteAddress.ts), nor is the ordering system's: one
// that slips in fails the build.
const hostOf = (u, d) => { try { return new URL(u || d).hostname } catch { return '' /* astro refused it already */ } }
// the website's own, with its port: the ordering system may be tried out on
// another port of the same machine (review 1184f67 X1-2)
const self = (() => { try { return new URL(process.env.SITE_URL || 'https://example.com').host } catch { return '' } })()
const site = hostOf(process.env.SITE_URL, 'https://example.com'), order = hostOf(process.env.ORDER_URL, 'https://order.example.com')
const files = [...pages, ...['robots.txt', 'sitemap.xml', 'llms.txt'].map(n => join(dist, n))]
const wrong = []
// every address in a file with its port, but for the two of the documents' own format
const hosts = text => new Map([...text.matchAll(/https?:\/\/(\[[0-9a-f:]+\]|[a-z0-9.-]+)(:[0-9]+)?/gi)].map(m => [(m[1] + (m[2] || '')).toLowerCase(), m[1].toLowerCase()]))
for (const p of files) {
  const text = readFileSync(p, 'utf8'), at = '/' + relative(dist, p)
  for (const [address, h] of hosts(text)) {
    if (standInHost(site) && address === self) wrong.push(`${at}: says ${address}, and SITE_URL is not the website's own address`)
    else if (madeUpHost(h)) wrong.push(`${at}: says ${h}, which is nobody's address`)
  }
  if (standInHost(site) && p.endsWith('.html') && !/<meta name="robots" content="noindex"/.test(text)) wrong.push(`${at}: no noindex, and SITE_URL is not set`)
}
if (wrong.length) { console.error(wrong.join('\n')); process.exit(1) }
if (standInHost(site)) console.warn(`\n!! SITE_URL is not the website's own address (${site}): this build is for trying the website out.\n!! All ${pages.length} pages are marked noindex and the sitemap is empty. Set SITE_URL to the website's own address before it goes live.\n`)
if (standInHost(order)) console.warn(`\n!! ORDER_URL is not the ordering system's own address (${order}): the links to signing in, opening a store and the marketplace work for nobody else.\n!! Set ORDER_URL (PUBLIC_BASE_URL for docker compose) before the website goes live.\n`)
