// The store's page in the template editor's frame and the editor talking
// about blocks (docs/STORE_THEME_DESIGN.md §7.3, mockup 05): the editor asks
// the page to show one ({type: 'hm:focus', id, label}: scrolled to and
// outlined with its name), and a click on a block tells the editor which it
// was ({type: 'hm:section', id}), so its settings open on the left. Only in a
// preview, only with a page of the same site that framed it. Blocks are
// marked data-hm-section by <HmSections>.

let focusId = ''
let focusLabel = ''
let box: HTMLElement | null = null

const blockEl = (id: string) => id ? document.querySelector<HTMLElement>(`[data-hm-section="${CSS.escape(id)}"]`) : null

// place the outline over the block (again when the page scrolls or changes)
function place() {
  const el = blockEl(focusId)
  if (!el) { box?.remove(); box = null; return }
  if (!box) {
    box = document.createElement('div')
    box.className = 'hm-focus'
    box.setAttribute('aria-hidden', 'true')
    box.dataset.test = 'focus'
    document.body.appendChild(box)
  }
  const r = el.getBoundingClientRect()
  Object.assign(box.style, { top: `${r.top + window.scrollY}px`, left: `${r.left + window.scrollX}px`, width: `${r.width}px`, height: `${r.height}px` })
  box.dataset.label = focusLabel
  box.toggleAttribute('data-inside', r.top + window.scrollY < 24)
  box.dataset.id = focusId
}
let frameReq = 0
const later = () => { cancelAnimationFrame(frameReq); frameReq = requestAnimationFrame(() => { frameReq = requestAnimationFrame(place) }) }

export function editorBridge(): () => void {
  if (window.parent === window) return () => {}
  // false once taken down: a frame asked for before then draws nothing
  let on = true
  const onMessage = (e: MessageEvent) => {
    const d = e.data as { type?: string; id?: string; label?: string } | null
    if (e.origin !== location.origin || e.source !== window.parent || d?.type !== 'hm:focus') return
    const moved = d.id !== focusId
    focusId = d.id ?? ''
    focusLabel = d.label ?? ''
    if (!focusId) { box?.remove(); box = null; return }
    // after the page has drawn the look that came with it
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (!on) return
      const el = blockEl(focusId)
      if (el && moved) el.scrollIntoView({ block: 'start', behavior: 'smooth' })
      place()
    }))
  }
  const onClick = (e: MouseEvent) => {
    const el = (e.target as Element | null)?.closest?.('[data-hm-section]')
    const id = el?.getAttribute('data-hm-section')
    if (id) window.parent.postMessage({ type: 'hm:section', id }, location.origin)
  }
  // the page changing under the outline (not the outline itself moving)
  const watcher = new MutationObserver(ms => { if (focusId && ms.some(m => m.target !== box && !(box && [...m.addedNodes].includes(box)))) later() })
  window.addEventListener('message', onMessage)
  document.addEventListener('click', onClick, true)
  window.addEventListener('scroll', later, { passive: true, capture: true })
  window.addEventListener('resize', later)
  watcher.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['class', 'style'] })
  return () => {
    window.removeEventListener('message', onMessage)
    document.removeEventListener('click', onClick, true)
    window.removeEventListener('scroll', later, { capture: true })
    window.removeEventListener('resize', later)
    watcher.disconnect()
    // nothing is outlined any more, and no frame still waiting draws the
    // outline again with nobody left to move or remove it (review 21f1e0c F16-13)
    on = false
    cancelAnimationFrame(frameReq)
    focusId = ''; focusLabel = ''
    box?.remove(); box = null
  }
}
