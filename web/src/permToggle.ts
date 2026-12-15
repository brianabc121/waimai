// Ticking and unticking on the role permissions table (PermGrid.vue): kept
// apart from the page so that it can be tested on its own.

export interface PermRule { code: string; locked_cashier?: boolean; requires?: string[] }
export type PermRoleOf = 'cashier' | 'manager'

export const permLocked = (r: PermRoleOf, d: PermRule | undefined) => r === 'cashier' && !!d?.locked_cashier

// pinnedPerms: what a ticked locked permission needs, directly or not. It
// cannot be unticked, or the locked one would be left without what it needs
// (review 5b80f72 F03-21).
export function pinnedPerms(catalog: PermRule[], r: PermRoleOf, ticked: string[]): Set<string> {
  const def = (c: string) => catalog.find(d => d.code === c)
  const out = new Set<string>()
  const need = (c: string) => { if (out.has(c)) return; out.add(c); def(c)?.requires?.forEach(need) }
  for (const d of catalog) {
    if (permLocked(r, d) && ticked.includes(d.code)) d.requires?.forEach(need)
  }
  return out
}

// togglePerm: ticking a permission ticks what it needs; unticking one
// unticks what needs it. A locked one, or one a locked one needs, stays.
export function togglePerm(catalog: PermRule[], r: PermRoleOf, ticked: string[], code: string): string[] {
  const def = (c: string) => catalog.find(d => d.code === c)
  const list = new Set(ticked)
  const pinned = pinnedPerms(catalog, r, ticked)
  const add = (c: string) => { if (list.has(c)) return; list.add(c); def(c)?.requires?.forEach(add) }
  const drop = (c: string) => {
    if (!list.has(c) || permLocked(r, def(c)) || pinned.has(c)) return
    list.delete(c)
    catalog.filter(d => d.requires?.includes(c)).forEach(d => drop(d.code))
  }
  list.has(code) ? drop(code) : add(code)
  return catalog.map(d => d.code).filter(c => list.has(c))
}
