// Which template draws a page (docs/STORE_THEME_DESIGN.md §4.3, §9), for the
// store page's shell and the table's: the one the store set for the channel
// when the platform has it, else the classic one. A template that does not
// come within THEME_WAIT_MS, fails to load or breaks while drawing gives way
// to the classic one, which comes with the shell, with the same data and cart.
import { computed, onErrorCaptured, ref, shallowRef, watch, type ComputedRef } from 'vue'
import { CLASSIC, THEMES, THEME_WAIT_MS, type ThemeEntry } from './registry'
import { themeBroke, themeFellBack } from './stats'

// pickTheme is called in a shell's setup; wanted is the store's template for
// the page's channel. The result is null while another template is coming.
export function pickTheme(wanted: ComputedRef<string>): ComputedRef<ThemeEntry | null> {
  const loaded = shallowRef<ThemeEntry | null>(null)
  const fellBack = ref('')
  function fallBack(key: string, why: unknown) {
    // counted for the template's version (stats.ts, §9)
    console.warn(`store theme ${key} fell back to classic`, why)
    themeFellBack()
    fellBack.value = key
  }
  watch(wanted, async key => {
    loaded.value = null
    const get = THEMES[key]
    if (key === CLASSIC.key) return
    if (!get) {
      // a template this page's code does not have (an older copy of the
      // page still open, a key not known): classic is drawn, and the open
      // is told as one that gave way, not as the template's own good one
      // (review 21f1e0c F15-13). After the shell has started the open.
      await Promise.resolve()
      if (wanted.value === key) fallBack(key, 'not in this build')
      return
    }
    let timer = 0
    try {
      const got = await Promise.race([get(), new Promise<never>((_, no) => { timer = window.setTimeout(() => no(new Error('timeout')), THEME_WAIT_MS) })])
      // the page wants another by now: one that comes late does not take
      // its place, nor does its being late count against it (review 21f1e0c F15-6)
      if (wanted.value === key) loaded.value = got
    } catch (e) { if (wanted.value === key) fallBack(key, e) } finally { clearTimeout(timer) }
  }, { immediate: true })
  // while another template comes, nothing; when it does not, the classic one
  const theme = computed<ThemeEntry | null>(() => wanted.value === CLASSIC.key || !THEMES[wanted.value] || fellBack.value === wanted.value ? CLASSIC : loaded.value)
  onErrorCaptured((e) => {
    themeBroke()
    if (theme.value && theme.value !== CLASSIC) { fallBack(theme.value.key, e); return false }
  })
  return theme
}
