// Whether a page is shown in the right half of the messages on an iPad or a
// computer (docs/IM_UX_DESIGN.md §5.10): the inbox is on the left and the red
// bar above, so the page leaves out its own bar and its way back.
import { inject, ref, type InjectionKey, type Ref } from 'vue'

export const IN_PANE: InjectionKey<Ref<boolean>> = Symbol('in-pane')
export const inPane = (): Ref<boolean> => inject(IN_PANE, ref(false))
