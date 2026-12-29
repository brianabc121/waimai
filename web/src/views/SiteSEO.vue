<script setup lang="ts">
// "店铺链接 → 搜索引擎" (docs/SEO_DESIGN.md §13.1, 效果图 06): how complete the
// store's details are, each with why it matters for search and where to fix
// it; what a search result looks like in each language search engines are
// given; the link and the details for the store's Google Business Profile;
// its pages elsewhere (written into its structured data); where its
// customers came from in the last 30 days; "AI 助手来过" (docs/GEO_DESIGN.md
// §9.3): the AIs that opened the page for a customer, the visits and orders
// AI assistants sent; "AI 读到的本店资料" (§9.2): the glance and the facts
// the page says, in each language; "让更多地方提到你" (§9.5).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import QRCode from 'qrcode'
import { getKept, put } from '../api'
import { aiName, readerName } from '../aiNames'
import { extend, t } from '../i18n'
import { latest } from '../retry'
import { LANGS } from '../langs'
import { session } from '../session'
import KeptAt from './KeptAt.vue'

extend({
  'sx.done': ['资料完整度', 'How complete your store is'],
  'sx.done_n': ['{a} / {b} 项', '{a} of {b}'],
  'sx.c.pictures': ['封面图和店铺头像', 'Cover picture and logo'],
  'sx.c.pictures_w': ['搜索结果和分享卡片会用到这两张图', 'Search results and shared links show them'],
  'sx.c.place': ['店铺位置（地图上的点）', 'Where the store is (a point on the map)'],
  'sx.c.place_w': ['顾客搜“附近”时，搜索引擎按位置找店', 'Searches for "near me" go by where the store is'],
  'sx.c.hours_phone': ['营业时间和电话', 'Opening hours and phone'],
  'sx.c.hours_phone_w': ['会写进搜索引擎读的店铺资料里', 'They go into the details search engines read'],
  'sx.c.name_en': ['英文店名', 'Store name in English'],
  'sx.c.name_en_w': ['不会中文的顾客用英文搜你', 'Customers who read no Chinese search in English'],
  'sx.c.items': ['商品目录至少 10 个商品（现在 {n} 个）', 'At least 10 products (now {n})'],
  'sx.c.items_w': ['商品名会被搜到，太少的页面不容易排上去', 'Product names are searched for; a thin page ranks low'],
  'sx.c.intro': ['店铺简介 30 字以上', 'A store introduction of 30 characters or more'],
  'sx.c.intro_w': ['简介会出现在搜索结果的描述里，写清楚你卖什么、有什么特色', 'It shows under your name in search results: say what you sell and what is special'],
  'sx.c.item_pics': ['商品图片比例 ≥ 60%（现在 {n}%）', 'Pictures on 60% of products or more (now {n}%)'],
  'sx.c.item_pics_w': ['有图的商品会进图片搜索，也更容易被点开', 'Products with pictures show in image search and get more clicks'],
  'sx.c.same_as': ['其他主页（至少填一个）', 'Another page of yours (at least one)'],
  'sx.c.same_as_w': ['帮搜索引擎认出这是同一家店', 'Helps search engines tell it is the same store'],
  'sx.c.open': ['开始营业', 'Open for business'],
  'sx.c.open_w': ['筹备中的店不会被搜索引擎收录', 'Search engines do not list a store that has not opened'],
  'sx.c.staff_langs': ['店员会说的语言', 'Languages your staff speak'],
  'sx.c.staff_langs_w': ['顾客常问 AI“哪家店员会说中文”，填了才答得上', 'Customers ask AI “where do staff speak Chinese”: it can answer once you say'],
  'sx.c.features': ['本店特色（至少选 1 个，或勾“以上都没有”）', 'What your store has (at least one, or “None of these”)'],
  'sx.c.features_w': ['清真、素食、包厢、停车这些，AI 会拿来回答“哪里有……”', 'Halal, vegetarian, private rooms, parking: AI uses them to answer “where is there …”'],
  'sx.c.payment': ['付款方式（至少开一种）', 'Payment methods (at least one)'],
  'sx.c.payment_w': ['AI 会被问“能不能用 GCash 付”', 'AI is asked “can I pay with GCash”'],
  'sx.c.item_desc': ['商品描述比例 ≥ 50%（现在 {n}%）', 'Descriptions on 50% of products or more (now {n}%)'],
  'sx.c.item_desc_w': ['顾客问“有没有不辣的”“有没有素的”，AI 要看描述才知道', 'For “anything not spicy” or “anything vegetarian”, AI reads the descriptions'],
  'sx.fix': ['去填写', 'Fix it'],
  'sx.read': ['AI 读到的本店资料', 'What AI reads about your store'],
  'sx.read_hint': ['这段话按你的资料自动生成，店铺页面上也有，搜索引擎和 AI 读的就是它；改了资料，几分钟后它们就会收到通知。', 'Made from your details and shown on your page: this is what search engines and AI read. When you change your details, they are told within minutes.'],
  'sx.more': ['让更多地方提到你', 'Get mentioned in more places'],
  'sx.more_sub': ['AI 推荐店铺时，也看别的网站怎么说你', 'AI also looks at what other sites say about you'],
  'sx.more_1': ['Google 商家资料：按上面的步骤把点餐链接放进去', 'Google Business Profile: put your order link in, as above'],
  'sx.more_2': ['请顾客在 Google 地图上写评价：把评价链接贴在下面，打印二维码放在桌上或贴在外卖袋上', 'Ask customers for a Google Maps review: paste your review link below and print the QR code for tables or bags'],
  'sx.more_2_warn': ['不能用优惠、赠品换评价，Google 不允许。', 'Never give discounts or gifts for reviews: Google does not allow it.'],
  'sx.more_3': ['在 Facebook、Instagram、小红书、抖音发帖时带上店名和点餐链接', 'Name your store and add your order link when you post on Facebook, Instagram, Xiaohongshu or Douyin'],
  'sx.more_4': ['本地华人社群（Facebook 群、微信群）的介绍里放上点餐链接', 'Put your order link in the about text of local community groups (Facebook, WeChat)'],
  'sx.more_5': ['店名、地址、电话、营业时间在各处保持一致', 'Keep your name, address, phone and hours the same everywhere'],
  'sx.review_link': ['Google 评价链接', 'Google review link'],
  'sx.review_qr': ['下载二维码', 'Download QR code'],
  'sx.preview': ['在搜索结果里大概的样子', 'How a search result looks'],
  'sx.preview_hint': ['标题和描述按你的资料自动生成；改了店名、简介、营业时间，几分钟后搜索引擎就会收到通知。实际显示由搜索引擎决定。', 'The title and description come from your details; when you change them, search engines are told within minutes. What they show is up to them.'],
  'sx.not_listed': ['这家店现在不会被收录（筹备中或已停用）', 'This store is not listed now (not open yet, or stopped)'],
  'sx.gbp': ['Google 商家资料', 'Google Business Profile'],
  'sx.gbp_sub': ['顾客在 Google 地图上看到你的地方', 'Where customers find you on Google Maps'],
  'sx.gbp_intro': ['把“在线点餐”和“菜单”按钮指向你的点餐页，顾客在地图上就能直接下单：', 'Point its "Order online" and "Menu" buttons at your page, and customers order straight from the map:'],
  'sx.gbp_1': ['打开 Google 商家资料，点“编辑资料”', 'Open your Google Business Profile and choose "Edit profile"'],
  'sx.gbp_2': ['找到“在线点餐”，点“添加链接”，粘贴上面的网址，设为首选', 'Under "Order online", add a link, paste the address above and make it preferred'],
  'sx.gbp_3': ['“菜单”链接也填同一个网址', 'Use the same address for the "Menu" link'],
  'sx.gbp_4': ['核对店名、地址、电话、营业时间和下面一致', 'Check the name, address, phone and hours match the line below'],
  'sx.gbp_open': ['打开 Google 商家资料', 'Open Google Business Profile'],
  'sx.gbp_book_intro': ['你的店接受在线预约：把 Google 商家资料里的“预约”链接指向预约页，顾客在地图上就能直接约时间：', 'Your store takes bookings online: point the profile\'s "Bookings" link at your booking page, and customers book straight from the map:'],
  'sx.gbp_book_step': ['在“编辑资料”里找到“预约”（预约链接），点“添加链接”，粘贴上面的预约网址，设为首选', 'In "Edit profile", find "Bookings" (appointment links), add a link, paste the booking address above and make it preferred'],
  'sx.others': ['苹果地图（Apple Business Connect）、Bing 地点、Facebook 主页', 'Apple Maps (Apple Business Connect), Bing Places, Facebook Page'],
  'sx.others_hint': ['在这些平台上也填同一个网址：', 'Use the same address on these too:'],
  'sx.copy': ['复制', 'Copy'],
  'sx.copied': ['已复制', 'Copied'],
  'sx.same_as': ['其他主页', 'Your other pages'],
  'sx.same_as_sub': ['可选，帮助搜索引擎认出是同一家店', 'Optional: helps search engines tell it is the same store'],
  'sx.s.facebook': ['Facebook', 'Facebook'],
  'sx.s.instagram': ['Instagram', 'Instagram'],
  'sx.s.tiktok': ['TikTok', 'TikTok'],
  'sx.s.google_maps': ['Google 地图链接', 'Google Maps link'],
  'sx.save': ['保存', 'Save'],
  'sx.saved': ['已保存', 'Saved'],
  'sx.bad': ['这个网址不是 {what} 的网址', 'That is not a {what} address'],
  'sx.from': ['顾客从哪里来（近 30 天的订单）', 'Where customers came from (orders, last 30 days)'],
  'sx.from_hint': ['从顾客打开点餐页的那一刻判断：搜索引擎、Google 商家资料的按钮、社交软件和聊天软件里的链接，其余算直接打开。', 'Judged when the customer opened your page: a search engine, your Google Business Profile, a link in a social or chat app; anything else counts as direct.'],
  'sx.f.search': ['搜索引擎', 'Search engines'],
  'sx.f.gbp': ['Google 商家资料', 'Google Business Profile'],
  'sx.f.social': ['社交和聊天软件', 'Social and chat apps'],
  'sx.f.direct': ['直接打开', 'Direct'],
  'sx.f.ai': ['AI 助手', 'AI assistants'],
  'sx.ai': ['AI 助手来过', 'AI assistants came by'],
  'sx.ai_sub': ['近 30 天', 'Last 30 days'],
  'sx.ai_reads': ['次 AI 替顾客打开了本店页面', 'times an AI opened your page for a customer'],
  'sx.ai_visits': ['次从 AI 点进来', 'visits from an AI'],
  'sx.ai_orders': ['单从 AI 来的订单', 'orders from an AI'],
  'sx.ai_by': ['替顾客打开的：{list}', 'Opened for customers by: {list}'],
  'sx.ai_n': ['{v} 次 · {o} 单', '{v} visits · {o} orders'],
  'sx.ai_hint': ['顾客问 ChatGPT、Perplexity、Gemini 等 AI“附近有什么好吃的”时，AI 会打开和引用本店页面，顾客也会从 AI 的回答直接点进来下单。“资料完整度”里的各项越完整，越容易被 AI 推荐。', 'When customers ask ChatGPT, Perplexity, Gemini or another AI “what is good to eat near me”, the AI opens and quotes your page, and customers come straight from its answer to order. The more complete the items under “How complete your store is”, the more often AI recommends you.'],
  'sx.m': ['在 AI 回答里被提到', 'Named in AI answers'],
  'sx.m_sub': ['平台每周抽查，近 {n} 周', 'Checked weekly by the platform, last {n} weeks'],
  'sx.m_q': ['问题', 'Question'],
  'sx.m_named': ['提到本店', 'Named you'],
  'sx.m_weeks': ['{a} / {b} 周', '{a} of {b} weeks'],
  'sx.m_never': ['没有', 'Not yet'],
  'sx.m_said': ['AI 是这样说的：', 'What the AI said:'],
  'sx.m_none': ['最近几周平台还没问到本店所在城市的问题。', 'The platform has not asked about your city in the last few weeks.'],
  'sx.m_hint': ['平台每周日用能联网的 AI 问一遍这些问题，点一行看 AI 怎么说本店。AI 每次回答都会变，看几周的趋势就好；把“资料完整度”补完整、请顾客写评价，被提到的机会更大。', 'Every Sunday the platform asks these questions of an AI that searches the web; tap a row to see what it said about you. Answers change each time, so look at the trend over weeks. Completing “How complete your store is” and getting reviews make you more likely to be named.'],
  'sx.ai_none': ['近 30 天还没有 AI 来过。把“资料完整度”里的各项补完整，AI 更容易读懂和推荐本店。', 'No AI came by in the last 30 days. Complete the items under “How complete your store is”: AI then understands and recommends your store more easily.'],
})

