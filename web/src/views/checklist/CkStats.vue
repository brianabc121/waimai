<script setup lang="ts">
// "统计" (docs/CHECKLIST_DESIGN.md §9.4, mockup 11): a range of days (the
// last week by default); by person, by checklist (a cell a day: how much was
// done), by hour (when things get late). Numbers to look at, not to pay by.
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { ckError, type CkStats } from '../../checklist'
import { addDays } from '../staff/time'
import './strings'
import './strings3'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const from = ref(''), to = ref('')
const s = ref<CkStats | null>(null)
const error = ref('')
let seq = 0
async function load() {
  const mine = ++seq
  try {
    const p = new URLSearchParams()
    if (from.value) p.set('from', from.value)
    if (to.value) p.set('to', to.value)
    const x = await get<CkStats>(`${base}/checklists/stats?${p}`)
    if (mine !== seq) return
    s.value = x; error.value = ''
    if (!from.value) { from.value = x.from; to.value = x.to }
  } catch (e) { error.value = ckError(e) }
}
onMounted(load)
watch([from, to], (v, old) => { if (old[0] !== '') void load() })
const quick = (days: number) => { if (s.value) { to.value = s.value.to; from.value = addDays(to.value, -(days - 1)) } }

const pct = (v: number | null) => v === null ? '—' : `${v}%`
// a cell's colour: all done green, most amber, less red; a day not done grey
const cellClass = (c: { rate: number | null; off: boolean }) => c.off ? 'off' : c.rate === null ? 'none' : c.rate >= 95 ? 'ok' : c.rate >= 80 ? 'warn' : 'bad'
const maxDue = computed(() => Math.max(1, ...(s.value?.hours ?? []).map(h => h.due)))
const worstHour = computed(() => [...(s.value?.hours ?? [])].filter(h => h.late + h.missed > 0).sort((a, b) => (b.late + b.missed) / b.due - (a.late + a.missed) / a.due)[0] ?? null)
const hh = (h: number) => `${String(h).padStart(2, '0')}:00`
</script>

