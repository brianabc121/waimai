<script setup lang="ts">
// The bar at the top of every page of a merchant's people for its platform
// fees (docs/PLATFORM_FEE_DESIGN.md §4.8, §4.9): red while the merchant can
// only look, orange and yellow before that. That it is stopped everyone
// knows from their sign-in; how near it is only those who see the bills
// read (…/fees/state). Which bar shows is feeBar.ts.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { get } from '../api'
import { type FeeLock, type FeeState, feeBarOf, hideKey } from '../feeBar'
import { feeBarText } from '../feeLock'
import { feeRefused } from '../feeRefused'
import { aboutSome } from '../live'
import { t } from '../i18n'
import type { Badges } from '../badges'
import { can, currentHQ, currentRole, hqCan, reloadUser, session } from '../session'
import { dayOf } from './staff/time'

// store: a store's back office; hq: the head office; work: the workbench
// in a store's back office the state comes with the menu's numbers (`told`,
// badges.ts), and `ask` asks for it now
const props = defineProps<{ mode: 'store' | 'hq' | 'work'; told?: Badges['fees']; ask?: () => Promise<unknown> }>()
const route = useRoute()

const merchant = computed(() => props.mode === 'hq' ? currentHQ()?.merchant_id ?? 0 : currentRole()?.merchant_id ?? 0)
const lock = computed<FeeLock | null>(() => (props.mode === 'hq' ? currentHQ()?.fee_lock : currentRole()?.fee_lock) ?? null)
const sees = computed(() => props.mode === 'hq' ? !!currentHQ() : props.mode === 'store' && !!session.branchId && can('bills'))
const path = computed(() => !sees.value ? null : props.mode === 'hq' ? `/hq/${merchant.value}/fees/state` : null)

const state = ref<FeeState | null>(null)
let readAt = 0, soon = 0
async function read() {
  readAt = Date.now()
  if (props.ask) { await props.ask(); return }
  const p = path.value
  if (!p) { state.value = null; return }
  try { const s = await get<FeeState>(p); if (p === path.value) state.value = s } catch { /* the bar keeps what it has */ }
}
// again when the store changes, when the sign-in says something else, when
// a write was refused, on a hint of the stream, and on a new page if the
// last read is a minute old
const later = () => { clearTimeout(soon); soon = window.setTimeout(read, 2500) }
watch(path, () => { state.value = null; if (!props.ask) void read() }, { immediate: true })
watch(() => session.branchId, () => { state.value = null; if (props.ask) void read() })
watch(() => props.told, v => {
  if (!v) return
  readAt = Date.now()
  state.value = sees.value ? v.state ?? null : null
  const locked = v.state?.locked ?? v.locked
  if (locked !== undefined && locked !== !!lock.value) void reloadUser()
})
watch(() => [lock.value?.due, lock.value?.since, feeRefused.lock], later)
watch(() => route.path, () => { if (Date.now() - readAt > 60000) void read() })
// Most pages have no stream of their own and hear no hint: while the page
// is in view the bar looks again every half minute (in a store's back office
// the menu's numbers bring it), and has the sign-in
// read again when that no longer says what the server does (stopped, or
// working again)
const LOOK = 30000
let tick = 0
async function look() {
  if (document.visibilityState !== 'visible') return
  try {
    let locked: boolean
    if (path.value) {
      await read()
      if (!state.value) return
      locked = state.value.locked
    } else {
      const bid = session.branchId || currentRole()?.branch_id
      if (props.mode === 'hq' || !bid) return
      locked = !!(await get<{ fee_lock?: FeeLock | null }>(`/merchant/branches/${bid}/fees/lock`)).fee_lock
    }
    if (locked !== !!lock.value) await reloadUser()
  } catch { /* the next look */ }
}
// (an order's own changes, and a conversation's, are left to the next look)
const hint = (e: Event) => { if (!aboutSome(e)) later() }
onMounted(() => { window.addEventListener('live-refresh', hint); if (!props.ask) tick = window.setInterval(look, LOOK) })
onBeforeUnmount(() => { window.removeEventListener('live-refresh', hint); clearTimeout(soon); clearInterval(tick) })

const bar = computed(() => feeBarOf(lock.value, state.value))
// the merchant's own clock: until when, and which day "today" is
const tz = computed(() => state.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const text = computed(() => !bar.value ? '' : props.mode === 'work' && bar.value.kind === 'locked'
  ? t('fw.bar.work', { store: currentRole()?.branch_name ?? '' }) : feeBarText(bar.value, tz.value))
// a yellow bar can be put away for the day: the merchant's, not UTC's, which
// begins at 8 in the morning in Manila (review d70f746 F18-22)
const today = () => dayOf(Date.now(), tz.value)
const hidden = ref('')
const key = computed(() => bar.value ? hideKey(merchant.value, bar.value, today()) : '')
watch(key, k => { try { hidden.value = k && localStorage.getItem(k) ? k : '' } catch { hidden.value = '' } }, { immediate: true })
function hide() { hidden.value = key.value; try { localStorage.setItem(key.value, '1') } catch { /* this page only */ } }
const shown = computed(() => !!bar.value && !(bar.value.tone === 'yellow' && hidden.value === key.value))
// the fee page is where it is paid; on it the bar does not point at itself
const onFees = computed(() => route.path === '/merchant/fees' || route.path === '/hq/fees')
</script>

<template>
  <div v-if="shown && bar" class="fee-bar no-print" :class="bar.tone" role="status" data-testid="fee-bar" :data-kind="bar.kind" :data-tone="bar.tone">
    <span class="grow">{{ text }}</span>
    <template v-if="mode === 'store'">
      <router-link v-if="can('bills') && !onFees" class="btn small" to="/merchant/fees" data-testid="fee-bar-go">{{ t('fw.bar.go') }} ›</router-link>
      <span v-else-if="!can('bills')" class="small">{{ t('fw.bar.ask') }}</span>
    </template>
    <template v-else-if="mode === 'hq'">
      <router-link v-if="hqCan('hq.finance') && !onFees" class="btn small" to="/hq/fees" data-testid="fee-bar-go">{{ t('fw.bar.go') }} ›</router-link>
      <span v-else-if="!hqCan('hq.finance')" class="small">{{ t('fw.bar.hq') }}</span>
    </template>
    <button v-if="bar.tone === 'yellow'" type="button" class="btn link small" data-testid="fee-bar-hide" @click="hide">{{ t('fw.bar.hide') }}</button>
  </div>
</template>

<style scoped>
.fee-bar { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; padding: 9px 14px; font-size: 14px; line-height: 1.45; }
.fee-bar.red { background: #b3261e; color: #fff; }
.fee-bar.orange { background: #fbe3c2; color: #6b3a00; border-bottom: 1px solid #efc68b; }
.fee-bar.yellow { background: #fdf4c8; color: #5c4a00; border-bottom: 1px solid #eadf9a; }
.fee-bar .grow { flex: 1 1 260px; }
.fee-bar.red .btn { background: #fff; color: #b3261e; border-color: #fff; }
.fee-bar.red span.small { color: #ffe1de; }
</style>
