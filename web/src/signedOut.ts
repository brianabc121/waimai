// What a page of the site keeps for the one signed in (a video on its way,
// what was being written) does not stay for the next person on a shared
// device: signing out goes to another page without loading the site again,
// so whoever keeps something says here how it goes (review d70f746 F22-14).
export type SignedOutWho = 'customer' | 'staff'
const gone = new Set<(who: SignedOutWho) => void>()
export function onSignedOut(f: (who: SignedOutWho) => void) { gone.add(f) }
export function signedOut(who: SignedOutWho) {
  for (const f of gone) { try { f(who) } catch { /* the others go all the same */ } }
}
// ofWho says whose something is by the address it is sent to: a customer's
// own pages are under /customer, everything else is the staff's.
export const ofWho = (base: string): SignedOutWho => base.startsWith('/customer') ? 'customer' : 'staff'