<template>
  <section class="ckstats" data-testid="ck-stats">
    <div class="ox-panel row gap wrap">
      <label class="stack1 small"><span>{{ t('dk.rec.from') }}</span><input v-model="from" type="date" /></label>
      <label class="stack1 small"><span>{{ t('dk.rec.to') }}</span><input v-model="to" type="date" /></label>
      <div class="ox-chips quick"><button @click="quick(7)">{{ t('dk.rec.day7') }}</button><button @click="quick(30)">{{ t('dk.rec.day30') }}</button></div>
      <span class="grow"></span>
      <p class="small muted note">{{ t('dk.stat.note') }}</p>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="s">
      <div class="ox-stats">
        <div class="ox-stat" data-kpi="rate"><span class="l">{{ t('dk.stat.rate') }}</span><span class="v">{{ pct(s.totals.rate) }}</span>
          <span class="s">{{ t('dk.stat.of', { n: s.totals.on_time, of: s.totals.should }) }}</span></div>
        <div class="ox-stat" data-kpi="late"><span class="l">{{ t('dk.stat.late') }}</span><span class="v">{{ s.totals.late }}</span>
          <span class="s">{{ s.totals.late ? t('dk.stat.late_avg', { n: s.totals.late_avg }) : '' }}</span></div>
        <div class="ox-stat" data-kpi="missed"><span class="l">{{ t('dk.st.missed') }}</span><span class="v" :class="{ red: s.totals.missed }">{{ s.totals.missed }}</span></div>
        <div class="ox-stat" data-kpi="abnormal"><span class="l">{{ t('dk.st.abnormal') }}</span><span class="v">{{ s.totals.abnormal }}</span></div>
        <div class="ox-stat" data-kpi="redo"><span class="l">{{ t('dk.st.returned') }}</span><span class="v">{{ s.totals.redo }}</span></div>
        <div class="ox-stat" data-kpi="flagged"><span class="l">{{ t('dk.stat.flagged') }}</span><span class="v">{{ s.totals.flagged }}</span></div>
      </div>

      <div class="ox-panel flush">
        <div class="ox-panel-h pad"><h2>{{ t('dk.stat.by_person') }}</h2></div>
        <div class="ox-scroll">
          <table class="data" data-testid="ck-stat-people">
            <thead><tr><th>{{ t('dk.rec.person') }}</th><th class="num">{{ t('dk.stat.should') }}</th><th class="num">{{ t('dk.stat.rate') }}</th>
              <th class="num">{{ t('dk.stat.late') }}</th><th class="num">{{ t('dk.st.missed') }}</th><th class="num">{{ t('dk.st.abnormal') }}</th>
              <th class="num">{{ t('dk.st.returned') }}</th><th class="num">{{ t('dk.stat.flagged') }}</th></tr></thead>
            <tbody>
              <tr v-for="p in s.people" :key="p.id" :data-person="p.name">
                <td><b>{{ p.name }}</b></td><td class="num">{{ p.should }}</td>
                <td class="num"><span class="rate" :class="p.rate === null ? '' : p.rate >= 95 ? 'ok' : p.rate >= 80 ? 'warn' : 'bad'">{{ pct(p.rate) }}</span></td>
                <td class="num">{{ p.late || '' }}<span v-if="p.late" class="small muted"> · {{ t('dk.stat.avg_n', { n: p.late_avg }) }}</span></td>
                <td class="num">{{ p.missed || '' }}</td><td class="num">{{ p.abnormal || '' }}</td><td class="num">{{ p.redo || '' }}</td><td class="num">{{ p.flagged || '' }}</td>
              </tr>
              <tr v-if="!s.people.length"><td colspan="8" class="ox-empty">{{ t('dk.stat.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <p class="small muted foot">{{ t('dk.stat.shared_note') }}</p>
      </div>

      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('dk.stat.by_list') }}</h2>
          <span class="legend small"><i class="ok"></i>≥95% <i class="warn"></i>80–94% <i class="bad"></i>&lt;80% <i class="off"></i>{{ t('dk.stat.off') }}</span></div>
        <div class="ox-scroll">
          <table class="grid" data-testid="ck-stat-lists">
            <thead><tr><th></th><th v-for="d in s.days" :key="d" class="small muted">{{ d.slice(5) }}</th><th class="num small muted">{{ t('dk.stat.rate') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in s.lists" :key="l.id" :data-list="l.name">
                <th class="lname">{{ l.icon }} {{ l.name }}</th>
                <td v-for="c in l.days" :key="c.day"><span class="cell" :class="cellClass(c)" :title="`${c.day} · ${pct(c.rate)}${c.missed ? ' · ' + t('dk.stat.missed_n', { n: c.missed }) : ''}`">{{ c.rate === null ? '' : c.rate }}</span></td>
                <td class="num"><b>{{ pct(l.rate) }}</b><div v-if="l.missed" class="small bad">{{ t('dk.stat.missed_n', { n: l.missed }) }}</div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!s.lists.length" class="ox-empty">{{ t('dk.stat.none') }}</p>
      </div>

      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('dk.stat.by_hour') }}</h2>
          <span class="legend small"><i class="done"></i>{{ t('dk.stat.on_time') }} <i class="warn"></i>{{ t('dk.stat.late') }} <i class="bad"></i>{{ t('dk.st.missed') }}</span></div>
        <p v-if="worstHour" class="small">{{ t('dk.stat.worst', { at: hh(worstHour.hour), n: worstHour.late + worstHour.missed, of: worstHour.due }) }}</p>
        <div class="hours" data-testid="ck-stat-hours">
          <div v-for="h in s.hours" :key="h.hour" class="hrow" :data-hour="h.hour">
            <span class="hl small">{{ hh(h.hour) }}</span>
            <span class="hbar" :style="{ width: (h.due / maxDue * 100) + '%' }">
              <i class="done" :style="{ flex: h.due - h.late - h.missed }"></i><i class="warn" :style="{ flex: h.late }"></i><i class="bad" :style="{ flex: h.missed }"></i></span>
            <span class="small muted hn">{{ h.due }}<template v-if="h.late"> · {{ t('dk.stat.late_n', { n: h.late }) }}</template><template v-if="h.missed"> · {{ t('dk.stat.missed_n', { n: h.missed }) }}</template></span>
          </div>
        </div>
        <p v-if="!s.hours.length" class="ox-empty">{{ t('dk.stat.none') }}</p>
      </div>
    </template>
  </section>
</template>

<style scoped>
.ckstats { display: grid; gap: 12px; }
.quick { align-self: flex-end; }
.note { margin: 0; align-self: flex-end; max-width: 360px; }
.pad { padding: 12px 14px 0; }
.foot { margin: 0; padding: 8px 14px 12px; }
.rate.ok { color: #2f7a2a; font-weight: 700; } .rate.warn { color: #a15c07; font-weight: 700; } .rate.bad { color: #b42318; font-weight: 700; }
.legend { display: inline-flex; gap: 6px; align-items: center; color: #6f5a4b; margin-inline-start: auto; }
.legend i { width: 10px; height: 10px; border-radius: 3px; display: inline-block; margin-inline-start: 6px; }
.grid { border-collapse: separate; border-spacing: 3px; }
.grid th, .grid td { padding: 0; text-align: center; }
.grid .lname { text-align: start; padding-inline-end: 10px; white-space: nowrap; font-weight: 600; }
.cell { display: grid; place-items: center; width: 38px; height: 26px; border-radius: 5px; font-size: 11.5px; font-weight: 700; color: #fff; }
.cell.ok, .legend i.ok { background: #3f8f3a; } .cell.warn, .legend i.warn, .hbar i.warn { background: #d98a0b; }
.cell.bad, .legend i.bad, .hbar i.bad { background: #c0392b; }
.cell.off, .legend i.off { background: #e3dbd1; color: #8a7a6c; } .cell.none { background: #f6f1ea; }
.legend i.done, .hbar i.done { background: #9cc59a; }
.small.bad { color: #b42318; }
.hours { display: grid; gap: 5px; }
.hrow { display: grid; grid-template-columns: 48px 1fr auto; gap: 8px; align-items: center; }
.hbar { display: flex; height: 14px; border-radius: 4px; overflow: hidden; min-width: 4px; gap: 2px; background: transparent; }
.hbar i { display: block; height: 100%; }
.hn { white-space: nowrap; }
</style>
