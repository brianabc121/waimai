// Why the store takes no order now, as the cart bar's button and useCart()
// say it ('' : it does). Ordering in a store's 拼单 it is the run that
// closed, and only once it was read: until then, or while the answer is lost
// and asked for again, it is still loading. The button said "closed" of a run
// that was open to a customer on a poor connection, who then left (review
// d70f746 F15+F16-10).
import { t } from '../../i18n'
import type { ShellApi } from './shell'

export function notTaking(sh: ShellApi): string {
  if (sh.canOrder.value) return ''
  if (sh.soon.value) return t('sf.soon')
  if (sh.lookOnly.value) return t('sf.look_only')
  if (sh.store.value.branch.paused) return t('paused')
  if (sh.run?.code) return sh.run.closed.value || t('loading')
  return t('closed')
}
