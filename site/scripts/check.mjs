// After the build: every internal link points at a page that exists, and every
// page has a title and a description. Fails the build otherwise.
import { readFileSync, readdirSync, statSync, existsSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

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
// written nowhere (src/siteAddress.ts): one that slips in fails the build.
let host = ''
try { host = new URL(process.env.SITE_URL || 'https://example.com').hostname } catch { /* astro refused it already */ }
if (/(^|\.)example\.(com|org|net)$/i.test(host)) {
  const open = pages.filter(p => !/<meta name="robots" content="noindex"/.test(readFileSync(p, 'utf8')))
  const files = [...pages, ...['robots.txt', 'sitemap.xml', 'llms.txt'].map(n => join(dist, n))]
  const said = files.filter(p => readFileSync(p, 'utf8').includes('://' + host))
  if (open.length || said.length) {
    console.error([...open.map(p => `/${relative(dist, p)}: no noindex, and SITE_URL is not set`), ...said.map(p => `/${relative(dist, p)}: says ${host}, and SITE_URL is not set`)].join('\n'))
    process.exit(1)
  }
  console.warn(`\n!! SITE_URL is not set (or is example.com): this build is for trying the website out.\n!! All ${pages.length} pages are marked noindex and the sitemap is empty. Set SITE_URL to the website's own address before it goes live.\n`)
}
