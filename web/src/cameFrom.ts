// Where the customer came from this visit (docs/SEO_DESIGN.md §14): a search
// engine, the store's Google Business Profile (its link carries
// utm_medium=gbp), a social network or chat app, an AI assistant (ChatGPT,
// Perplexity, Gemini …, docs/GEO_DESIGN.md §5.1), or straight here (another
// site counts as straight too). Read once, when the visit starts; the order
// carries it. It is not money.
const KEY = 'came_from'
const AI_KEY = 'came_ai'
const searchHost = /(^|\.)(google|bing|yahoo|duckduckgo|yandex|naver|baidu|ecosia|brave|seznam|qwant|coccoc|sogou)\.|googlequicksearchbox/i
const socialHost = /(^|\.)(facebook|fb|instagram|tiktok|twitter|x|t|linkedin|pinterest|youtube|reddit|line|lin|whatsapp|wa|telegram|weixin|wechat|qq|weibo|messenger|zalo|viber|kakao|snapchat|threads|xiaohongshu|xhslink|douyin)\.(com|me|co|net|org|cn|jp|ee|link|vn)$/i
const socialSource = /^(facebook|fb|instagram|ig|tiktok|line|whatsapp|telegram|wechat|messenger|zalo|viber|twitter|x|social|xiaohongshu|douyin)$/

// The AI assistants' sites: the host itself or one under it. The server
// has the same list (internal/app/aisearch.go aiHosts).
const aiHosts: [string, string][] = [
  ['chatgpt.com', 'chatgpt'], ['chat.openai.com', 'chatgpt'],
  ['perplexity.ai', 'perplexity'],
  ['gemini.google.com', 'gemini'], ['bard.google.com', 'gemini'],
  ['copilot.microsoft.com', 'copilot'],
  ['claude.ai', 'claude'],
  ['chat.deepseek.com', 'deepseek'],
  ['doubao.com', 'doubao'],
  ['yuanbao.tencent.com', 'yuanbao'],
  ['kimi.com', 'kimi'], ['kimi.moonshot.cn', 'kimi'],
  ['meta.ai', 'other_ai'], ['grok.com', 'other_ai'], ['chat.mistral.ai', 'other_ai'],
]
// utm_source values that are not a host (ChatGPT writes utm_source=chatgpt.com)
const aiSources: Record<string, string> = {
  chatgpt: 'chatgpt', openai: 'chatgpt', perplexity: 'perplexity', gemini: 'gemini', copilot: 'copilot', bing_copilot: 'copilot',
  claude: 'claude', deepseek: 'deepseek', doubao: 'doubao', yuanbao: 'yuanbao', kimi: 'kimi', meta_ai: 'other_ai', grok: 'other_ai',
  mistral: 'other_ai',
}

function aiOfHost(host: string): string {
  host = host.toLowerCase().replace(/\.$/, '')
  for (const [h, ai] of aiHosts) if (host === h || host.endsWith('.' + h)) return ai
  return ''
}

// aiFrom is the AI assistant a visit came from, by its utm_source and then
// its referrer; '' when none. The Google Business Profile's link is never an AI's.
export function aiFrom(search: string, referrer: string): string {
  const q = new URLSearchParams(search)
  const medium = (q.get('utm_medium') || '').toLowerCase()
  if (medium === 'gbp' || medium === 'organic_gbp') return ''
  const source = (q.get('utm_source') || '').trim().toLowerCase()
  if (source) {
    const ai = aiSources[source] || aiOfHost(source)
    if (ai) return ai
  }
  try { return referrer ? aiOfHost(new URL(referrer).hostname) : '' } catch { return '' }
}

export function cameFromNow(search: string, referrer: string, here: string): string {
  const q = new URLSearchParams(search)
  const source = (q.get('utm_source') || '').toLowerCase(), medium = (q.get('utm_medium') || '').toLowerCase()
  if (medium === 'gbp' || medium === 'organic_gbp') return 'gbp'
  // before the search engines: gemini.google.com is no search
  if (aiFrom(search, referrer)) return 'ai'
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
    if (sessionStorage.getItem(KEY)) return
    const from = cameFromNow(location.search, document.referrer, location.hostname)
    sessionStorage.setItem(KEY, from)
    if (from === 'ai') sessionStorage.setItem(AI_KEY, aiFrom(location.search, document.referrer))
  } catch { /* a private window: nothing kept */ }
}

export function cameFrom(): string {
  try { return sessionStorage.getItem(KEY) || '' } catch { return '' }
}

// cameAI is the AI assistant when cameFrom() is 'ai'.
export function cameAI(): string {
  try { return sessionStorage.getItem(AI_KEY) || '' } catch { return '' }
}
