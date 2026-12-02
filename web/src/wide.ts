import { ref } from 'vue'

// How wide the customer's screen is, for the pages that lay themselves out
// differently rather than only stretch (docs/PLAZA_PC_DESIGN.md §4): a
// computer, or an iPad held sideways, from 1024 up (the same line as the
// back office, shell.ts); an iPad held upright from 768. A phone is below.
function media(q: string) {
  const m = typeof window === 'undefined' || !window.matchMedia ? null : window.matchMedia(q)
  const on = ref(!!m?.matches)
  m?.addEventListener('change', e => { on.value = e.matches })
  return on
}

export const wide = media('(min-width: 1024px)')
export const tablet = media('(min-width: 768px)')
