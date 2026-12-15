<script setup lang="ts">
// A person's file (docs/STAFF_REQUEST_DESIGN.md §8.5): when they started,
// their leave, their account with the store, and their requests, warnings,
// fines and praise by time — each part only for who may read it (§11).
// Opened from the staff page and from the "奖惩" tab.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../../api'
import { locale, money, t } from '../../i18n'
import { session } from '../../session'
import { kindIcon, leaveName, rqError, rqTitle, statusClass, statusText, type LeaveBalance, type StaffRequest } from '../../requests'
import { levelIcon, levelText, stateClass, stateText, type StaffAction } from '../../discipline'
import './strings'
import './moneyStrings'
import './disciplineStrings'

interface StaffFile {
  user_id: number; name: string; role: string; active: boolean; hired_on: string | null; days: number | null; today: string
  leave: LeaveBalance[] | null; requests: StaffRequest[] | null; actions: StaffAction[] | null; warnings: number
  money: { due: number; currency: string } | null
}
const props = defineProps<{ userId: number }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
const bid = session.branchId!
const file = ref<StaffFile | null>(null)
const error = ref('')
onMounted(async () => {
  try { file.value = await get<StaffFile>(`/merchant/branches/${bid}/staff/${props.userId}/file?lang=${locale.value}`) } catch (e) { error.value = rqError(e) }
})

// requests and letters on one line of time, newest first
interface Row { key: string; at: string; icon: string; title: string; sub: string; state: string; cls: string; go: () => void }
const rows = computed<Row[]>(() => {
  const f = file.value
  if (!f) return []
  const out: Row[] = []
  for (const r of f.requests ?? []) {
    out.push({ key: 'r' + r.id, at: r.submitted_at, icon: kindIcon[r.kind], title: rqTitle(r), sub: r.no, state: statusText(r), cls: statusClass(r.status),
      go: () => { emit('close'); void router.push({ path: '/merchant/requests', query: { id: r.id } }) } })
  }
  for (const x of f.actions ?? []) {
    out.push({ key: 'a' + x.id, at: x.sent_at ?? x.created_at, icon: levelIcon[x.level], title: levelText(x.level) + (x.amount ? ' · ' + money(x.amount, x.currency) : ''),
      sub: x.no + (x.facts ? ' · ' + x.facts.slice(0, 40) : ''), state: stateText(x), cls: stateClass(x),
      go: () => { emit('close'); void router.push({ path: '/merchant/requests', query: { tab: 'discipline', action: x.id } }) } })
  }
  return out.sort((a, b) => b.at.localeCompare(a.at))
})
const days = (n: number) => n >= 365 ? t('jg.file.years', { y: Math.floor(n / 365), d: n % 365 }) : t('jg.file.days', { n })
const leftText = (b: LeaveBalance) => b.left === null ? t('jg.file.no_limit') : t('jg.file.left', { n: Math.round(b.left * 100) / 100 })
// the file closes as it goes: on the requests page itself the page then
// follows the new address (review 5b80f72 F09b-4)
const ledger = () => { emit('close'); void router.push({ path: '/merchant/requests', query: { tab: 'ledger', user: props.userId } }) }
</script>

<template>
  <div class="drawer-mask" @click="emit('close')"></div>
  <aside class="drawer sf" data-testid="staff-file" :data-user="userId">
    <div class="row between"><h2>{{ t('jg.file.title', { name: file?.name ?? '' }) }}</h2>
      <button type="button" class="btn link" :aria-label="t('close')" @click="emit('close')">✕</button></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="file">
      <div class="sf-head">
        <span class="ox-pill plain">{{ t('role.' + file.role) }}</span>
        <span v-if="!file.active" class="ox-pill bad">{{ t('jg.file.off') }}</span>
        <span data-testid="sf-hired">{{ file.hired_on ? t('jg.file.hired', { day: file.hired_on }) + ' · ' + days(file.days ?? 0) : t('jg.file.no_hired') }}</span>
      </div>
      <div class="sf-cards">
        <div v-if="file.actions" class="sf-card" data-testid="sf-warnings"><small>{{ t('jg.file.warnings') }}</small><b :class="{ 'bad-t': file.warnings }">{{ file.warnings }}</b></div>
        <div v-if="file.requests" class="sf-card"><small>{{ t('jg.file.requests') }}</small><b>{{ file.requests.length }}</b></div>
        <button v-if="file.money" type="button" class="sf-card link" data-testid="sf-money" @click="ledger"><small>{{ t('jc.b.account') }}</small>
          <b :class="{ 'bad-t': file.money.due < 0 }">{{ file.money.due > 0 ? t('jc.b.owed', { n: money(file.money.due, file.money.currency) })
            : file.money.due < 0 ? t('jc.b.owes', { n: money(-file.money.due, file.money.currency) }) : t('jc.b.even') }}</b></button>
      </div>
      <section v-if="file.leave?.length" class="sf-sec" data-testid="sf-leave">
        <h3>{{ t('jg.file.leave') }}</h3>
        <div v-for="b in file.leave" :key="b.type.id" class="row between sf-line" :data-code="b.type.code">
          <span>{{ leaveName(b.type.code, b.type.name) }}</span>
          <span class="muted small">{{ leftText(b) }} · {{ t('jg.file.used', { n: Math.round(b.used * 100) / 100 }) }}<template v-if="!b.eligible"> · {{ t('jg.file.from', { day: b.eligible_on ?? '' }) }}</template></span>
        </div>
      </section>
      <section class="sf-sec">
        <h3>{{ t('jg.file.history') }}</h3>
        <button v-for="r in rows" :key="r.key" type="button" class="sf-row" data-testid="sf-row" :data-key="r.key" @click="r.go">
          <span class="ic">{{ r.icon }}</span>
          <span class="grow"><b>{{ r.title }}</b><span class="small muted">{{ r.at.slice(0, 10) }} · {{ r.sub }}</span></span>
          <span class="ox-pill" :class="r.cls">{{ r.state }}</span>
        </button>
        <p v-if="!rows.length" class="muted small">{{ t('jg.file.empty') }}</p>
        <p v-if="!file.requests || !file.actions || !file.money" class="muted small" data-testid="sf-partial">{{ t('jg.file.partial') }}</p>
      </section>
    </template>
  </aside>
</template>

<style scoped>
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 40; }
.sf { position: fixed; top: 0; inset-inline-end: 0; bottom: 0; width: min(480px, 100vw); background: var(--card, #fff); z-index: 41;
  box-shadow: -8px 0 24px rgba(0,0,0,.15); padding: 16px 18px; overflow-y: auto; display: grid; align-content: start; gap: 12px; }
.sf h2 { font-size: 18px; margin: 0; }
.sf-head { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: 13px; }
.sf-cards { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.sf-card { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fffaf3; text-align: start; font: inherit; color: inherit; }
.sf-card.link { cursor: pointer; }
.sf-card small { color: var(--muted); }
.sf-sec h3 { font-size: 13px; color: var(--muted); margin: 0 0 6px; }
.sf-line { padding: 4px 0; border-bottom: 1px solid var(--line); }
.sf-row { display: flex; gap: 10px; align-items: center; width: 100%; border: 0; border-bottom: 1px solid var(--line); background: none; padding: 8px 0;
  text-align: start; font: inherit; color: inherit; cursor: pointer; }
.sf-row .grow { display: grid; gap: 2px; min-width: 0; }
.sf-row .ic { font-size: 18px; }
.bad-t { color: var(--bad); }
</style>
