<script setup lang="ts">
// The plaza's channels on the platform's ads page (docs/LISTING_ADS_DESIGN.md
// §9.4, mockup 07): how each category of the directory may be promoted
// (may, proof first, may not, no ads at all; a sub-category goes by the
// stricter of its own and its parent's, TG76), and the proof stores send for
// an entry of a category looked at first (推广先审): yes, holding a year, or
// no with why the store reads. The platform never starts or changes a plan
// for a store (TG98). Below, 二手's categories: a person's 推一推 there may
// be turned off by category (TG77, §20.4). Chinese and English, as the back
// office.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { blob, get, post, put } from '../../api'
import { extend, locale, t } from '../../i18n'
import { catName as marketCat } from '../../market'
import { pager } from '../../pager'
import type { TgItemReview } from '../../tgChannel'
import { clock, dayOf } from '../staff/time'

extend({
  'ad.tgl.cats_hint': ['黄页每个分类能不能推：能推、先看资质（店家交执照或登记证明，平台通过了才出，一年有效）、不能推、不出广告。子分类按它和上一级里更严的那个。改了马上生效。',
    'How each directory category may be promoted: yes, proof first (the store sends its licence or registration and ads show once the platform accepts, for a year), no, or no ads at all. A sub-category goes by the stricter of its own and its parent’s. It takes effect at once.'],
  'ad.tgl.c.cat': ['分类', 'Category'], 'ad.tgl.c.rule': ['能不能推', 'Promotion'], 'ad.tgl.c.note': ['说明（店家看不到）', 'Note (stores do not see it)'], 'ad.tgl.c.when': ['改于', 'Changed'],
  'ad.tgl.r.ok': ['能推', 'Yes'], 'ad.tgl.r.review': ['先看资质', 'Proof first'], 'ad.tgl.r.no': ['不能推', 'No'], 'ad.tgl.r.none': ['不出广告', 'No ads'],
  'ad.tgl.save': ['保存', 'Save'], 'ad.tgl.saved': ['已保存', 'Saved'], 'ad.tgl.only_set': ['只看改过的', 'Only those changed'],
  'ad.tgl.rv_hint': ['店家给“先看资质”分类的条目交的资料：通过了这条就能推，一年有效；不通过要写原因，店家看得到。平台不能替店家开计划。',
    'Proof stores send for an entry of a “proof first” category: accept it and the entry may be promoted for a year; refuse it with why the store reads. The platform never starts a plan for a store.'],
  'ad.tgl.st.asked': ['等看的', 'Waiting'], 'ad.tgl.st.ok': ['通过的', 'Accepted'], 'ad.tgl.st.refused': ['没通过的', 'Refused'],
  'ad.tgl.v.c.when': ['交的时间', 'Sent'], 'ad.tgl.v.c.who': ['商户 · 门店', 'Merchant · store'], 'ad.tgl.v.c.entry': ['条目', 'Entry'],
  'ad.tgl.v.c.files': ['资料', 'Proof'], 'ad.tgl.v.c.state': ['结果', 'Result'],
  'ad.tgl.v.file': ['看第 {n} 张', 'Photo {n}'], 'ad.tgl.v.ok': ['通过', 'Accept'], 'ad.tgl.v.refuse': ['不通过', 'Refuse'],
  'ad.tgl.v.ok_ask': ['通过这条资质？通过后一年内这条可以推。', 'Accept this proof? The entry may be promoted for a year.'],
  'ad.tgl.v.why': ['不通过的原因（必填，店家看得到）', 'Why not (needed; the store reads it)'],
  'ad.tgl.v.until': ['到 {d}', 'Until {d}'], 'ad.tgl.v.none': ['没有这样的资料。', 'Nothing here.'],
  'ad.tgl.e.why': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tgl.mk_h': ['二手分类', 'Second-hand categories'],
  'ad.tgl.mk_hint': ['二手只有个人自己“推一推”。哪个分类不能推，那个分类里推着的马上不出广告，本人看到“这个分类平台不让推”。',
    'In second-hand only people promote their own (推一推). A category turned off stops showing its ads at once, and the person reads that the platform does not let it be promoted.'],
  'ad.tgl.mk.ok': ['能推', 'Yes'], 'ad.tgl.mk.no': ['不能推', 'No'],
})

const props = defineProps<{ part: 'cats' | 'reviews' }>()
const TZ = 'Asia/Manila'
const when = (iso?: string) => iso ? `${dayOf(iso, TZ)} ${clock(iso, TZ)}` : ''
const error = ref(''), notice = ref(''), busy = ref(false)