interface Check { key: string; ok: boolean; n?: number }
interface Preview { lang: string; title: string; url: string; description: string; listed: boolean; glance: string; facts: { label?: string; text: string }[] }
interface SEOTab {
  brands: { id: number; name: string; main: boolean }[]; brand_id: number; home: string; listed: boolean
  checks: Check[]; previews: Preview[]; gbp: string; book?: string; nap: string; same_as: Record<string, string>; from: Record<string, number>
  ai: { reads: number; reads_by: Record<string, number>; visits: number; orders: number; sources: { ai: string; visits: number; orders: number }[] }
  // "在 AI 回答里被提到" (docs/GEO_DESIGN.md §8.5), null while the platform's check is off
  mentions: { weeks: number; rows: { question: string; lang: string; asked: number; named: number; quote?: string }[] } | null
}

const KEYS = ['facebook', 'instagram', 'tiktok', 'google_maps'] as const
const PH: Record<string, string> = { facebook: 'https://www.facebook.com/…', instagram: 'https://www.instagram.com/…',
  tiktok: 'https://www.tiktok.com/@…', google_maps: 'https://maps.app.goo.gl/…' }
// where each line is fixed (docs/SEO_DESIGN.md §13.1)
const FIX: Record<string, string> = { pictures: '/merchant/settings#set-pictures', place: '/merchant/settings', hours_phone: '/merchant/settings',
  name_en: '/merchant/settings', items: '/merchant/menu', intro: '/merchant/settings', item_pics: '/merchant/menu', open: '/merchant/start',
  staff_langs: '/merchant/settings', features: '/merchant/settings', payment: '/merchant/settings', item_desc: '/merchant/menu' }

