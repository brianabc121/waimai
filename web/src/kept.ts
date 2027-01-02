// The way back to a list that was kept while a page opened from it was read
// (App.vue, docs/POST_PAGE_DESIGN.md §9, §10): what changed there shows in
// the list, which stays where it was; only when one signed in or out
// meanwhile, or listed something, is it read again.
import { onActivated, onDeactivated, onMounted } from 'vue'
import { customer, loadCustomer } from './customer'

const who = () => customer.verified ? customer.phone || 'in' : ''

// fresh: the list takes over what was read since t, when it was left;
// again: it is read anew; made: whether something was listed since
export function onBack(fresh: (t: number) => void, again: () => void, made: (t: number) => boolean = () => false) {
  let left = -1, was = ''
  // known from the start: read only on the page opened, it would look like signing in there
  onMounted(() => { loadCustomer().catch(() => false) })
  onDeactivated(() => { left = performance.now(); was = who() })
  onActivated(() => {
    // the first time it shows it has nothing to come back to
    if (left < 0) return
    if (was !== who() || made(left)) again()
    else fresh(left)
  })
}
