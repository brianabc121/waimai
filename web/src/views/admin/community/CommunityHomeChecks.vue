<script setup lang="ts">
// The platform's 核验申请 and 执照核对 (docs/HOMES_DESIGN.md FY56, FY59,
// §23.10): the papers listers sent, beside the home as it is listed, opened
// one asking at a time (each photo a look written down), passed or refused
// with why; and the numbers the stores wrote, looked up in the official list.
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { ApiError } from '../../../api'
import { latest } from '../../../retry'
import {
  ADMIN_HOUSE_PAGE, HOUSE_CHECK_TABS, checkHouseLicense, decideHouseCheck, houseCheckFile, houseChecks, houseLicenses,
  type AdminHouseCheck, type AdminHouseLicense,
} from './homesAdmin'

const props = defineProps<{ what: 'checks' | 'licenses' }>()
const emit = defineEmits<{ waiting: [n: number] }>()
const error = ref(''), note = ref(''), busy = ref(false)
const fail = (e: unknown) => { error.value = e instanceof ApiError ? e.message : String(e); note.value = '' }
const fmt = (iso?: string) => iso ? new Date(iso).toLocaleDateString() : ''

// ---- 核验申请 ----
const status = ref<typeof HOUSE_CHECK_TABS[number]>('pending')
const checks = ref<AdminHouseCheck[]>([]), more = ref(false)
// the asking open: its photos (object URLs), the reason being written
const open = reactive({ id: 0, urls: [] as string[], reason: '', refusing: false })
// each look has its number: shut meanwhile, it opens no more of them (every
// photo opened is written down as looked at), and one that comes late is let go
let turn = 0
function shut() {
  turn++
  for (const u of open.urls) URL.revokeObjectURL(u)
  Object.assign(open, { id: 0, urls: [], reason: '', refusing: false })
}
const checksTurn = latest()
async function loadChecks(next = false) {
  const mine = checksTurn.next()
  try {
    const r = await houseChecks(status.value, next ? checks.value.length : 0)
    if (!mine()) return
    checks.value = next ? [...checks.value, ...r.checks] : r.checks
    more.value = r.checks.length >= ADMIN_HOUSE_PAGE
    emit('waiting', r.waiting)
  } catch (e) { if (mine()) fail(e) }
}
async function look(c: AdminHouseCheck) {
  shut()
  const mine = turn
  open.id = c.id
  busy.value = true
  try {
    for (const n of c.files) {
      const u = await houseCheckFile(c.id, n)
      if (mine !== turn) { URL.revokeObjectURL(u); return }
      open.urls.push(u)
    }
  } catch (e) { if (mine === turn) fail(e) } finally { if (mine === turn) busy.value = false }
}
async function decide(c: AdminHouseCheck, ok: boolean) {
  if (ok && !confirm(t('ad.fy.ck.ok_q'))) return
  busy.value = true
  try {
    await decideHouseCheck(c.id, ok, ok ? '' : open.reason.trim())
    shut(); note.value = t('ad.fy.ck.done'); error.value = ''
    await loadChecks()
  } catch (e) {
    fail(e)
    // the home moved, or someone else answered: as it is now. Anything else
    // (the server's trouble) keeps the photos open and the reason written
    // (review 1184f67 F26a-9).
    if (e instanceof ApiError && (e.code === 'HOUSE_CHECK_DECIDED' || e.code === 'HOUSE_CHECK_NOT_FOUND')) { shut(); void loadChecks() }
  }
  busy.value = false
}
// passed only with every photo seen: one that did not come is asked for again
// (review bea0966 F26b-12)
const seen = (c: AdminHouseCheck) => open.urls.length === c.files.length
const where = (c: AdminHouseCheck) => [c.building && [c.building, c.tower].filter(Boolean).join(' '), c.street, c.area, c.country].filter(Boolean).join(' · ')
const who = (c: AdminHouseCheck) => c.branch_id ? [c.store, c.staff].filter(Boolean).join(' · ') : `${c.nickname || '—'} (#${c.customer_id})`

// ---- 执照核对 ----
// presale: the licenses to sell of the homes not built yet (FY58)
const lf = reactive({ todo: true, presale: false, country: '', q: '' })
const licenses = ref<AdminHouseLicense[]>([]), lmore = ref(false)
const licensesTurn = latest()
async function loadLicenses(next = false) {
  const mine = licensesTurn.next()
  try {
    const r = await houseLicenses({ ...lf, country: lf.country.trim().toUpperCase(), q: lf.q.trim(), offset: next ? licenses.value.length : 0 })
    if (!mine()) return
    licenses.value = next ? [...licenses.value, ...r] : r
    lmore.value = r.length >= ADMIN_HOUSE_PAGE
  } catch (e) { if (mine()) fail(e) }
}
async function mark(l: AdminHouseLicense, on: boolean) {
  busy.value = true
  try { await checkHouseLicense(l, on); note.value = t('ad.fy.ck.done'); error.value = ''; await loadLicenses() } catch (e) {
    fail(e)
    if (e instanceof ApiError && e.code === 'LICENSE_CHANGED') { error.value = t('ad.fy.lc.changed', { n: String(e.details?.number ?? '') }); void loadLicenses() }
  }
  busy.value = false
}

