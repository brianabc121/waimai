// Putting rows of the inbox that were read by name into the list the page has
// (docs/IM_PERF_DESIGN.md LT9). Apart from inbox.ts so that it is tested by
// itself (tests/inboxrows.test.mjs).

interface Row { kind: string; id: number; key?: string; at: string; pinned: boolean }
interface List<R> { rows: R[] }

// convId is a conversation as the customer's pages and the server name it:
// its number, or a rider chat's order number
export const convId = (r: { id: number; key?: string }) => r.key || String(r.id)
// the key a conversation's draft is kept under on this device (im/local.ts),
// and the name the server's hints have for it
export const convKey = (r: Pick<Row, 'kind' | 'id' | 'key'>) => `${r.kind}:${convId(r)}`
// fullKey: the hints call the notices, of which there is one list, "notices"
export const fullKey = (k: string) => k.includes(':') ? k : k + ':0'

// mergeInbox puts the rows read by name, and the numbers beside them, into
// the list: each row in the place the server would give it, the ones asked
// for that did not come back taken out. null when only the server knows the
// place: a row was pinned or unpinned meanwhile.
export function mergeInbox<R extends Row, L extends List<R>>(was: L, got: L, asked: string[]): L | null {
  const fresh = new Map(got.rows.map(r => [convKey(r), r]))
  const old = new Map(was.rows.map(r => [convKey(r), r]))
  if (got.rows.some(r => r.pinned !== !!old.get(convKey(r))?.pinned)) return null
  const names = new Set(asked.map(fullKey))
  const stay = (r: R) => fresh.has(convKey(r)) || !names.has(convKey(r))
  const pinned = was.rows.filter(r => r.pinned && stay(r)).map(r => fresh.get(convKey(r)) ?? r)
  const rest = [...got.rows.filter(r => !r.pinned), ...was.rows.filter(r => !r.pinned && !names.has(convKey(r)) && !fresh.has(convKey(r)))]
  const at = new Map(rest.map(r => [r, Date.parse(r.at) || 0]))
  rest.sort((x, y) => at.get(y)! - at.get(x)!)
  return { ...got, rows: [...pinned, ...rest] }
}
