<script setup lang="ts">
// "招聘门店" (docs/SECONDHAND_JOBS_DESIGN.md §8.6, §12): the stores that
// posted jobs, how many are open, how often they were reported; stopping a
// store's hiring takes its jobs down for 7 or 30 days or for good, while its
// ordering goes on. The store gets a platform message saying why.
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { hireError } from '../../../hiring'
import { indName, loadHireTree } from '../../../jobs'
import '../newStoreStrings'
import { RULES } from '../community/community'
import { fmtDate } from '../util'
import { hireStores, resumeHiring, stopHiring, type HireStore } from './channels'
import AdminHirePersons from './AdminHirePersons.vue'
import { latest } from '../../../retry'

const q = ref(''), filter = ref('all'), list = ref<HireStore[]>([]), error = ref(''), busy = ref(false), loaded = ref(false)
let typing = 0
// the last search asked for is the one shown: an answer to an earlier one
// that comes later is dropped (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = (await hireStores(q.value.trim(), filter.value)).stores
    if (mine()) list.value = r
  } catch (e) { if (mine()) error.value = hireError(e) } finally { if (mine()) loaded.value = true }
}
onUnmounted(() => clearTimeout(typing))
onMounted(() => { void loadHireTree().catch(() => {}); void load() })
watch(filter, load)
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })

const off = reactive({ store: null as HireStore | null, days: 7, rule: 0, note: '' })
const openOff = (s: HireStore) => Object.assign(off, { store: s, days: 7, rule: 0, note: '' })
async function doOff() {
  if (!off.store || !off.rule) return
  busy.value = true; error.value = ''
  try { await stopHiring(off.store.branch_id, off.days, off.rule, off.note.trim()); off.store = null; await load() } catch (e) { error.value = hireError(e) } finally { busy.value = false }
}
async function doOn(s: HireStore) {
  if (!confirm(t('ad.hs.on_confirm'))) return
  busy.value = true; error.value = ''
  try { await resumeHiring(s.branch_id); await load() } catch (e) { error.value = hireError(e) } finally { busy.value = false }
}
const FILTERS = ['all', 'open', 'reported', 'off', 'hire_only'] as const
// stores and merchants, or the people who post for their home (docs/OPEN_HIRING_DESIGN.md §13.3)
const who = ref<'store' | 'person'>(new URLSearchParams(location.search).get('who') === 'person' ? 'person' : 'store')
</script>

