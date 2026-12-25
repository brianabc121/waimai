// A tick box shows what is kept, not what was tapped: Vue writes :checked
// again only when its value changed, so after a save that failed the tap
// stayed on the page and looked saved ("不在名单里显示我" ticked, and still
// in the list; review d70f746 F20-10). kept is read once the save is over.
export async function tick(e: Event, save: (on: boolean) => unknown, kept: () => boolean) {
  const el = e.target as HTMLInputElement
  try { await save(el.checked) } finally { el.checked = kept() }
}
