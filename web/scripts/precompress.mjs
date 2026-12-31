// Compresses the built pages' scripts, styles and texts once, at the hardest
// level, next to each file (index-abc.js.gz), for Nginx's gzip_static
// (docs/PERFORMANCE_DESIGN.md P3): at each request it would take the
// processor's time and come out larger. Only the web image does this
// (deploy/Dockerfile.web); the apps' copies of the pages do not need it.
//
//   node scripts/precompress.mjs dist
import { createHash } from 'node:crypto'
import { existsSync, readdirSync, readFileSync, statSync, utimesSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync, constants } from 'node:zlib'

// Below this a file does not get smaller by enough to matter (nginx.conf's
// gzip_min_length). HTML is left to Nginx: the api reads index.html and asks
// whether it changed by its ETag (internal/httpapi/seo.go).
const MIN = 512
const TEXTS = /\.(js|mjs|css|json|svg|webmanifest)$/

const dir = process.argv[2]
if (!dir) { console.error('usage: node scripts/precompress.mjs <dir>'); process.exit(2) }
let files = 0, before = 0, after = 0
for (const f of readdirSync(dir, { recursive: true })) {
  const path = join(dir, f)
  if (!TEXTS.test(f) || !statSync(path).isFile()) continue
  const raw = readFileSync(path)
  if (raw.length < MIN) continue
  const gz = gzipSync(raw, { level: constants.Z_BEST_COMPRESSION })
  if (gz.length >= raw.length) continue
  writeFileSync(path + '.gz', gz)
  files++; before += raw.length; after += gz.length
}
// core.js keeps its name from build to build (scripts/core.mjs), and Nginx
// tells whether it is the same by its time and size: the time is made of what
// is in it, so that a build that did not change it does not send it to
// everyone again.
const core = join(dir, 'assets/core.js')
if (existsSync(core)) {
  const at = 1.6e9 + createHash('sha256').update(readFileSync(core)).digest().readUInt32BE(0) % 1e8
  for (const f of [core, core + '.gz']) if (existsSync(f)) utimesSync(f, at, at)
}
if (!files) { console.error(`nothing to compress in ${dir}`); process.exit(1) }
const mb = n => (n / 1048576).toFixed(1) + ' MB'
console.log(`compressed ${files} files: ${mb(before)} to ${mb(after)}`)
