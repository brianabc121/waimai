// Which country a merchant who opens a store, or resets a password, is most
// likely in: where the browser says, when the platform has stores there;
// otherwise the country with the most stores. A Chinese browser abroad says
// China, which is rarely where the store is.
import { browserCountry, CODES } from '../../dial'
import { mallRegions } from '../../mall'

export async function guessCountry(): Promise<string> {
  const mine = browserCountry()
  const countries = await mallRegions().catch(() => [])
  const c = countries.find(x => x.country_code === mine) ?? [...countries].sort((a, b) => b.stores - a.stores)[0]
  return c?.country_code ?? (CODES[mine] ? mine : 'PH')
}