const base = `/merchant/branches/${session.branchId}`
const tab = ref<SEOTab | null>(null)
const error = ref(''), saved = ref(false), busy = ref(false), copied = ref('')
// when what is shown was worked out (KeptAt.vue)
const keptAt = ref(''), loading = ref(false)
const lang = ref('')
const brand = ref(0)
const same = reactive<Record<string, string>>({})
// what was read last, and of which brand: a field that differs is being
// written, and a refresh leaves it (review bea0966 F02+F03+F04-7)
let read: Record<string, string> = {}, readOf = 0

const done = computed(() => tab.value?.checks.filter(c => c.ok).length ?? 0)
const shown = computed(() => tab.value?.previews.find(p => p.lang === lang.value) ?? tab.value?.previews[0])
const fromTotal = computed(() => Object.values(tab.value?.from ?? {}).reduce((a, b) => a + b, 0))
const langName = (l: string) => LANGS.find(x => x.code === l)?.name ?? l
const aiTop = computed(() => Math.max(1, ...(tab.value?.ai.sources.map(s => s.visits) ?? [])))
const readers = computed(() => Object.entries(tab.value?.ai.reads_by ?? {}).sort((a, b) => b[1] - a[1])
  .map(([bot, n]) => readerName(bot) + ' ' + n).join(' · '))

