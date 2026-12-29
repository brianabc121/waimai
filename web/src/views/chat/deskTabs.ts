// Which filters fit in the one row over a list of conversations (DeskTabs.vue).
export interface DeskTab<K extends string = string> {
  key: K; label: string; testid: string; title?: string
  n?: number; amber?: boolean // a number in a dot, red or amber; 0 shows none
}

// fitTabs tells which tabs the row shows, by their places, given every tab's
// width, the space between two, the row's room, and what the button for the
// rest takes. All of them when they fit. Otherwise the button is there too:
// the chosen tab always shows, and the others from the first on, up to the
// first that does not fit, so that what the button holds is the end of the row.
export function fitTabs(widths: number[], gap: number, room: number, button: number, chosen: number): number[] {
  const all = widths.map((_, i) => i)
  if (widths.reduce((a, w) => a + w, 0) + gap * Math.max(0, widths.length - 1) <= room) return all
  const show = new Set(chosen in widths ? [chosen] : [])
  let used = button + (chosen in widths ? widths[chosen] : 0)
  for (const i of all) {
    if (i === chosen) continue
    used += widths[i] + (show.size ? gap : 0)
    if (used > room) break
    show.add(i)
  }
  return all.filter(i => show.has(i))
}
