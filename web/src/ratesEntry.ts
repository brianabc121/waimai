// Whether the ways into 汇率 show for the customer's country (HL44, HL47),
// for pages that do not load the rates page's texts: the same board the page
// reads (so the browser's cache serves both), asked only for entry_on.
import { get } from './api'
import { locale } from './i18n'
import { mallCountry } from './mall'
import { plaza } from './plaza'

let asked: Promise<boolean> | null = null, askedFor = ''
export function ratesEntryOn(): Promise<boolean> {
  let cc = ''
  try { cc = localStorage.getItem('rates_country') || '' } catch { /* a private window */ }
  const p = new URLSearchParams()
  if (cc || mallCountry()) p.set('country', cc || mallCountry())
  else if (plaza.city) p.set('plaza', String(plaza.city))
  const q = p.toString() + '&lang=' + encodeURIComponent(locale.value)
  if (!asked || askedFor !== q) {
    askedFor = q
    asked = get<{ entry_on: boolean }>('/rates/board?' + q).then(b => b.entry_on !== false, () => true)
  }
  return asked
}