// ---- the categories' rules ----
interface CatRule { channel: 'yp'; category_id: number; slug: string; parent_id?: number; names?: Record<string, string>; rule: string; note: string; updated_at?: string }
const RULES = ['ok', 'review', 'no', 'none']
const rules = ref<CatRule[]>([])
const edits = reactive<Record<number, { rule: string; note: string }>>({})
const onlySet = ref(false)
const nameOf = (r: CatRule) => (r.names && (r.names[locale.value.startsWith('zh') ? 'zh' : 'en'] || r.names.zh || r.names.en)) || r.slug
async function loadRules() {
  error.value = ''
  try {
    rules.value = (await get<{ rules: CatRule[] }>('/admin/tg/cat-rules')).rules
    for (const r of rules.value) edits[r.category_id] = { rule: r.rule, note: r.note }
  } catch (e) { error.value = (e as Error).message }
}
const shownRules = computed(() => onlySet.value ? rules.value.filter(r => r.rule !== 'ok' || r.updated_at) : rules.value)
const changed = (r: CatRule) => edits[r.category_id] && (edits[r.category_id].rule !== r.rule || edits[r.category_id].note !== r.note)
async function saveRule(r: CatRule) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''
  const sent = { ...edits[r.category_id] }
  try {
    const rows = (await put<{ rules: CatRule[] }>('/admin/tg/cat-rules', { channel: 'yp', category_id: r.category_id, ...sent })).rules
    // what the other rows were changed to and not saved yet stays (review bea0966 F25a-12)
    const open = new Set(rules.value.filter(x => x.category_id !== r.category_id && changed(x)).map(x => x.category_id))
    rules.value = rows
    for (const x of rows) if (!open.has(x.category_id)) edits[x.category_id] = { rule: x.rule, note: x.note }
    notice.value = t('ad.tgl.saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- 二手's categories ----
interface MarketCat { category: string; rule: string; note: string }
const mcats = ref<MarketCat[]>([])
const medits = reactive<Record<string, { rule: string; note: string }>>({})
// saved: the one saved goes by the answer, the others keep what was changed and not saved yet
function setMcats(cs: MarketCat[], saved = '') {
  const open = new Set(saved ? mcats.value.filter(c => c.category !== saved && mChanged(c)).map(c => c.category) : [])
  mcats.value = cs
  for (const c of cs) if (!open.has(c.category)) medits[c.category] = { rule: c.rule, note: c.note }
}
async function loadMcats() {
  try { setMcats((await get<{ cats: MarketCat[] }>('/admin/tg/market-cats')).cats) } catch (e) { error.value = (e as Error).message }
}
const mChanged = (c: MarketCat) => medits[c.category] && (medits[c.category].rule !== c.rule || medits[c.category].note !== c.note)
async function saveMcat(c: MarketCat) {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    setMcats((await put<{ cats: MarketCat[] }>('/admin/tg/market-cats', { category: c.category, ...medits[c.category] })).cats, c.category)
    notice.value = t('ad.tgl.saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- 推广先审 ----
type St = 'asked' | 'ok' | 'refused'
const status = ref<St>('asked')
const { list: reviews, busy: reviewsBusy, load: readReviews } = pager<St, { reviews: TgItemReview[]; more: boolean }>({
  ask: () => status.value, read: (st, before) => get(`/admin/tg/reviews?status=${st}${before ? '&before=' + before : ''}`),
  last: l => l.reviews.slice(-1)[0]?.id, join: (a, b) => ({ ...b, reviews: [...a.reviews, ...b.reviews] }), failed: e => { error.value = (e as Error).message } })
function loadReviews(next = false) { error.value = ''; return readReviews(next) }
async function file(id: number) {
  error.value = ''
  const tab = window.open('', '_blank')
  try {
    const u = await blob(`/admin/fees/files/${id}`)
    if (tab) tab.location.href = u; else window.location.href = u
  } catch (e) { tab?.close(); error.value = (e as Error).message }
}
async function decide(r: TgItemReview, ok: boolean) {
  if (busy.value) return
  let answer = ''
  if (ok) { if (!confirm(t('ad.tgl.v.ok_ask'))) return } else {
    answer = (prompt(t('ad.tgl.v.why')) ?? '').trim()
    if (answer.length < 2) { if (answer) error.value = t('ad.tgl.e.why'); return }
  }
  busy.value = true; error.value = ''
  try { await post(`/admin/tg/reviews/${r.id}/${ok ? 'ok' : 'refuse'}`, { answer }); await loadReviews() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

function loadPart() { if (props.part === 'cats') { void loadRules(); void loadMcats() } else void loadReviews() }
onMounted(loadPart)
watch(() => props.part, loadPart)
watch(status, () => void loadReviews())
</script>

<template>
  <div class="stack" :data-testid="'atgl-' + part">
    <div v-if="error" class="banner bad" data-testid="atgl-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>
    <template v-if="part === 'cats'">
      <p class="small muted" style="margin:0">{{ t('ad.tgl.cats_hint') }}</p>
      <label class="row" style="gap:6px;align-items:center"><input v-model="onlySet" type="checkbox" /> {{ t('ad.tgl.only_set') }}</label>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgl-rules">
          <thead><tr><th>{{ t('ad.tgl.c.cat') }}</th><th>{{ t('ad.tgl.c.rule') }}</th><th>{{ t('ad.tgl.c.note') }}</th><th>{{ t('ad.tgl.c.when') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in shownRules" :key="r.category_id" data-testid="atgl-rule" :data-slug="r.slug" :data-rule="r.rule">
              <td :class="{ sub: r.parent_id }"><b>{{ nameOf(r) }}</b> <span class="small muted">{{ r.slug }}</span></td>
              <td><select v-model="edits[r.category_id].rule" data-testid="atgl-rule-pick"><option v-for="k in RULES" :key="k" :value="k">{{ t('ad.tgl.r.' + k) }}</option></select></td>
              <td><input v-model="edits[r.category_id].note" maxlength="200" style="width:100%;min-width:180px" /></td>
              <td class="small muted nowrap">{{ when(r.updated_at) }}</td>
              <td><button class="btn small" :class="{ primary: changed(r) }" :disabled="busy || !changed(r)" data-testid="atgl-rule-save" @click="saveRule(r)">{{ t('ad.tgl.save') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <h3 style="margin:8px 0 0">{{ t('ad.tgl.mk_h') }}</h3>
      <p class="small muted" style="margin:0">{{ t('ad.tgl.mk_hint') }}</p>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgl-market">
          <thead><tr><th>{{ t('ad.tgl.c.cat') }}</th><th>{{ t('ad.tgl.c.rule') }}</th><th>{{ t('ad.tgl.c.note') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="c in mcats" :key="c.category" data-testid="atgl-mcat" :data-cat="c.category" :data-rule="c.rule">
              <td><b>{{ marketCat(c.category) }}</b> <span class="small muted">{{ c.category }}</span></td>
              <td><select v-model="medits[c.category].rule" data-testid="atgl-mcat-pick"><option v-for="k in ['ok', 'no']" :key="k" :value="k">{{ t('ad.tgl.mk.' + k) }}</option></select></td>
              <td><input v-model="medits[c.category].note" maxlength="200" style="width:100%;min-width:180px" /></td>
              <td><button class="btn small" :class="{ primary: mChanged(c) }" :disabled="busy || !mChanged(c)" data-testid="atgl-mcat-save" @click="saveMcat(c)">{{ t('ad.tgl.save') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
    <template v-else>
      <p class="small muted" style="margin:0">{{ t('ad.tgl.rv_hint') }}</p>
      <div class="row" style="gap:6px">
        <button v-for="s in (['asked', 'ok', 'refused'] as St[])" :key="s" type="button" class="btn small" :class="{ primary: status === s }" :data-testid="'atgl-st-' + s" @click="status = s">{{ t('ad.tgl.st.' + s) }}</button>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgl-reviews">
          <thead><tr><th>{{ t('ad.tgl.v.c.when') }}</th><th>{{ t('ad.tgl.v.c.who') }}</th><th>{{ t('ad.tgl.v.c.entry') }}</th><th>{{ t('ad.tgl.v.c.files') }}</th><th>{{ t('ad.tgl.v.c.state') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in reviews?.reviews ?? []" :key="r.id" data-testid="atgl-review" :data-code="r.code" :data-status="r.status">
              <td class="nowrap">{{ when(r.created_at) }}</td>
              <td>{{ r.merchant_name }}<div class="small muted">{{ r.store }}</div></td>
              <td><b>{{ r.title }}</b><div class="small muted">{{ r.code }}<template v-if="r.category"> · {{ r.category }}</template></div>
                <div v-if="r.note" class="small">{{ r.note }}</div></td>
              <td class="nowrap"><button v-for="(f, i) in r.files" :key="f" class="btn small" @click="file(f)">{{ t('ad.tgl.v.file', { n: i + 1 }) }}</button></td>
              <td>
                <template v-if="r.status === 'asked'">
                  <button class="btn small primary" :disabled="busy" data-testid="atgl-review-ok" @click="decide(r, true)">{{ t('ad.tgl.v.ok') }}</button>
                  <button class="btn small" :disabled="busy" data-testid="atgl-review-refuse" @click="decide(r, false)">{{ t('ad.tgl.v.refuse') }}</button>
                </template>
                <template v-else>
                  <span class="tag" :class="r.status === 'ok' ? 'ok' : 'bad'">{{ t('ad.tgl.st.' + r.status) }}</span>
                  <span v-if="r.ok_until" class="small muted"> {{ t('ad.tgl.v.until', { d: dayOf(r.ok_until, TZ) }) }}</span>
                  <div v-if="r.answer" class="small muted">{{ r.answer }}</div>
                </template>
              </td>
            </tr>
            <tr v-if="reviews && !reviews.reviews.length"><td colspan="5" class="muted">{{ t('ad.tgl.v.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="reviews?.more" class="btn small" :disabled="reviewsBusy" data-testid="atgl-more" @click="loadReviews(true)">{{ t('ad.tga.more') }}</button>
    </template>
  </div>
</template>

<style scoped>
.sub { padding-inline-start: 22px; }
.nowrap { white-space: nowrap; }
td .btn + .btn { margin-inline-start: 6px; }
</style>
