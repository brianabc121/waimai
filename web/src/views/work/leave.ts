// Before a rider signs out: what their phone still keeps goes to the store
// first, as the rider still signed in. The steps taken without signal go
// before the door photos, whose deliveries the server otherwise does not
// know to be at the door yet: a photo sent first was refused, and deleted
// for good (review d70f746 F02-1). It takes a few seconds at most, with a
// word on the page (F02-6), and asks before a photo is lost.
import { t } from '../../i18n'
import { notice } from '../../zawgyi'
import { later, sendRest } from './laterPhoto'
import { sendAll, useQueue } from './offline'
import { within } from './within'
import './strings'

// signed out: nothing more is sent in their name (session.ts)
export { dropQueue } from './offline'

export const LEAVE_MS = 8000

export async function beforeSignOut(user: number): Promise<boolean> {
  useQueue(user)
  const off = notice(t('wk.leave_sending'), LEAVE_MS + 1000)
  let refused: { no: string; message: string }[] = []
  try {
    await within(LEAVE_MS, (async () => { refused = await sendAll(); await sendRest() })())
  } finally { off() }
  // a step the server would not take is said here: there is no page to say it on afterwards
  if (refused.length) window.alert(refused.map(r => t('wk.op_refused', { no: r.no, why: r.message })).join('\n'))
  return !later.ids.length || window.confirm(t('wk.leave_photos', { n: later.ids.length }))
}
