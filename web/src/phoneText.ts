// How a store's pages show a number (docs/PHONE_CHECK_DESIGN.md §9): one of
// the store's own country as it is dialled there (0966 802 9171), one of
// another country with its code and whose it is (+86 138 0013 8000 · 中国号码).
// The platform's pages and the customer's own show every number with its code
// (prettyPhone in dial.ts). Light: no libphonenumber.
import { countryName, localPhone, phoneCountryOf, prettyPhone } from './dial'
import { extend, intlTag, t } from './i18n'
import { storeCountry } from './session'

extend({ 'ph.of': ['{country}号码', '{country} number'], 'ph.ext': ['转 {ext}', 'ext. {ext}'] })

// home is the store's country; '' (the platform) shows the code always.
export function shopPhone(p: string | null | undefined, home: string = storeCountry()): string {
  if (!p) return ''
  if (!p.startsWith('+')) return p // not a number kept whole (a delivery platform's, as it came)
  const local = home ? localPhone(p, home) : ''
  if (local) return local
  const cc = phoneCountryOf(p)
  return home && cc ? `${prettyPhone(p)} · ${t('ph.of', { country: countryName(cc, intlTag()) })}` : prettyPhone(p)
}
