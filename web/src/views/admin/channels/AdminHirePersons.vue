<script setup lang="ts">
// "招聘发布者 → 个人" (docs/OPEN_HIRING_DESIGN.md §7.3, §13.3): the people
// who posted jobs, how many are open, applied, hired, how often they were
// reported or blocked, their warning signs; stopping a person's hiring takes
// their jobs down for 7 or 30 days or for good, while their ordering and
// applying go on. They get a message saying why.
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { hirePersons, personHireError, resumePersonHiring, stopPersonHiring, type HirePerson } from '../../../personHire'
import { RULES } from '../community/community'
import { fmtDate } from '../util'
import { latest } from '../../../retry'

const q = ref(''), filter = ref('all'), list = ref<HirePerson[]>([]), error = ref(''), busy = ref(false), loaded = ref(false)
let typing = 0
// the last search asked for is the one shown: an answer to an earlier one
// that comes later is dropped (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = (await hirePersons(q.value.trim(), filter.value)).persons
    if (mine()) list.value = r
  } catch (e) { if (mine()) error.value = personHireError(e) } finally { if (mine()) loaded.value = true }
}
onUnmounted(() => clearTimeout(typing))
onMounted(load)
watch(filter, load)
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })

const off = reactive({ who: null as HirePerson | null, days: 7, rule: 0, note: '' })
const openOff = (p: HirePerson) => Object.assign(off, { who: p, days: 7, rule: 0, note: '' })
async function doOff() {
  if (!off.who || !off.rule) return
  busy.value = true; error.value = ''
  try { await stopPersonHiring(off.who.customer_id, off.days, off.rule, off.note.trim()); off.who = null; await load() } catch (e) { error.value = personHireError(e) } finally { busy.value = false }
}
async function doOn(p: HirePerson) {
  if (!confirm(t('ad.hs.on_confirm'))) return
  busy.value = true; error.value = ''
  try { await resumePersonHiring(p.customer_id); await load() } catch (e) { error.value = personHireError(e) } finally { busy.value = false }
}
const FILTERS = ['all', 'open', 'reported', 'off'] as const
</script>

<template>
  <div class="hp" data-testid="hire-persons">
    <div class="row">
      <input v-model="q" class="search" :placeholder="t('ad.hs.search')" data-testid="hp-search" />
      <div class="seg"><button v-for="f in FILTERS" :key="f" type="button" :class="{ on: filter === f }" :data-testid="'hp-f-' + f" @click="filter = f">{{ t('hp.ad.f.' + f) }}</button></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hp-error">{{ error }}</div>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead><tr>
          <th>{{ t('ad.hs.store') }}</th><th>{{ t('ad.hs.place') }}</th><th>{{ t('ad.hs.jobs') }}</th><th>{{ t('ad.hs.applies') }}</th><th>{{ t('ad.hs.hired') }}</th>
          <th>{{ t('ad.hs.reports') }}</th><th>{{ t('hp.ad.blocks_col') }}</th><th>{{ t('ad.hs.removed') }}</th><th>{{ t('ad.hs.last') }}</th><th></th>
        </tr></thead>
        <tbody>
          <tr v-for="p in list" :key="p.customer_id" :data-testid="'hp-row-' + p.customer_id">
            <td><b>{{ p.nickname || '—' }}</b><div class="muted small">{{ p.phone }}</div>
              <span v-for="f in p.flags" :key="f" class="tag warn" data-testid="hp-flag" :data-flag="f">{{ t('hp.ad.flag.' + f) }}</span>
              <span v-if="p.off_forever" class="tag bad">{{ t('hp.ad.off_forever') }}</span>
              <span v-else-if="p.off_until" class="tag bad">{{ t('hp.ad.off_until', { day: fmtDate(p.off_until) }) }}</span></td>
            <td>{{ p.country ? countryName(p.country) : '—' }}<div v-if="p.city" class="muted small">{{ p.city }}</div></td>
            <td>{{ p.open }} / {{ p.total }}</td><td>{{ p.applies }}</td><td>{{ p.hired }}</td>
            <td :class="{ warn: p.reports > 0 }">{{ p.reports }}</td><td :class="{ warn: p.blocks > 0 }">{{ p.blocks }}</td><td>{{ p.removed }}</td>
            <td>{{ fmtDate(p.last_post_at ?? null) }}</td>
            <td class="ops">
              <button v-if="p.off_until || p.off_forever" class="btn sm" :disabled="busy" :data-testid="'hp-on-' + p.customer_id" @click="doOn(p)">{{ t('hp.ad.resume') }}</button>
              <button v-else class="btn sm danger" :disabled="busy" :data-testid="'hp-off-' + p.customer_id" @click="openOff(p)">{{ t('hp.ad.stop') }}</button>
            </td>
          </tr>
          <tr v-if="loaded && !list.length"><td colspan="10" class="muted">{{ t('hp.ad.none') }}</td></tr>
        </tbody>
      </table>
    </div>

    <div v-if="off.who" class="modal-mask" @click.self="off.who = null">
      <form class="modal" data-testid="hp-off-form" @submit.prevent="doOff">
        <h3>{{ t('hp.ad.stop') }} · {{ off.who.nickname }}</h3>
        <p class="muted small">{{ t('hp.ad.stop_confirm') }}</p>
        <div class="fld"><span>{{ t('ad.hs.days') }}</span>
          <div class="seg"><button v-for="d in [7, 30, -1]" :key="d" type="button" :class="{ on: off.days === d }" @click="off.days = d">{{ t(d === 7 ? 'ad.hs.d7' : d === 30 ? 'ad.hs.d30' : 'ad.hs.dforever') }}</button></div></div>
        <label class="fld"><span>{{ t('ad.hs.rule') }}</span>
          <select v-model.number="off.rule" data-testid="hp-off-rule"><option :value="0" disabled>—</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select></label>
        <label class="fld"><span>{{ t('ad.hs.note') }}</span><textarea v-model="off.note" rows="3" maxlength="500" /></label>
        <div class="row end">
          <button type="button" class="btn" @click="off.who = null">{{ t('ad.ch.cancel') }}</button>
          <button class="btn danger" :disabled="busy || !off.rule" data-testid="hp-off-go">{{ t('ad.hs.go') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.hp { display: grid; gap: 12px; }
.row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.row.end { justify-content: flex-end; }
.search { font: inherit; padding: 6px 10px; border: 1px solid var(--line); border-radius: 6px; min-width: 220px; max-width: 360px; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 5px 12px; cursor: pointer; font: inherit; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.tbl-wrap { overflow-x: auto; }
.tbl td { vertical-align: top; }
.tag { display: inline-block; margin-top: 4px; margin-inline-end: 4px; font-size: 12px; padding: 1px 6px; border-radius: 6px; background: #fff4e0; color: #9a5b00; }
.tag.bad { background: #fde8e8; color: #b42318; }
.warn { color: #b42318; font-weight: 700; }
.ops { white-space: nowrap; }
.btn.danger { color: #b42318; border-color: #f0b4b4; }
.modal-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); display: grid; place-items: center; z-index: 50; padding: 16px; }
.modal { background: #fff; border-radius: 12px; padding: 18px; width: min(480px, 100%); display: grid; gap: 12px; }
.modal h3 { margin: 0; font-size: 16px; }
.modal p { margin: 0; }
.fld { display: grid; gap: 4px; }
.fld select, .fld textarea { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
</style>
