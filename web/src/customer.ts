import { reactive } from 'vue'
import { ApiError, get, post, put } from './api'
import { chosen, locale, onLocaleChosen, setLocale, t } from './i18n'
import { signOut } from './retry'
import { isLocale } from './langs'
import { lastAccount, signedIn } from './im/local'
import { NOBODY, signedOut } from './signedOut'

// The logged-in customer (a phone number confirmed by a texted code). One
// account works in every store.
export const customer = reactive<{ loaded: boolean; verified: boolean; phone: string }>({ loaded: false, verified: false, phone: '' })

// The parts of a page that ask at the same time share one request
// (docs/PERFORMANCE_DESIGN.md P16); after a sign-in (force) it is asked anew.
let asking: Promise<boolean> | null = null
export function loadCustomer(force = false): Promise<boolean> {
  if (customer.loaded && !force) return Promise.resolve(customer.verified)
  if (asking && !force) return asking
  const mine: Promise<boolean> = readCustomer(() => asking === mine).finally(() => { if (asking === mine) asking = null })
  return asking = mine
}

// current: no newer request was sent meanwhile; an older answer changes nothing
async function readCustomer(current: () => boolean): Promise<boolean> {
  let off = false
  const s = await get<{ verified: boolean; phone?: string; lang?: string }>('/customer/session').catch(e => {
    // without signal the account last signed in here stands, so that the
    // chats kept on this device open (docs/IM_UX_DESIGN.md §8); asked again next time
    off = e instanceof ApiError && e.status === 0 && !!lastAccount()
    return off ? { verified: true, phone: lastAccount(), lang: '' } : { verified: false, phone: '', lang: '' }
  })
  if (!current()) return asking ?? customer.verified
  Object.assign(customer, { loaded: !off, verified: s.verified, phone: s.phone ?? '' })
  // another account than the one before, whose sign-in ran out: nothing of theirs stays
  if (s.verified && s.phone && lastAccount() && lastAccount() !== s.phone) leaveNothing(s.phone)
  // the chats this device keeps are of this account (docs/IM_UX_DESIGN.md §8)
  if (s.verified && s.phone) signedIn(s.phone)
  // A new phone or browser opens in the language the account chose, unless
  // this browser already has a choice of its own; a choice made here before
  // signing in goes to an account that has none.
  if (s.verified && !chosen.value && isLocale(s.lang)) void setLocale(s.lang)
  else if (s.verified && chosen.value && !s.lang) void put('/customer/lang', { lang: locale.value }).catch(() => null)
  if (s.verified && !off) claimNewsCode()
  return customer.verified
}

// A news passed on that brought someone who then signed up (docs/NEWS_DESIGN.md
// §5.5): the code of the link they came by, kept a week by the news page
// (news.ts keepNewsCode). The server counts it only for an account a day old.
function claimNewsCode() {
  let kept: { code?: string; at?: number } | null = null
  try { kept = JSON.parse(localStorage.getItem('news-came-by') || 'null'); localStorage.removeItem('news-came-by') } catch { return }
  if (!kept?.code || !kept.at || Date.now() - kept.at > 7 * 24 * 3600 * 1000) return
  void post(`/news/shares/${encodeURIComponent(kept.code)}/signup`).catch(() => null)
}

// The signed-in customer's account remembers what they pick.
onLocaleChosen(l => customer.verified ? put('/customer/lang', { lang: l ?? '' }).catch(() => null) : null)

// See session.ts logout: a sign-out the server did not confirm is not one.
export async function customerLogout(): Promise<boolean> {
  if (!(await signOut(() => post('/customer/logout')))) {
    window.alert(t('logout_failed'))
    return false
  }
  customerGone()
  return true
}

// customerGone is the page after a sign-out, and after the account was closed.
export function customerGone() {
  asking = null // an answer still on its way is of before
  Object.assign(customer, { loaded: true, verified: false, phone: '' })
  signedIn('') // the drafts and the chats kept on this device go too
  leaveNothing()
}

// leaveNothing takes away what the next person on a shared device must not
// see: the name the last booking was made in (review R36), a post not sent
// yet and the videos on their way (review d70f746 F22-14); the number the
// login page starts with, what the helper was asked today, and who and where
// the carts of the stores were for (the items stay) (review bea0966 F17+F01-9,
// F31-4); the saved address the marketplace was looked at from, and the links
// of their last orders that checkout used to keep (review 1184f67 F01-3, F01-4).
// `now` is who signed in after them: the number the login page just kept is
// theirs (F01-6).
function leaveNothing(now = '') {
  try {
    const typed = localStorage.getItem('phone')
    for (const k of ['book-name', 'plaza-draft', 'phone', 'hm.fh.day.customer', 'hm.fh.recent.customer']) localStorage.removeItem(k)
    const at = localStorage.getItem('mall_loc') // mall.ts
    if (at) { let a; try { a = JSON.parse(at) } catch { /* not a place */ } if (a?.source === 'address') localStorage.removeItem('mall_loc') }
    for (const k of Object.keys(localStorage)) {
      if (k.startsWith('last-order:')) localStorage.removeItem(k)
      if (!k.startsWith('cart:')) continue
      try { localStorage.setItem(k, JSON.stringify({ ...JSON.parse(localStorage.getItem(k) || '{}'), ...NOBODY })) } catch { localStorage.removeItem(k) }
    }
    if (now && typed === now) localStorage.setItem('phone', typed)
    if (!now) sessionStorage.removeItem('hm.book.draft') // BookView.vue
  } catch { /* private window */ }
  signedOut('customer')
}

// Where to send someone who has to log in first; they come back to `next`.
export function loginRoute(next: string, slug?: string) {
  return { path: '/account/login', query: { next, ...(slug ? { store: slug } : {}) } }
}

export { prettyPhone } from './dial'
