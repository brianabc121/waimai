// The one outbox of the groups in this tab (groupOut.ts).
import { groupOut } from './groupOut'
import { account, touched } from './local'

export const outbox = groupOut({ now: () => Date.now(), sleep: ms => new Promise(r => window.setTimeout(r, ms)), account, touched })
