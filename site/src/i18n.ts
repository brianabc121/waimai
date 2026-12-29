// The website's languages (docs/WEBSITE_DESIGN.md §7.2). brian's market is
// Chinese restaurants abroad, so Simplified Chinese comes first and is the
// default; Traditional Chinese is converted from it (npm run hant); English
// is for search engines and partners. More of the system's 12 languages
// (web/src/langs.ts) can be added later with a copy file each.
import { BRAND } from './brand'
import zh from './copy/zh'
import zhHant from './copy/zh-Hant'
import en from './copy/en'
import { madeUpHost } from './standInHosts.mjs'

export type Copy = typeof zh
export const LANGS = ['zh', 'zh-Hant', 'en'] as const
export type Lang = typeof LANGS[number]
export const DEFAULT_LANG: Lang = 'zh'
// BCP 47 tags for <html lang> and hreflang
export const TAG: Record<Lang, string> = { zh: 'zh-Hans', 'zh-Hant': 'zh-Hant', en: 'en' }

const COPY: Record<Lang, Copy> = { zh, 'zh-Hant': zhHant, en }

export const brandName = (l: Lang) => BRAND[l]
export const brandShort = (l: Lang) => BRAND[`${l}Short` as const]

// fill puts the brand and WeChat ID into a text.
export const fill = (l: Lang, s: string) =>
  s.replaceAll('{brand}', brandName(l)).replaceAll('{short}', brandShort(l)).replaceAll('{wechat}', BRAND.wechat)

export function copy(l: Lang): Copy {
  return COPY[l]
}

export const langPaths = () => LANGS.map(lang => ({ params: { lang } }))

// href builds a link inside the site: href('en', 'pricing') -> /en/pricing/
export const href = (l: Lang, path = '') => `/${l}/${path ? path.replace(/^\/|\/$/g, '') + '/' : ''}`

// signupHref is the ordering system's sign-up page, where a restaurant opens
// its store itself (docs/MERCHANT_SIGNUP_DESIGN.md §10.2), in the same language.
export const signupHref = (l: Lang) => atOrder(`/signup?from=site&lang=${encodeURIComponent(l)}`)

// orderHref is a page of the ordering system in the same language: it is on
// another host, which does not see this site's language cookie (codex review
// 979ad91 L2).
export const orderHref = (l: Lang, path = '/') => atOrder(`${path}?lang=${encodeURIComponent(l)}`)

// a page of the ordering system; built without its address (ORDER_URL), the
// path alone, not a made-up host (review bea0966 X1-1)
export const orderAway = madeUpHost(new URL(BRAND.orderUrl).hostname)
const atOrder = (path: string) => orderAway ? path : new URL(path, BRAND.orderUrl).href

// The platform as one organisation (docs/GEO_DESIGN.md §11.2): the same @id
// here and on the marketplace's home page (internal/app/seo_page.go
// platformOrg), with the same names, logo and other pages.
export const orgId = (site: URL) => new URL('/#org', site).href
export function orgLd(l: Lang, site: URL) {
  const names = [BRAND.zh, BRAND.zhShort, BRAND.en]
  return {
    '@type': 'Organization', '@id': orgId(site), name: brandName(l),
    alternateName: names.filter(n => n !== brandName(l)),
    url: new URL('/', site).href,
    ...(orderAway ? {} : { logo: { '@type': 'ImageObject', url: atOrder('/icons/hippo-512.png'), width: 512, height: 512 } }),
    sameAs: [...(orderAway ? [] : [atOrder('/')]), ...BRAND.sameAs],
  }
}