// only the last ask counts: a refresh of the brand before, come late, took
// the page back to it (review bea0966 F02+F03+F04-12)
const loads = latest()
// had: what the fields held when they were saved, in place of what was read
async function load(fresh = false, had = read) {
  const mine = loads.next()
  error.value = ''; loading.value = true
  try {
    const { data: v, at } = await getKept<SEOTab>(`${base}/seo` + (brand.value ? `?brand=${brand.value}` : ''), fresh)
    if (!mine()) return
    tab.value = v; keptAt.value = at
    brand.value = v.brand_id
    const now: Record<string, string> = {}
    for (const k of KEYS) {
      now[k] = v.same_as[k] ?? ''
      if (readOf !== v.brand_id || (same[k] ?? '') === (had[k] ?? '')) same[k] = now[k]
    }
    read = now; readOf = v.brand_id
    if (!v.previews.some(p => p.lang === lang.value)) lang.value = v.previews[0]?.lang ?? ''
  } catch (e) { if (mine()) error.value = (e as Error).message }
  if (mine()) loading.value = false
}
onMounted(() => load())
watch(brand, (b, was) => { if (was && b !== was) void load() })

async function saveSame() {
  busy.value = true; error.value = ''; saved.value = false
  const of = brand.value, sent = { ...same }
  try {
    await put(`${base}/seo/same-as`, { brand_id: of, same_as: sent })
    // the addresses as saved (https), and the check ticked
    await load(true, brand.value === of ? sent : read)
    saved.value = true
    setTimeout(() => { saved.value = false }, 2000)
  } catch (e) {
    const m = (e as Error).message
    const k = KEYS.find(x => m.includes(x))
    error.value = k ? t('sx.bad', { what: t('sx.s.' + k) }) : m
  }
  busy.value = false
}
async function copy(s: string, k: string) {
  try { await navigator.clipboard.writeText(s); copied.value = k; setTimeout(() => { copied.value = '' }, 2000) } catch { /* shown anyway */ }
}
const checkName = (c: Check) => t('sx.c.' + c.key, { n: c.n ?? 0 })

