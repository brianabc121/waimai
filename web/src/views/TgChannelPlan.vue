<script setup lang="ts">
// 竞价推广 → 推广计划, a channel of the plaza (docs/LISTING_ADS_DESIGN.md
// §9.3, mockup 05): a brand's homes (a bid for 租房, 买房 and 商铺写字楼) or
// its directory entry (one bid), all it may promote or only those ticked,
// each listing's score of how complete it is, its quality in points,
// whether it may be promoted and why not, this week's numbers; a day's
// budget and the hours. A directory entry of a category the platform looks
// at first sends its proof here. Only the owner changes the plan (TG14);
// anyone who reads the page may stop it. The floors, the suggested bids
// and every number are the server's.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post, put } from '../api'
import { exactMinor } from '../amountText'
import { sendFile } from '../directUpload'
import { money, t } from '../i18n'
import { shrink } from '../photo'
import { latest } from '../retry'
import { tgError } from '../tg'
import { type TgChannel, type TgChannelPage, type TgChannelPlanInput, type TgItemRow, TG_PICKED_MAX, tgMissing } from '../tgChannel'
import '../tgAd' // 广告 ⓘ on the preview (tg.ad.label)
import { dayOf } from './staff/time'
import { useTgWhere } from '../tgWhere'

const props = defineProps<{ channel: TgChannel; brand?: number }>()
const emit = defineEmits<{ (e: 'go', tab: string, brand?: number): void }>()
const where = useTgWhere()
const base = `${where.base}/channels/${props.channel}`
const page = ref<TgChannelPage | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const p = await get<TgChannelPage>(base)
    if (fresh()) { page.value = p; pick() }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(load)

const cur = computed(() => page.value?.currency ?? '')
const m = (v: number) => money(v, cur.value)
const major = (v: number) => (v / 100).toFixed(2)
const owner = computed(() => where.owner)
const brandID = ref(0)
const brand = computed(() => page.value?.brands.find(b => b.brand_id === brandID.value) ?? null)
const plan = computed(() => brand.value?.plan ?? null)
const items = computed(() => (page.value?.items ?? []).filter(i => i.brand_id === brandID.value))
const floor = computed(() => page.value?.floor ?? null)
const away = computed(() => plan.value?.away ?? [])
const f = reactive({ bids: {} as Record<string, string>, mode: 'all' as 'all' | 'picked', picked: [] as string[], budget: '', active: true,
  own: false, spans: [] as { from: string; to: string }[], error: '' })
function pick() {
  const bs = page.value?.brands ?? []
  const b = bs.find(x => x.brand_id === (props.brand ?? brandID.value)) ?? bs.find(x => x.plan) ?? bs.find(x => x.items) ?? bs[0]
  brandID.value = b?.brand_id ?? 0
  fill()
}
function fill() {
  const p = plan.value, fl = floor.value, kinds = page.value?.kinds ?? []
  const bids: Record<string, string> = {}
  for (const k of kinds) {
    const v = p?.bids?.[k]
    bids[k] = v ? major(v) : !p && fl ? major(page.value?.suggest[k] ?? fl.floor) : ''
  }
  Object.assign(f, {
    // the server sends no listing deleted since; one only not up now stays ticked, for when it is back (review bea0966 F25b-20)
    bids, mode: p?.items_mode === 'picked' ? 'picked' : 'all', picked: [...(p?.picked ?? [])],
    budget: p ? major(p.daily_budget) : fl ? major(fl.min_daily) : '', active: p ? p.active : true, own: !!p?.hours.length,
    spans: p?.hours.length ? p.hours.map(h => ({ from: h[0], to: h[1] })) : [{ from: '08:00', to: '22:00' }], error: '',
  })
}
watch(() => props.brand, b => { if (b && page.value) { brandID.value = b; fill() } })
function choose(id: number) { brandID.value = id; notice.value = ''; fill(); emit('go', 'plan', id) }

