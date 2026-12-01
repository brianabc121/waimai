import { reactive } from 'vue'
import { ApiError, get, post, put } from './api'
import { chosen, locale, onLocaleChosen, setLocale, t } from './i18n'
import { signOut } from './retry'
import { isLocale } from './langs'
import { lastAccount, signedIn } from './im/local'

// The logged-in customer (a phone number confirmed by a texted code). One
// account works in every store.
export const customer = reactive<{ loaded: boolean; verified: boolean; phone: string }>({ loaded: false, verified: false, phone: '' })

export async function loadCustomer(force = false): Promise<boolean> {
  if (!customer.loaded || force) {
    let off = false
    const s = await get<{ verified: boolean; phone?: string; lang?: string }>('/customer/session').catch(e => {
      // without signal the account last signed in here stands, so that the
      // chats kept on this device open (docs/IM_UX_DESIGN.md §8); asked again next time
      off = e instanceof ApiError && e.status === 0 && !!lastAccount()
      return off ? { verified: true, phone: lastAccount(), lang: '' } : { verified: false, phone: '', lang: '' }
    })
    Object.assign(customer, { loaded: !off, verified: s.verified, phone: s.phone ?? '' })
    // the chats this device keeps are of this account (docs/IM_UX_DESIGN.md §8)
    if (s.verified && s.phone) signedIn(s.phone)
    // A new phone or browser opens in the language the account chose, unless
    // this browser already has a choice of its own; a choice made here before
    // signing in goes to an account that has none.
    if (s.verified && !chosen.value && isLocale(s.lang)) void setLocale(s.lang)
    else if (s.verified && chosen.value && !s.lang) void put('/customer/lang', { lang: locale.value }).catch(() => null)
  }
  return customer.verified
}

// The signed-in customer's account remembers what they pick.
onLocaleChosen(l => customer.verified ? put('/customer/lang', { lang: l ?? '' }).catch(() => null) : null)

// See session.ts logout: a sign-out the server did not confirm is not one.
export async function customerLogout(): Promise<boolean> {
  if (!(await signOut(() => post('/customer/logout')))) {
    window.alert(t('logout_failed'))
    return false
  }
  Object.assign(customer, { loaded: true, verified: false, phone: '' })
  signedIn('') // the drafts and the chats kept on this device go too
  return true
}

// Where to send someone who has to log in first; they come back to `next`.
export function loginRoute(next: string, slug?: string) {
  return { path: '/account/login', query: { next, ...(slug ? { store: slug } : {}) } }
}

export { prettyPhone } from './dial'