// the review link's QR code: made here, kept nowhere
const review = ref('')
const reviewQR = ref('')
watch(review, async u => { reviewQR.value = /^https?:\/\/\S+$/.test(u) ? await QRCode.toDataURL(u, { width: 480, margin: 1 }).catch(() => '') : '' })
// the mention whose sentence is open
const said = ref(-1)
const shortURL = (u: string) => u.replace(/^https?:\/\//, '').replace(/\/$/, '').replace(/\//g, ' › ')
</script>

<template>
  <div class="stack" data-testid="site-seo">
    <div v-if="error" class="banner bad" data-testid="sx-error">{{ error }}</div>
    <div v-if="tab && tab.brands.length > 1" class="ox-chips" data-testid="sx-brands">
      <button v-for="b in tab.brands" :key="b.id" type="button" :class="{ on: brand === b.id }" @click="brand = b.id">{{ b.name }}</button>
    </div>
    <div v-if="!tab && !error" class="muted">{{ t('loading') }}</div>
    <KeptAt v-if="tab" :at="keptAt" :busy="loading" style="justify-content:flex-end" @refresh="load(true)" />
    <div v-if="tab" class="sx-cols">
      <div class="stack">
        <section class="ox-panel" data-testid="sx-checks">
          <div class="ox-panel-h"><h2>{{ t('sx.done') }}</h2><span class="muted small">{{ t('sx.done_n', { a: done, b: tab.checks.length }) }}</span></div>
          <div class="sx-bar"><i :style="{ width: (done * 100 / tab.checks.length) + '%' }"></i></div>
          <div v-for="c in tab.checks" :key="c.key" class="sx-check" :class="{ ok: c.ok }" :data-key="c.key" :data-ok="c.ok || undefined">
            <span class="sx-dot">{{ c.ok ? '✓' : '!' }}</span>
            <div class="grow" style="min-width:0"><div>{{ checkName(c) }}</div>
              <div v-if="!c.ok" class="small muted">{{ t('sx.c.' + c.key + '_w') }}</div></div>
            <router-link v-if="!c.ok && FIX[c.key]" :to="FIX[c.key]" class="small sx-fix">{{ t('sx.fix') }} ›</router-link>
          </div>
        </section>
        <section class="ox-panel" data-testid="sx-preview">
          <div class="ox-panel-h"><h2>{{ t('sx.preview') }}</h2></div>
          <div v-if="!tab.listed" class="banner warn small">{{ t('sx.not_listed') }}</div>
          <div class="ox-chips" style="margin-bottom:10px">
            <button v-for="p in tab.previews" :key="p.lang" type="button" :class="{ on: shown?.lang === p.lang }" :data-lang="p.lang" @click="lang = p.lang">{{ langName(p.lang) }}</button>
          </div>
          <div v-if="shown" class="sx-serp" data-testid="sx-serp">
            <div class="sx-site"><span class="sx-fav">{{ (tab.brands.find(b => b.id === brand)?.name || '?').slice(0, 1) }}</span>
              <div style="min-width:0"><div class="small">{{ tab.brands.find(b => b.id === brand)?.name }}</div>
                <div class="small muted sx-url">{{ shortURL(shown.url) }}</div></div></div>
            <div class="sx-title" data-testid="sx-title">{{ shown.title }}</div>
            <div class="small sx-desc">{{ shown.description }}</div>
          </div>
          <p class="small muted" style="margin:8px 0 0">{{ t('sx.preview_hint') }}</p>
        </section>
        <section v-if="shown" class="ox-panel" data-testid="sx-read">
          <div class="ox-panel-h"><h2>{{ t('sx.read') }}</h2><span class="muted small">{{ langName(shown.lang) }}</span></div>
          <p class="sx-glance" :lang="shown.lang" data-testid="sx-glance">{{ shown.glance }}</p>
          <ul v-if="shown.facts.length" class="sx-facts" :lang="shown.lang">
            <li v-for="(x, i) in shown.facts" :key="i"><b v-if="x.label">{{ x.label }}</b> {{ x.text }}</li>
          </ul>
          <p class="small muted" style="margin:8px 0 0">{{ t('sx.read_hint') }}</p>
        </section>
        <section class="ox-panel stack" data-testid="sx-more">
          <div class="ox-panel-h" style="margin:0"><h2>{{ t('sx.more') }}</h2><span class="muted small">{{ t('sx.more_sub') }}</span></div>
          <ol class="sx-steps">
            <li>{{ t('sx.more_1') }}</li>
            <li>{{ t('sx.more_2') }} <b class="sx-warn">{{ t('sx.more_2_warn') }}</b></li>
            <li>{{ t('sx.more_3') }}</li>
            <li>{{ t('sx.more_4') }}</li>
            <li>{{ t('sx.more_5') }}</li>
          </ol>
          <label class="sx-field"><span class="muted">{{ t('sx.review_link') }}</span>
            <input v-model.trim="review" type="text" inputmode="url" autocapitalize="off" spellcheck="false" placeholder="https://g.page/r/…" maxlength="300" data-testid="sx-review" /></label>
          <div v-if="reviewQR" class="row" style="gap:12px;align-items:center">
            <img :src="reviewQR" alt="" class="sx-qr" data-testid="sx-review-qr" />
            <a class="btn" :href="reviewQR" download="google-review.png">{{ t('sx.review_qr') }}</a>
          </div>
        </section>
      </div>
      <div class="stack">
        <section class="ox-panel stack" data-testid="sx-gbp">
          <div class="ox-panel-h" style="margin:0"><h2>{{ t('sx.gbp') }}</h2><span class="muted small">{{ t('sx.gbp_sub') }}</span></div>
          <p style="margin:0">{{ t('sx.gbp_intro') }}</p>
          <div class="sx-box"><span class="mono" data-testid="sx-gbp-url">{{ tab.gbp }}</span>
            <button class="btn small" @click="copy(tab.gbp, 'gbp')">{{ copied === 'gbp' ? t('sx.copied') : t('sx.copy') }}</button></div>
          <ol class="sx-steps"><li v-for="i in 4" :key="i">{{ t('sx.gbp_' + i) }}</li></ol>
          <template v-if="tab.book">
            <!-- a store that takes bookings: the profile's booking link (docs/BOOKING_DESIGN.md §13) -->
            <p style="margin:0">{{ t('sx.gbp_book_intro') }}</p>
            <div class="sx-box"><span class="mono" data-testid="sx-book-url">{{ tab.book }}</span>
              <button class="btn small" @click="copy(tab.book, 'book')">{{ copied === 'book' ? t('sx.copied') : t('sx.copy') }}</button></div>
            <p class="small muted" style="margin:0">{{ t('sx.gbp_book_step') }}</p>
          </template>
          <div class="sx-box"><span class="mono">{{ tab.nap }}</span>
            <button class="btn small" @click="copy(tab.nap, 'nap')">{{ copied === 'nap' ? t('sx.copied') : t('sx.copy') }}</button></div>
          <div><a class="btn primary" href="https://business.google.com/" target="_blank" rel="noopener">{{ t('sx.gbp_open') }}</a></div>
          <details><summary class="small">{{ t('sx.others') }}</summary>
            <p class="small muted">{{ t('sx.others_hint') }}</p>
            <ul class="small"><li><a href="https://businessconnect.apple.com/" target="_blank" rel="noopener">Apple Business Connect</a></li>
              <li><a href="https://www.bingplaces.com/" target="_blank" rel="noopener">Bing Places</a></li>
              <li><a href="https://www.facebook.com/business/help/" target="_blank" rel="noopener">Facebook</a></li></ul>
          </details>
        </section>
        <form class="ox-panel stack" data-testid="sx-same" @submit.prevent="saveSame">
          <div class="ox-panel-h" style="margin:0"><h2>{{ t('sx.same_as') }}</h2><span class="muted small">{{ t('sx.same_as_sub') }}</span></div>
          <label v-for="k in KEYS" :key="k" class="sx-field"><span class="muted">{{ t('sx.s.' + k) }}</span>
            <input v-model.trim="same[k]" type="text" inputmode="url" autocapitalize="off" spellcheck="false" :placeholder="PH[k]" maxlength="300" :data-testid="'sx-' + k" /></label>
          <div class="row" style="justify-content:flex-end;gap:8px;align-items:center">
            <span v-if="saved" class="small ok" data-testid="sx-saved">{{ t('sx.saved') }}</span>
            <button class="btn primary" :disabled="busy" data-testid="sx-save">{{ t('sx.save') }}</button></div>
        </form>
        <section class="ox-panel" data-testid="sx-ai">
          <div class="ox-panel-h"><h2>{{ t('sx.ai') }}</h2><span class="muted small">{{ t('sx.ai_sub') }}</span></div>
          <div class="sx-ai">
            <div><b data-testid="sx-ai-reads">{{ tab.ai.reads }}</b><span>{{ t('sx.ai_reads') }}</span></div>
            <div><b data-testid="sx-ai-visits">{{ tab.ai.visits }}</b><span>{{ t('sx.ai_visits') }}</span></div>
            <div><b data-testid="sx-ai-orders">{{ tab.ai.orders }}</b><span>{{ t('sx.ai_orders') }}</span></div>
          </div>
          <p v-if="readers" class="small muted" style="margin:8px 0 0">{{ t('sx.ai_by', { list: readers }) }}</p>
          <div v-for="s in tab.ai.sources" :key="s.ai" class="sx-from sx-ai-src" :data-ai="s.ai">
            <span>{{ aiName(s.ai) }}</span><span class="sx-meter"><i :style="{ width: (s.visits * 100 / aiTop) + '%' }"></i></span>
            <b>{{ t('sx.ai_n', { v: s.visits, o: s.orders }) }}</b></div>
          <p class="small muted" style="margin:8px 0 0">{{ tab.ai.reads || tab.ai.visits || tab.ai.orders ? t('sx.ai_hint') : t('sx.ai_none') }}</p>
        </section>
        <section v-if="tab.mentions" class="ox-panel" data-testid="sx-mentions">
          <div class="ox-panel-h"><h2>{{ t('sx.m') }}</h2><span class="muted small">{{ t('sx.m_sub', { n: tab.mentions.weeks }) }}</span></div>
          <p v-if="!tab.mentions.rows.length" class="small muted" style="margin:0" data-testid="sx-m-none">{{ t('sx.m_none') }}</p>
          <template v-else>
            <div class="sx-m sx-m-h small muted"><span>{{ t('sx.m_q') }}</span><span>{{ t('sx.m_named') }}</span></div>
            <template v-for="(m, i) in tab.mentions.rows" :key="m.question">
              <button type="button" class="sx-m" :class="{ open: said === i }" :disabled="!m.quote" :aria-expanded="said === i" data-testid="sx-m-row"
                @click="said = said === i ? -1 : i">
                <span :lang="m.lang">{{ m.question }}</span>
                <span class="sx-pill" :class="{ no: !m.named }" data-testid="sx-m-weeks">{{ m.named ? t('sx.m_weeks', { a: m.named, b: m.asked }) : t('sx.m_never') }}</span>
              </button>
              <div v-if="said === i && m.quote" class="sx-said small" data-testid="sx-m-quote"><b>{{ t('sx.m_said') }}</b><span>{{ m.quote }}</span></div>
            </template>
          </template>
          <p class="small muted" style="margin:8px 0 0">{{ t('sx.m_hint') }}</p>
        </section>
        <section class="ox-panel" data-testid="sx-from">
          <div class="ox-panel-h"><h2>{{ t('sx.from') }}</h2></div>
          <div v-for="k in ['search', 'gbp', 'social', 'ai', 'direct']" :key="k" class="sx-from" :data-from="k">
            <span>{{ t('sx.f.' + k) }}</span><span class="sx-meter"><i :style="{ width: fromTotal ? ((tab.from[k] ?? 0) * 100 / fromTotal) + '%' : '0' }"></i></span>
            <b>{{ tab.from[k] ?? 0 }}</b></div>
          <p class="small muted" style="margin:8px 0 0">{{ t('sx.from_hint') }}</p>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sx-cols { display: grid; grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr); gap: 14px; align-items: start; }