// the kinds of this brand's listings: a bid only where it has some (a homes plan may still bid on all three)
const kindsShown = computed(() => page.value?.kinds ?? [])
function picked(code: string) { return f.picked.includes(code) }
function togglePick(code: string) { f.picked = picked(code) ? f.picked.filter(c => c !== code) : [...f.picked, code] }

function input(): TgChannelPlanInput | string {
  const budget = exactMinor(f.budget)
  const bids: Record<string, number> = {}
  for (const k of kindsShown.value) {
    const s = (f.bids[k] ?? '').trim()
    if (!s) continue
    const v = exactMinor(s)
    if (!v) return t('tg.ch.e_bid')
    bids[k] = v
  }
  if (!budget || !Object.keys(bids).length || Object.values(bids).some(v => v > budget)) return t('tg.ch.e_bid')
  if (f.mode === 'picked' && (!f.picked.length || f.picked.length > TG_PICKED_MAX)) return t('tg.ch.e_pick', { n: TG_PICKED_MAX })
  return { active: f.active, daily_budget: budget, bids, hours: f.own ? f.spans.map(s => [s.from, s.to]) : [], items_mode: f.mode, items: f.mode === 'picked' ? f.picked : [] }
}
const clockRe = /^([01]\d|2[0-3]):[0-5]\d$/
async function save() {
  const b = brand.value
  if (!b || busy.value) return
  f.error = ''; notice.value = ''
  const body = input()
  if (typeof body === 'string') { f.error = body; return }
  if (body.hours.some(h => !clockRe.test(h[0]) || !clockRe.test(h[1]) || h[0] >= h[1])) { f.error = t('tg.pl.e_hours'); return }
  if (!confirm(t('tg.ch.confirm', { c: t('tg.ch.' + props.channel), b: m(body.daily_budget), v: m(Math.max(...Object.values(body.bids))) }))) return
  busy.value = true
  try {
    page.value = await put<TgChannelPage>(`${base}/brands/${b.brand_id}`, body)
    fill(); notice.value = t('tg.ch.saved')
  } catch (e) {
    const d = e instanceof ApiError ? e.details : undefined
    f.error = tgError(e, () => m(Number(d?.floor ?? d?.least ?? 0)))
  } finally { busy.value = false }
}
async function stop() {
  const b = brand.value
  if (!b || busy.value || !confirm(t('tg.o.stop_ask', { b: b.brand_name }))) return
  busy.value = true; error.value = ''
  try { page.value = await post<TgChannelPage>(`${base}/brands/${b.brand_id}/stop`); fill(); notice.value = t('tg.ch.stopped') } catch (e) { error.value = tgError(e); await load() } finally { busy.value = false }
}
const stateText = computed(() => !plan.value ? t('tg.s.none') : !plan.value.active ? t('tg.s.off') : plan.value.paused ? t('tg.s.paused') : t('tg.s.on'))
const shown = computed(() => items.value.find(i => i.can && (f.mode === 'all' || picked(i.code))) ?? items.value[0] ?? null)