let tm = 0
watch(() => [lf.todo, lf.presale, lf.country, lf.q], () => { window.clearTimeout(tm); tm = window.setTimeout(() => void loadLicenses(), 300) })
watch(status, () => { shut(); busy.value = false; void loadChecks() })
onMounted(() => props.what === 'checks' ? loadChecks() : loadLicenses())
onBeforeUnmount(shut)
</script>

<template>
  <div class="cyk" :data-testid="'cyh-' + what">
    <div v-if="error" class="banner bad" data-testid="cyk-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyk-note" @click="note = ''">{{ note }}</div>

    <template v-if="what === 'checks'">
      <p class="muted small" style="margin:0">{{ t('ad.fy.ck.intro') }}</p>
      <div class="cyk-tabs">
        <button v-for="s in HOUSE_CHECK_TABS" :key="s" type="button" :class="{ on: status === s }" :data-testid="'cyk-t-' + s" @click="status = s">{{ t('ad.fy.ck.t.' + s) }}</button>
      </div>
      <div v-if="!checks.length" class="card muted small">{{ t('ad.fy.ck.none') }}</div>
      <article v-for="c in checks" :key="c.id" class="card cyk-row" data-testid="cyk-row" :data-code="c.code" :data-id="c.id">
        <div class="cyk-head">
          <span class="grow"><b>{{ t('ad.fy.ck.kind.' + c.kind) }}</b>
            <small>{{ t('ad.fy.ck.sent', { d: fmt(c.sent_at) }) }}<template v-if="c.refused_before"> · <i class="hot">{{ t('ad.fy.ck.before', { n: c.refused_before }) }}</i></template></small></span>
          <a :href="`/homes/${c.code}`" target="_blank" rel="noopener" class="btn small">{{ t('ad.fy.ck.page') }}</a>
        </div>
        <dl class="cyk-dl">
          <dt>{{ t('ad.fy.ck.home') }}</dt><dd>{{ c.title }} <small>{{ c.code }} · {{ t('ad.fy.ck.st.house', { s: t('ad.fy.st.' + c.house_status) }) }}</small></dd>
          <dt>{{ t('ad.fy.ck.where') }}</dt><dd data-testid="cyk-where">{{ where(c) }}</dd>
          <dt>{{ t('ad.fy.ck.who') }}</dt><dd>{{ who(c) }}</dd>
          <template v-if="c.note"><dt>{{ t('ad.fy.ck.note') }}</dt><dd>{{ c.note }}</dd></template>
          <template v-if="c.status !== 'pending'"><dt>{{ t('ad.fy.ck.t.' + c.status) }}</dt>
            <dd>{{ t('ad.fy.ck.decided', { who: c.decider || '—', d: fmt(c.decided_at) }) }}<template v-if="c.reason"> · {{ c.reason }}</template>
              <template v-if="c.files_gone"> · <small>{{ t('ad.fy.ck.gone') }}</small></template></dd></template>
        </dl>
        <template v-if="open.id === c.id">
          <div class="cyk-photos" data-testid="cyk-photos">
            <a v-for="(u, i) in open.urls" :key="u" :href="u" target="_blank" rel="noopener"><img :src="u" :alt="String(i + 1)" data-testid="cyk-photo" /></a>
          </div>
          <div v-if="!busy && !seen(c)" class="cyk-acts" data-testid="cyk-partly"><span class="hot">{{ t('ad.fy.ck.partly', { n: open.urls.length, all: c.files.length }) }}</span>
            <button type="button" class="btn small" data-testid="cyk-again" @click="look(c)">{{ t('ad.fy.ck.again') }}</button></div>
          <div v-if="c.status === 'pending'" class="cyk-acts">
            <button type="button" class="btn small primary" :disabled="busy || !seen(c)" data-testid="cyk-ok" @click="decide(c, true)">{{ t('ad.fy.ck.ok') }}</button>
            <template v-if="open.refusing">
              <input v-model="open.reason" maxlength="300" class="grow" :placeholder="t('ad.fy.ck.reason_ph')" :aria-label="t('ad.fy.ck.reason')" data-testid="cyk-reason" />
              <button type="button" class="btn small bad" :disabled="busy || !open.reason.trim()" data-testid="cyk-no-go" @click="decide(c, false)">{{ t('ad.fy.ck.no') }}</button>
            </template>
            <button v-else type="button" class="btn small" data-testid="cyk-no" @click="open.refusing = true">{{ t('ad.fy.ck.no') }}</button>
          </div>
        </template>
        <button v-else-if="c.files.length && !c.files_gone" type="button" class="btn small" :disabled="busy" data-testid="cyk-look" @click="look(c)">{{ t('ad.fy.ck.look', { n: c.files.length }) }}</button>
      </article>
      <button v-if="more" type="button" class="btn link small" @click="loadChecks(true)">{{ t('ad.fy.more') }}</button>
    </template>

    <template v-else>
      <div class="cyk-tabs">
        <button v-for="k in (['agent', 'presale'] as const)" :key="k" type="button" :class="{ on: lf.presale === (k === 'presale') }" :data-testid="'cyl-k-' + k"
          @click="licenses = []; lf.presale = k === 'presale'">{{ t('ad.fy.lc.k.' + k) }}</button>
      </div>
      <p class="muted small" style="margin:0">{{ t(lf.presale ? 'ad.fy.lc.intro_presale' : 'ad.fy.lc.intro') }}</p>
      <div class="cyk-bar">
        <input v-model="lf.q" type="search" maxlength="60" :placeholder="t('ad.fy.lc.q')" data-testid="cyl-q" />
        <input v-model="lf.country" class="cc" maxlength="2" :placeholder="t('ad.fy.country')" />
        <label class="small"><input v-model="lf.todo" type="checkbox" data-testid="cyl-todo" /> {{ t('ad.fy.lc.todo') }}</label>
      </div>
      <div class="card">
        <div v-if="!licenses.length" class="muted small">{{ t('ad.fy.lc.none') }}</div>
        <table v-else class="cyk-table">
          <thead><tr><th>{{ t('ad.fy.lc.c_no') }}</th><th>{{ t('ad.fy.lc.c_who') }}</th><th>{{ t(lf.presale ? 'ad.fy.lc.c_home' : 'ad.fy.lc.c_homes') }}</th><th>{{ t('ad.fy.lc.c_state') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="l in licenses" :key="l.id" data-testid="cyl-row" :data-id="l.id" :data-of="l.of" :data-fresh="l.fresh">
              <td><b>{{ l.no_name }} {{ l.number }}</b><small>{{ t('ad.fy.lc.of.' + l.of) }} · {{ l.country }}</small></td>
              <td>{{ l.store }}<template v-if="l.brand"> · {{ l.brand }}</template><small v-if="l.person">{{ l.person }}</small></td>
              <td v-if="l.of === 'presale'"><a :href="`/homes/${l.code}`" target="_blank" rel="noopener">{{ l.title }}</a><small>{{ l.code }} · {{ t('ad.fy.st.' + l.status) }}</small></td>
              <td v-else>{{ l.homes }}</td>
              <td><small :class="{ ok: l.fresh }">{{ l.fresh ? t('ad.fy.lc.fresh', { d: fmt(l.checked_at), who: l.checked_by || '—' }) : l.checked_at ? t('ad.fy.lc.stale', { d: fmt(l.checked_at) }) : t('ad.fy.lc.never') }}</small></td>
              <td class="acts">
                <a v-if="l.check_url" :href="l.check_url" target="_blank" rel="noopener nofollow" class="btn small">{{ t('ad.fy.lc.lookup') }}</a>
                <button v-if="!l.fresh" type="button" class="btn small primary" :disabled="busy" data-testid="cyl-check" @click="mark(l, true)">{{ t('ad.fy.lc.check') }}</button>
                <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyl-uncheck" @click="mark(l, false)">{{ t('ad.fy.lc.uncheck') }}</button>
              </td>
            </tr>
          </tbody>
        </table>
        <button v-if="lmore" type="button" class="btn link small" @click="loadLicenses(true)">{{ t('ad.fy.more') }}</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.cyk { display: grid; gap: 12px; }
.cyk-tabs { display: flex; gap: 6px; flex-wrap: wrap; }
.cyk-tabs button { border: 1px solid #ddd; background: #fff; border-radius: 999px; padding: 4px 12px; cursor: pointer; font: inherit; font-size: 13px; min-height: 0; }
.cyk-tabs button.on { border-color: var(--red, #b3261e); color: var(--red, #b3261e); font-weight: 600; }
.cyk-row { display: grid; gap: 8px; }
.cyk-head { display: flex; gap: 8px; align-items: center; }
.cyk-head .grow, .grow { flex: 1 1 auto; min-width: 0; }
.cyk-head small { display: block; color: #777; }
.hot { color: #b3261e; font-style: normal; }
.cyk-dl { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 12px; margin: 0; font-size: 13.5px; }
.cyk-dl dt { color: #777; }
.cyk-dl dd { margin: 0; }
.cyk-dl small { color: #888; }
.cyk-photos { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 8px; }
.cyk-photos img { width: 100%; border-radius: 6px; border: 1px solid #eee; display: block; }
.cyk-acts { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.cyk-bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.cyk-bar input[type=search] { flex: 1 1 240px; width: auto; min-width: 0; }
.cyk-bar .cc { flex: 0 0 auto; width: 72px; }
.cyk-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyk-table th, .cyk-table td { text-align: left; padding: 6px 8px; border-bottom: 1px solid #f0f0f0; vertical-align: top; }
.cyk-table small { display: block; color: #888; }
.cyk-table small.ok { color: #23784b; }
.cyk-table .acts { white-space: nowrap; text-align: right; }
</style>