.sx-bar { height: 8px; background: #efe6da; border-radius: 99px; overflow: hidden; margin: 0 0 6px; }
.sx-bar i { display: block; height: 100%; background: #1f7a4d; border-radius: 99px; }
.sx-check { display: flex; gap: 10px; align-items: flex-start; padding: 10px 0; border-top: 1px solid var(--line); }
.sx-dot { flex: none; width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; font-weight: 700;
  background: #fdf0d8; color: #b7791f; }
.sx-check.ok .sx-dot { background: #e3f3ea; color: #1f7a4d; }
.sx-fix { color: var(--brand); white-space: nowrap; }
.sx-serp { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; background: #fff; }
.sx-site { display: flex; gap: 10px; align-items: center; margin-bottom: 6px; }
.sx-fav { flex: none; width: 28px; height: 28px; border-radius: 50%; background: #f6e7c8; display: grid; place-items: center; font-weight: 700; }
.sx-url { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sx-title { color: #1a0dab; font-size: 18px; line-height: 1.35; margin-bottom: 4px; }
.sx-desc { color: #4d5156; line-height: 1.55; }
.sx-box { display: flex; gap: 10px; align-items: center; justify-content: space-between; background: #faf6ef; border: 1px solid var(--line);
  border-radius: 8px; padding: 8px 10px; }
.sx-box .mono { word-break: break-all; font-size: 13px; }
.sx-steps { margin: 0; padding-inline-start: 20px; display: grid; gap: 4px; }
.sx-field { display: grid; grid-template-columns: 140px minmax(0, 1fr); gap: 10px; align-items: center; }
.sx-from { display: grid; grid-template-columns: 130px minmax(0, 1fr) 40px; gap: 10px; align-items: center; padding: 6px 0; }
.sx-from b { text-align: end; font-variant-numeric: tabular-nums; }
.sx-meter { height: 8px; background: #efe6da; border-radius: 99px; overflow: hidden; }
.sx-meter i { display: block; height: 100%; background: var(--brand); }
.sx-ai { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.sx-ai > div { background: #faf6ef; border-radius: 10px; padding: 10px 12px; display: grid; gap: 2px; }
.sx-ai b { font-size: 22px; font-variant-numeric: tabular-nums; }
.sx-ai span { font-size: 12px; color: var(--muted); line-height: 1.4; }
.sx-ai-src { grid-template-columns: 110px minmax(0, 1fr) auto; }
.sx-glance { margin: 0; line-height: 1.7; background: #faf6ef; border-radius: 10px; padding: 12px 14px; }
.sx-facts { margin: 10px 0 0; padding: 0; list-style: none; display: grid; gap: 6px; font-size: 14px; }
.sx-facts b { font-weight: 600; margin-inline-end: 4px; }
.sx-warn { color: #b7791f; font-weight: 600; }
.sx-qr { width: 120px; height: 120px; border: 1px solid var(--line); border-radius: 8px; }
.sx-m { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 10px; align-items: center; width: 100%; padding: 8px 0;
  border: 0; border-top: 1px solid var(--line); background: none; text-align: start; font: inherit; color: inherit; cursor: pointer; }
.sx-m:disabled { cursor: default; opacity: 1; }
.sx-m-h { border-top: 0; padding-top: 0; cursor: default; }
.sx-m > span:first-child { overflow-wrap: anywhere; }
.sx-pill { white-space: nowrap; font-size: 12px; font-weight: 600; padding: 2px 8px; border-radius: 99px; background: #e3f3ea; color: #1f7a4d; }
.sx-pill.no { background: #f1ece4; color: var(--muted); font-weight: 500; }
.sx-said { display: grid; gap: 2px; background: #faf6ef; border-radius: 8px; padding: 8px 10px; margin: 0 0 8px; line-height: 1.6; }
.sx-ai-src b { font-weight: 500; font-size: 13px; white-space: nowrap; }
@media (max-width: 900px) {
  .sx-cols { grid-template-columns: minmax(0, 1fr); }
  .sx-field { grid-template-columns: minmax(0, 1fr); gap: 4px; }
}
</style>