// 推广先审 (§6.3): the proof of a directory entry of a category looked at first
const asking = ref(''), proofs = ref<{ id: number; url: string }[]>([]), proofNote = ref(''), shooting = ref(false), askError = ref('')
function openAsk(it: TgItemRow) { asking.value = it.code; proofs.value = []; proofNote.value = ''; askError.value = '' }
async function addProof(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || shooting.value || proofs.value.length >= 5) return
  shooting.value = true; askError.value = ''
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${where.fees}/proofs`, 'fee_proof', small)
    proofs.value = [...proofs.value, { id: r.id, url: URL.createObjectURL(small) }]
  } catch (e) { askError.value = (e as Error).message } finally { shooting.value = false }
}
async function sendAsk() {
  if (busy.value) return
  if (!proofs.value.length) { askError.value = t('tg.ch.rv.need'); return }
  busy.value = true; askError.value = ''
  try {
    page.value = await post<TgChannelPage>(`${where.base}/reviews`, { code: asking.value, files: proofs.value.map(p => p.id), note: proofNote.value.trim() })
    // the bids, the budget and what is ticked stay as typed: only the table is read again
    asking.value = ''; notice.value = t('tg.ch.rv.sent')
  } catch (e) { askError.value = tgError(e) } finally { busy.value = false }
}
const tz = computed(() => page.value?.timezone || 'Asia/Manila')
const barTone = (s: number) => s >= 75 ? 'good' : s >= 40 ? 'mid' : 'low'
</script>

<template>
  <div class="cols" data-testid="tg-channel" :data-channel="channel">
    <div class="stack">
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="page && !floor" class="banner warn" data-testid="tg-channel-not-here">{{ t('tg.ch.not_here') }}</div>
      <div v-else-if="page && !page.on" class="banner warn" data-testid="tg-channel-off">{{ t('tg.ch.country_off') }}</div>
      <div v-if="page?.blocked" class="banner bad">{{ page.blocked.until
        ? t('tg.n.blocked_until', { d: dayOf(page.blocked.until, tz), s: page.blocked.note }) : t('tg.n.blocked', { s: page.blocked.note }) }}</div>
      <div v-if="page && !owner" class="banner warn">{{ t('tg.pl.owner') }}</div>
      <div v-if="notice" class="banner ok" data-testid="tg-channel-notice" @click="notice = ''">{{ notice }}</div>
      <form v-if="page && brand" class="ox-panel stack" @submit.prevent="save">
        <div class="ox-panel-h row between">
          <h2>{{ t('tg.ch.title', { b: brand.brand_name, c: t('tg.ch.' + channel) }) }}
            <span class="tag" :class="{ ok: plan?.active && !plan.paused, bad: plan?.paused }" data-testid="tg-channel-state">{{ stateText }}</span></h2>
          <select v-if="page.brands.length > 1" :value="brandID" data-testid="tg-channel-brand" @change="choose(Number(($event.target as HTMLSelectElement).value))">
            <option v-for="b in page.brands" :key="b.brand_id" :value="b.brand_id">{{ b.brand_name }}</option>
          </select>
        </div>
        <div v-if="plan?.paused" class="banner bad">{{ t('tg.n.paused', { b: brand.brand_name, s: plan.pause_note }) }}</div>
        <fieldset :disabled="!owner || busy" class="steps">
          <section>
            <h3><i>1</i>{{ t('tg.ch.bids') }} <small class="s">{{ t('tg.ch.bids_hint') }}</small></h3>
            <div v-for="k in kindsShown" :key="k" class="bid" :data-kind="k">
              <span class="k">{{ t('tg.ch.k.' + k) }}</span>
              <label class="money">{{ cur }}<input v-model="f.bids[k]" inputmode="decimal" :data-testid="'tg-channel-bid-' + k" /></label>
              <span class="s"><template v-if="floor">{{ t('tg.ch.floor', { v: m(floor.floor) }) }}</template>
                <template v-if="page.suggest[k]"> · {{ t('tg.ch.suggest', { v: m(page.suggest[k]) }) }}
                  <button type="button" class="link" :data-testid="'tg-channel-suggest-' + k" @click="f.bids[k] = major(page.suggest[k])">{{ t('tg.ch.suggest_use') }}</button></template></span>
            </div>
          </section>
          <section>
            <h3><i>2</i>{{ t('tg.ch.which') }}</h3>
            <div class="row" style="gap:16px;flex-wrap:wrap;align-items:center">
              <label class="check"><input v-model="f.mode" type="radio" value="all" data-testid="tg-channel-all" /> {{ t('tg.ch.all') }}</label>
              <label class="check"><input v-model="f.mode" type="radio" value="picked" data-testid="tg-channel-picked" /> {{ t('tg.ch.picked') }}
                <span v-if="f.mode === 'picked'" class="s">{{ f.picked.length }}/{{ TG_PICKED_MAX }}</span></label>
              <span class="s grow">{{ t('tg.ch.one_hint') }}</span>
            </div>
            <div class="table-wrap">
              <table class="ox-table items" data-testid="tg-channel-items">
                <thead><tr><th>{{ t('tg.ch.c.item') }}</th><th>{{ t('tg.ch.c.complete') }}</th><th>{{ t('tg.ch.c.points') }}</th><th>{{ t('tg.ch.c.can') }}</th>
                  <th class="r">{{ t('tg.ch.c.week') }}</th><th v-if="f.mode === 'picked'">{{ t('tg.ch.c.pick') }}</th></tr></thead>
                <tbody>
                  <tr v-for="it in items" :key="it.code" data-testid="tg-channel-item" :data-code="it.code" :data-can="it.can ? '1' : '0'" :data-why="it.why || undefined">
                    <td><b>{{ it.title }}</b><div class="s">{{ t('tg.ch.k.' + it.kind) }} · {{ it.code }}</div></td>
                    <td class="nowrap"><span class="bar" :class="barTone(it.complete.score)"><i :style="{ width: it.complete.score + '%' }"></i></span>
                      <b data-testid="tg-channel-item-score">{{ it.complete.score }}</b></td>
                    <td class="nowrap"><span v-if="it.points" class="pts"><i v-for="k in 10" :key="k" :class="{ on: k <= it.points }"></i> {{ it.points }}</span><span v-else class="s">—</span></td>
                    <td>
                      <span class="tag" :class="it.can ? 'ok' : 'bad'">{{ it.can ? t('tg.ch.can') : t('tg.ch.cannot') }}</span>
                      <span v-if="it.why" class="s why">{{ t('tg.ch.why.' + it.why) }}<template v-if="it.until">{{ t('tg.ch.until', { d: dayOf(it.until, tz) }) }}</template></span>
                      <span v-if="it.review?.status === 'asked'" class="s why" data-testid="tg-channel-review-asked">{{ t('tg.ch.rv.asked') }}</span>
                      <span v-else-if="it.review?.status === 'ok' && it.review.ok_until" class="s why">{{ t('tg.ch.rv.ok', { d: dayOf(it.review.ok_until, tz) }) }}</span>
                      <span v-else-if="it.review?.status === 'refused'" class="s why bad-text">{{ t('tg.ch.rv.refused', { s: it.review.answer }) }}</span>
                      <button v-if="it.why === 'review' && it.review?.status !== 'asked' && owner" type="button" class="btn small" data-testid="tg-channel-review-open" @click="openAsk(it)">{{ t('tg.ch.rv.ask') }}</button>
                      <span v-if="it.complete.missing?.length" class="s why">{{ t('tg.ch.missing', { s: tgMissing(it.complete.missing, t) }) }}</span>
                    </td>
                    <td class="r nowrap" data-testid="tg-channel-week">{{ it.shows }} / {{ it.clicks }} / {{ m(it.spent) }} / {{ it.asks ?? 0 }}</td>
                    <td v-if="f.mode === 'picked'"><input type="checkbox" :checked="picked(it.code)" :disabled="!it.can && !picked(it.code)" data-testid="tg-channel-item-pick" @change="togglePick(it.code)" /></td>
                  </tr>
                  <tr v-if="!items.length"><td :colspan="f.mode === 'picked' ? 6 : 5" class="ox-empty">{{ t('tg.ch.none') }}</td></tr>
                </tbody>
              </table>
            </div>
            <div v-if="f.mode === 'picked' && away.length" class="s" data-testid="tg-channel-away">{{ t('tg.ch.away') }}
              <label v-for="x in away" :key="x.code" class="check"><input type="checkbox" :checked="picked(x.code)" data-testid="tg-channel-away-pick" @change="togglePick(x.code)" /> {{ x.title }} · {{ x.code }}</label></div>
          </section>
          <section>
            <h3><i>3</i>{{ t('tg.ch.budget') }}</h3>
            <div class="row" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.budget" inputmode="decimal" data-testid="tg-channel-budget" /></label>
              <span v-if="floor" class="s">{{ t('tg.ch.budget_hint', { v: m(floor.min_daily) }) }}</span>
            </div>
          </section>
          <section>
            <h3><i>4</i>{{ t('tg.pl.when') }}</h3>
            <div class="row" style="gap:14px;flex-wrap:wrap;align-items:center">
              <label class="check"><input v-model="f.own" type="radio" :value="false" /> {{ t('tg.pl.all_hours') }}</label>
              <label class="check"><input v-model="f.own" type="radio" :value="true" data-testid="tg-channel-own-hours" /> {{ t('tg.pl.own_hours') }}</label>
              <template v-if="f.own">
                <span v-for="(s, i) in f.spans" :key="i" class="span">
                  <input v-model="s.from" type="time" step="60" /> – <input v-model="s.to" type="time" step="60" />
                  <button v-if="f.spans.length > 1" type="button" class="x" @click="f.spans.splice(i, 1)">×</button>
                </span>
                <button v-if="f.spans.length < 3" type="button" class="btn small" @click="f.spans.push({ from: '17:00', to: '21:00' })">+ {{ t('tg.pl.add_span') }}</button>
              </template>
            </div>
          </section>
          <section>
            <h3><i>5</i>{{ t('tg.pl.save') }}</h3>
            <label class="check"><input v-model="f.active" type="checkbox" data-testid="tg-channel-active" /> {{ t('tg.pl.active') }}</label>
          </section>
        </fieldset>
        <div v-if="f.error" class="banner bad" data-testid="tg-channel-error">{{ f.error }}</div>
        <div class="row" style="gap:8px">
          <button class="btn primary" :disabled="!owner || busy || !floor" data-testid="tg-channel-save">{{ t('tg.pl.save') }}</button>
          <button v-if="plan?.active" type="button" class="btn" :disabled="busy" data-testid="tg-channel-stop" @click="stop">{{ t('tg.o.stop') }}</button>
        </div>
      </form>
      <form v-if="asking" class="ox-panel stack" data-testid="tg-channel-review" @submit.prevent="sendAsk">
        <div class="ox-panel-h"><h2>{{ t('tg.ch.rv.title') }}</h2></div>
        <p class="s" style="margin:0">{{ t('tg.ch.rv.hint') }}</p>
        <div class="row" style="gap:8px;flex-wrap:wrap;align-items:center">
          <img v-for="p in proofs" :key="p.id" :src="p.url" alt="" class="proof" />
          <label v-if="proofs.length < 5" class="btn small" :class="{ busy: shooting }"><input type="file" accept="image/*" hidden data-testid="tg-channel-review-photo" @change="addProof" />{{ t('tg.ch.rv.add') }}</label>
        </div>
        <input v-model="proofNote" maxlength="200" :placeholder="t('tg.ch.rv.note')" class="note" data-testid="tg-channel-review-note" />
        <div v-if="askError" class="banner bad" data-testid="tg-channel-review-error">{{ askError }}</div>
        <div class="row" style="gap:8px;justify-content:flex-end">
          <button type="button" class="btn" :disabled="busy" @click="asking = ''">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="busy || shooting" data-testid="tg-channel-review-send">{{ t('tg.ch.rv.send') }}</button>
        </div>
      </form>
    </div>

    <aside v-if="page && brand" class="stack">
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.ch.preview') }}</h2></div>
        <div class="preview" data-testid="tg-channel-preview">
          <div class="ph"><span class="ad">{{ t('tg.ad.label') }}<i>i</i></span></div>
          <div><b>{{ shown?.title ?? brand.brand_name }}</b><div class="s">{{ brand.brand_name }}</div></div>
        </div>
        <p class="s" style="margin:0">{{ t('tg.ch.preview_hint') }}</p>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2 data-testid="tg-channel-wallet">{{ t('tg.ch.wallet', { v: m(page.available) }) }}</h2></div>
        <p class="s" style="margin:0">{{ t('tg.ch.wallet_hint') }}</p>
        <button type="button" class="btn small" @click="emit('go', 'wallet')">{{ t('tg.t.wallet') }}</button>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.ch.how') }}</h2></div>
        <p class="how">{{ t('tg.ch.how_1') }}</p>
        <p class="how">{{ t('tg.ch.how_2') }}</p>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 16px; align-items: start; }
@media (max-width: 1000px) { .cols { grid-template-columns: 1fr; } }
.steps { border: 0; padding: 0; margin: 0; display: grid; min-width: 0; }
.steps section { padding: 12px 0; border-top: 1px dashed var(--line); display: grid; gap: 8px; }
.steps section:first-child { border-top: 0; padding-top: 0; }
.steps h3 { font-size: 15.5px; margin: 0; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.steps h3 i { font-style: normal; width: 22px; height: 22px; border-radius: 50%; background: #9a2a1c; color: #fff; font-size: 12.5px; display: inline-grid; place-items: center; }
.s { color: var(--muted); font-size: 12.5px; }
.grow { flex: 1; text-align: end; }
.check { display: inline-flex; gap: 6px; align-items: center; font-size: 14px; }
.bid { display: grid; grid-template-columns: 110px auto 1fr; gap: 10px; align-items: center; }
.bid .k { font-weight: 600; }
.money { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 8px; padding: 0 0 0 10px; font-size: 13px; color: var(--muted); background: #fff; }
.money input { border: 0; width: 100px; height: 36px; font-size: 15px; outline: none; background: transparent; }
.link { border: 0; background: none; color: #9a2a1c; text-decoration: underline; cursor: pointer; font-size: 12.5px; padding: 0 2px; }
.table-wrap { overflow-x: auto; }
.items { min-width: 720px; }
.items td { vertical-align: top; }
.items .why { display: block; margin-top: 3px; max-width: 280px; }
.items .r, th.r { text-align: end; }
.nowrap { white-space: nowrap; }
.bad-text { color: #8a1f17; }
.bar { display: inline-block; width: 64px; height: 6px; border-radius: 3px; background: #eee3d3; vertical-align: middle; margin-inline-end: 6px; overflow: hidden; }
.bar i { display: block; height: 100%; background: #2f7d4f; }
.bar.mid i { background: #c48a3a; } .bar.low i { background: #b3261e; }
.pts { display: inline-flex; align-items: center; gap: 1px; font-size: 12.5px; }
.pts i { width: 6px; height: 12px; border-radius: 1px; background: #e6dccd; }
.pts i.on { background: #2f7d4f; }
.tag.ok { background: #e5f3e9; color: #22663d; }
.tag.bad { background: #fbe4df; color: #8a1f17; }
.span { display: inline-flex; align-items: center; gap: 4px; padding: 2px 6px; border: 1px solid #e3b4a4; border-radius: 16px; background: #fdf1ec; }
.span input { border: 0; background: transparent; font: inherit; }
.x { border: 0; background: none; cursor: pointer; color: #8a1f17; font-size: 15px; }
.proof { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.note { height: 36px; border: 1px solid var(--line); border-radius: 8px; padding: 0 10px; font: inherit; }
.preview { display: grid; grid-template-columns: 96px 1fr; gap: 10px; align-items: center; border: 1px solid var(--line); border-radius: 12px; padding: 10px; }
.preview .ph { position: relative; width: 96px; height: 64px; border-radius: 10px; background: #efe5d6; }
.preview .ad { position: absolute; top: 4px; inset-inline-start: 4px; display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; background: #fffaf3; }
.preview .ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.how { margin: 0; font-size: 13.5px; line-height: 1.55; }
</style>
