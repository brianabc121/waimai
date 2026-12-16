// Whether a page is shown in the right half of the messages on an iPad or a
// computer (docs/IM_UX_DESIGN.md §5.10): the inbox is on the left and the red
// bar above, so the page leaves out its own bar and its way back.
import { inject, ref, type InjectionKey, type Ref } from 'vue'
import type { Router } from 'vue-router'

export const IN_PANE: InjectionKey<Ref<boolean>> = Symbol('in-pane')
export const inPane = (): Ref<boolean> => inject(IN_PANE, ref(false))

// ---- the information column (§6.16, mockup 10) ----
// On a screen 1280 wide or more the open conversation's information stays
// beside it, and can be put away; a smaller screen opens it as a page.

// the conversation open on the right, as the inbox names it
export const openConv = ref<{ kind: string; id: string } | null>(null)
// aboutFits: the screen has room for the column (MessagesLayout says)
export const aboutFits = ref(false)
const KEY = 'ix-about'
function readShown(): boolean { try { return localStorage.getItem(KEY) !== '0' } catch { return true } }
export const aboutShown = ref(readShown())
export function setAboutShown(on: boolean) {
  aboutShown.value = on
  try { localStorage.setItem(KEY, on ? '1' : '0') } catch { /* private window: for this visit only */ }
}
// showAbout is what tapping a conversation's name does
export const aboutPath = (kind: string, id: number | string) => `/messages/about/${kind}/${id}`
export function showAbout(router: Router, kind: string, id: number | string) {
  if (aboutFits.value) setAboutShown(!aboutShown.value)
  else void router.push(aboutPath(kind, id))
}
