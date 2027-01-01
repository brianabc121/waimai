// The files behind an import(), brought down by fetch() before it is asked
// for them: what import() failed to get, many browsers do not ask for again
// (scripts/parts.mjs, which hands the files here). For the parts of a page
// (lazyPart.ts) and what main.ts tells the shared files to load (lazy.ts).

// how long a download may stand still before it is given up as failed: on a
// connection that hangs it neither came nor failed, and nothing tried again
// (review 1184f67 F33-7)
export const STALL = 20_000

// There already: brought here, or by the page itself. An error page that came
// in its place has a size too, and was taken for the file (review 1184f67
// F33-1); a browser that does not say how it was answered fetches it again,
// which costs nothing where it is kept.
const here = new Set<string>()
export const came = (e: { responseStatus?: number }) => e.responseStatus === 200
const loaded = (file: string) => performance.getEntriesByName(new URL(file, location.href).href)
  .some(e => came(e as PerformanceResourceTiming & { responseStatus?: number }))

// whole downloads a file to its end, as long as something of it keeps coming.
export async function whole(file: string, stall = STALL) {
  const c = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  const coming = () => { clearTimeout(timer); timer = setTimeout(() => c.abort(), stall) }
  coming()
  try {
    const r = await fetch(file, { signal: c.signal })
    if (!r.ok) throw new Error(`${r.status} for ${file}`)
    const body = r.body?.getReader()
    if (!body) { await r.arrayBuffer(); return }
    do coming(); while (!(await body.read()).done)
  } finally { clearTimeout(timer) }
}

async function bring(files: string[]) {
  await Promise.all([...new Set(files)].map(async f => {
    if (here.has(f) || f.endsWith('/core.js') || loaded(f)) return // core.js: the page itself runs on it
    await whole(f)
    here.add(f)
  }))
}

// brought wraps what import()s: its files are brought first, each till it
// has come once.
export const brought = <T>(load: () => T) => () => {
  const w = window as Window & { __bringPart?: typeof bring }
  w.__bringPart = bring // for the import() in load, which is called before load returns
  try { return load() } finally { w.__bringPart = undefined }
}
