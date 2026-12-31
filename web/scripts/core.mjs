// What every page needs goes in one file whose name never changes,
// assets/core.js (docs/MERCHANT_PERF_DESIGN.md SD3): vue, the router, the
// session, the texts' functions … all that the entry (src/main.ts) brings
// with it from the start, but for the entry itself, the list of pages and
// App.vue, which name the other files.
//
// A built file's name carries a hash of what is in it, and a file that
// imports another holds that one's name: were the shared code under such a
// name, one changed word in it would rename every file there is, and each
// open screen would download the whole system again after every update
// (775 KB of the order desk's 902; now 84 on average). With a fixed name
// only what changed comes down. In exchange the browser asks whether
// core.js is still the same each time a page is opened (Cache-Control:
// no-cache in deploy/nginx.conf and internal/httpapi/server.go; public/sw.js
// asks as well).
//
// So two things must stay true, and the build stops when one does not:
//   - core.js holds no other built file's name: nothing in it import()s;
//   - no file imports the entry, whose name changes with every page's.
const MAIN = /\/src\/main\.ts$/, APART = /\/src\/(main|router)\.ts$|\/src\/App\.vue/
export const CORE = 'assets/core.js'

export function coreFile() {
  let core
  const find = ({ getModuleInfo, getModuleIds }) => {
    const found = new Set(), seen = new Set(), left = [...getModuleIds()].filter(id => MAIN.test(id))
    for (let id = left.pop(); id; id = left.pop()) {
      if (seen.has(id)) continue
      seen.add(id)
      left.push(...getModuleInfo(id)?.importedIds ?? [])
      if (!APART.test(id) && !/\.css(\?|$)/.test(id)) found.add(id)
    }
    return found
  }
  return {
    name: 'core-file',
    apply: 'build',
    config: () => ({
      build: {
        rollupOptions: {
          output: {
            chunkFileNames: c => c.name === 'core' ? CORE : 'assets/[name]-[hash].js',
            manualChunks: (id, api) => (core ??= find(api)).has(id) ? 'core' : undefined,
            // the names by which files take things from core.js: short ones
            // (a, b, c …) move along when one is added, and every file with them
            minifyInternalExports: false,
          },
        },
      },
    }),
    buildStart() { core = undefined },
    writeBundle(_, bundle) {
      const c = bundle[CORE]
      if (!c) this.error(`${CORE} is not there`)
      const names = [...c.imports, ...c.dynamicImports, ...c.code.match(/[\w./-]+-[\w-]{8}\.(js|css)\b/g) ?? []]
      if (names.length) {
        const from = Object.keys(c.modules).filter(id => this.getModuleInfo(id)?.dynamicallyImportedIds.length)
        this.error(`${CORE} names other built files (${names.slice(0, 3).join(', ')}) and would change with them` +
          (from.length ? `: import() in ${from.map(f => f.replace(/.*\/src\//, 'src/')).join(', ')}` : ''))
      }
      for (const f of Object.values(bundle)) {
        const entry = f.type === 'chunk' && [...f.imports, ...f.dynamicImports].find(i => bundle[i]?.isEntry)
        if (entry) this.error(`${f.fileName} imports the entry (${entry}): what it takes from there belongs in ${CORE}, a stylesheet main.ts has is on every page already (scripts/core.mjs)`)
      }
    },
  }
}
