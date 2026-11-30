// Where the customer came from this visit (docs/SEO_DESIGN.md §14): a search
// engine, the store's Google Business Profile (its link carries
// utm_medium=gbp), a social network or chat app, or straight here (another
// site counts as straight too). Read once, when the visit starts; the order
// carries it. It is not money.
const KEY = 'came_from'
const searchHost = /(^|\.)(google|bing|yahoo|duckduckgo|yandex|naver|baidu|ecosia|brave|seznam|qwant|coccoc|sogou)\.|googlequicksearchbox/i
const socialHost = /(^|\.)(facebook|fb|instagram|tiktok|twitter|x|t|linkedin|pinterest|youtube|reddit|line|lin|whatsapp|wa|telegram|weixin|wechat|qq|weibo|messenger|zalo|viber|kakao|snapchat|threads|xiaohongshu|xhslink|douyin)\.(com|me|co|net|org|cn|jp|ee|link|vn)$/i
const socialSource = /^(facebook|fb|instagram|ig|tiktok|line|whatsapp|telegram|wechat|messenger|zalo|viber|twitter|x|social|xiaohongshu|douyin)$/

export function cameFromNow(search: string, referrer: string, here: string): string {
  const q = new URLSearchParams(search)
  const source = (q.get('utm_source') || '').toLowerCase(), medium = (q.get('utm_medium') || '').toLowerCase()
  if (medium === 'gbp' || medium === 'organic_gbp') return 'gbp'
  if (medium === 'organic' || medium === 'search') return 'search'
  if (medium === 'social' || socialSource.test(source)) return 'social'
  let host = ''
  try { host = referrer ? new URL(referrer).hostname.toLowerCase() : '' } catch { /* not an address */ }
  if (!host || host === here) return 'direct'
  if (/^maps\.google\./.test(host) || host === 'maps.app.goo.gl') return 'gbp'
  if (searchHost.test(host)) return 'search'
  if (socialHost.test(host)) return 'social'
  return 'direct'
}

// noteCameFrom keeps where this visit came from, the first time only.
export function noteCameFrom() {
  try {
    if (!sessionStorage.getItem(KEY)) sessionStorage.setItem(KEY, cameFromNow(location.search, document.referrer, location.hostname))
  } catch { /* a private window: nothing kept */ }
}

export function cameFrom(): string {
  try { return sessionStorage.getItem(KEY) || '' } catch { return '' }
}