<template>
  <div class="page hs" data-testid="hire-stores">
    <h2>{{ t('ad.hs.nav') }}</h2>
    <p class="muted small">{{ t('ad.hs.intro') }}</p>
    <div class="seg who"><button type="button" :class="{ on: who === 'store' }" data-testid="hs-who-store" @click="who = 'store'">{{ t('ad.hs.who_store') }}</button>
      <button type="button" :class="{ on: who === 'person' }" data-testid="hs-who-person" @click="who = 'person'">{{ t('hp.ad.tab') }}</button></div>
    <AdminHirePersons v-if="who === 'person'" />
    <template v-else>
    <div class="row">
      <input v-model="q" class="search" :placeholder="t('ad.hs.search')" data-testid="hs-search" />
      <div class="seg"><button v-for="f in FILTERS" :key="f" type="button" :class="{ on: filter === f }" :data-testid="'hs-f-' + f" @click="filter = f">{{ t('ad.hs.f.' + f) }}</button></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hs-error">{{ error }}</div>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead><tr>
          <th>{{ t('ad.hs.store') }}</th><th>{{ t('ad.hs.place') }}</th><th>{{ t('ad.hs.jobs') }}</th><th>{{ t('ad.hs.applies') }}</th><th>{{ t('ad.hs.hired') }}</th>
          <th>{{ t('ad.hs.reports') }}</th><th>{{ t('ad.hs.removed') }}</th><th>{{ t('ad.hs.last') }}</th><th></th>
        </tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.branch_id" :data-testid="'hs-row-' + s.branch_id">
            <td><b>{{ s.name }}</b><div class="muted small">{{ s.merchant }}</div>
              <span v-for="f in (s.flags ?? []).filter(x => x !== 'reported')" :key="f" class="tag warn" data-testid="hs-flag" :data-flag="f">{{ t('nsa.f.' + f, { d: '' }) }}</span>
              <span v-if="s.hire_only" class="tag" data-testid="hs-hire-only">{{ t('ad.hs.hire_only') }}<template v-if="s.industry"> · {{ indName(s.industry) }}</template></span>
              <span v-if="s.off_forever" class="tag bad">{{ t('ad.hs.off_forever') }}</span>
              <span v-else-if="s.off_until" class="tag bad">{{ t('ad.hs.off_until', { day: fmtDate(s.off_until) }) }}</span></td>
            <td>{{ countryName(s.country || 'PH') }}<div v-if="s.city" class="muted small">{{ s.city }}</div></td>
            <td>{{ s.open }} / {{ s.total }}</td><td>{{ s.applies }}</td><td>{{ s.hired }}</td>
            <td :class="{ warn: s.reports > 0 }">{{ s.reports }}</td><td>{{ s.removed }}</td>
            <td>{{ fmtDate(s.last_post_at ?? null) }}</td>
            <td class="ops">
              <button v-if="s.off_until || s.off_forever" class="btn sm" :disabled="busy" :data-testid="'hs-on-' + s.branch_id" @click="doOn(s)">{{ t('ad.hs.on') }}</button>
              <button v-else class="btn sm danger" :disabled="busy" :data-testid="'hs-off-' + s.branch_id" @click="openOff(s)">{{ t('ad.hs.off') }}</button>
            </td>
          </tr>
          <tr v-if="loaded && !list.length"><td colspan="9" class="muted">{{ t('ad.hs.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    </template>

    <div v-if="off.store" class="modal-mask" @click.self="off.store = null">
      <form class="modal" data-testid="hs-off-form" @submit.prevent="doOff">
        <h3>{{ t('ad.hs.off') }} · {{ off.store.name }}</h3>
        <div class="fld"><span>{{ t('ad.hs.days') }}</span>
          <div class="seg"><button v-for="d in [7, 30, -1]" :key="d" type="button" :class="{ on: off.days === d }" @click="off.days = d">{{ t(d === 7 ? 'ad.hs.d7' : d === 30 ? 'ad.hs.d30' : 'ad.hs.dforever') }}</button></div></div>
        <label class="fld"><span>{{ t('ad.hs.rule') }}</span>
          <select v-model.number="off.rule" data-testid="hs-off-rule"><option :value="0" disabled>—</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select></label>
        <label class="fld"><span>{{ t('ad.hs.note') }}</span><textarea v-model="off.note" rows="3" maxlength="500" /></label>
        <div class="row end">
          <button type="button" class="btn" @click="off.store = null">{{ t('ad.ch.cancel') }}</button>
          <button class="btn danger" :disabled="busy || !off.rule" data-testid="hs-off-go">{{ t('ad.hs.go') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.hs { display: grid; gap: 12px; max-width: 1100px; }
.hs h2 { margin: 0; }
.seg.who { justify-self: start; }
.row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.row.end { justify-content: flex-end; }
.search { font: inherit; padding: 6px 10px; border: 1px solid var(--line); border-radius: 6px; min-width: 220px; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 5px 12px; cursor: pointer; font: inherit; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.tbl-wrap { overflow-x: auto; }
.tbl td { vertical-align: top; }
.tag { display: inline-block; margin-top: 4px; font-size: 12px; padding: 1px 6px; border-radius: 6px; }
.tag.bad { background: #fde8e8; color: #b42318; }
.warn { color: #b42318; font-weight: 700; }
.ops { white-space: nowrap; }
.btn.danger { color: #b42318; border-color: #f0b4b4; }
.modal-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); display: grid; place-items: center; z-index: 50; padding: 16px; }
.modal { background: #fff; border-radius: 12px; padding: 18px; width: min(480px, 100%); display: grid; gap: 12px; }
.modal h3 { margin: 0; font-size: 16px; }
.fld { display: grid; gap: 4px; }
.fld select, .fld textarea { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
</style>
