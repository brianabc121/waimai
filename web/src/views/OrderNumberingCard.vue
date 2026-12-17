<script setup lang="ts">
// Store settings: the store code and the daily reset time of order numbers
// (docs/ORDER_TYPES_DESIGN.md §4) and of the store's number of the day, with
// the day on a 24-hour line (docs/ORDER_SEQ_DESIGN.md §4, mockup 07). A new
// reset time takes effect from the next business day.
import { computed, reactive, ref, watch } from 'vue'
import { put } from '../api'
import { t } from '../i18n'
import '../orderTypes'
import { typeColor } from '../orderTypes'
import '../seqWords'
import { openSpans, resetWhileOpen } from '../seqDay'
import type { Branch } from '../types'

const props = defineProps<{ branch: Branch }>()
const emit = defineEmits<{ saved: [b: Branch] }>()
const f = reactive({ store_code: '', day_reset_time: '04:00' })
watch(() => props.branch, b => { f.store_code = b.store_code ?? ''; f.day_reset_time = b.day_reset_next || b.day_reset_time || '04:00' }, { immediate: true })
const error = ref('')
const ok = ref(false)
const times = ['00:00', '01:00', '02:00', '03:00', '04:00', '05:00', '06:00', '07:00', '08:00']

async function save() {
  error.value = ''; ok.value = false
  try {
    const b = await put<Branch>(`/merchant/branches/${props.branch.id}/order-numbering`, { store_code: f.store_code, day_reset_time: f.day_reset_time })
    ok.value = true; later.value = !!b.day_reset_next; emit('saved', b)
  } catch (e) { error.value = (e as Error).message }
}
const code = () => (f.store_code || 'YPX').toUpperCase()
const later = ref(false)
// the 24-hour line: open hours, the reset time, and a warning when the count restarts while open
const spans = computed(() => openSpans(props.branch.open_time || '00:00', props.branch.close_time || '00:00'))
const pct = (m: number) => `${(m / 1440) * 100}%`
const resetAt = computed(() => { const [h, m] = f.day_reset_time.split(':').map(Number); return h * 60 + m })
const warn = computed(() => resetWhileOpen(props.branch.open_time || '00:00', props.branch.close_time || '00:00', f.day_reset_time))
</script>

<template>
  <form class="ox-panel stack" data-testid="order-numbering" @submit.prevent="save">
    <div class="ox-panel-h" style="margin:0"><h2>{{ t('ot.set.title') }}</h2><span class="grow"></span><button class="btn primary" data-testid="on-save">{{ t('save') }}</button></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="ok" class="banner ok">{{ later ? t('sq.set.saved_next') : t('saved') }}</div>
    <div class="grid2">
      <label class="field"><span>{{ t('ot.set.code') }}</span>
        <input v-model="f.store_code" name="store_code" maxlength="8" pattern="[A-Za-z0-9]{2,8}" required style="text-transform:uppercase" data-testid="store-code" />
        <small class="muted">{{ t('ot.set.code_hint') }}</small></label>
      <label class="field"><span>{{ t('ot.set.reset') }}</span>
        <select v-model="f.day_reset_time" name="day_reset_time" data-testid="reset-time"><option v-for="x in times" :key="x" :value="x">{{ x }}</option></select>
        <small class="muted">{{ t('ot.set.reset_hint') }}</small></label>
    </div>
    <div class="seqday" data-testid="seq-day">
      <h3 style="margin:0">{{ t('sq.set.seq_title') }} <span class="muted small" style="font-weight:400">#1 · #2 · #3 …</span></h3>
      <p class="muted small" style="margin:0">{{ t('sq.set.seq_hint') }}</p>
      <div v-if="branch.day_reset_next && branch.day_reset_from" class="banner info small" data-testid="reset-next">
        {{ t('sq.set.next', { day: branch.day_reset_from.slice(5), time: branch.day_reset_next, now: branch.day_reset_time || '04:00' }) }}</div>
      <div class="sdline" aria-hidden="true">
        <i v-for="(sp, i) in spans" :key="i" class="open" :style="{ insetInlineStart: pct(sp[0]), width: pct(sp[1] - sp[0]) }"></i>
        <i v-if="warn" class="hot" :style="{ insetInlineStart: pct(resetAt), width: pct(Math.max(0, (Number(warn[1].slice(0, 2)) * 60 + Number(warn[1].slice(3))) - resetAt)) }"></i>
        <b class="rst" :style="{ insetInlineStart: pct(resetAt) }"><span>{{ t('sq.set.reset_at', { time: f.day_reset_time }) }}</span></b>
      </div>
      <div class="sdaxis"><span v-for="h in [0, 6, 12, 18, 24]" :key="h" :style="{ insetInlineStart: pct(h * 60) }">{{ String(h).padStart(2, '0') }}:00</span></div>
      <div class="sdlegend small muted"><span><i class="open"></i>{{ t('sq.set.open') }} {{ branch.open_time }}–{{ branch.close_time }}</span></div>
      <div v-if="warn" class="banner warn small" data-testid="reset-warn">{{ t('sq.set.warn_open', { from: warn[0], to: warn[1] }) }}</div>
    </div>
    <h3 style="margin:4px 0 0">{{ t('ot.set.preview') }}</h3>
    <div class="onprev">
      <div><span class="ottag" :style="{ background: typeColor.dine_in }">{{ t('ot.t.dine_in') }}</span><b>DineIn-1</b><small class="muted">{{ t('ot.set.p_dine') }}</small></div>
      <div><span class="ottag" :style="{ background: typeColor.staff }">{{ t('ot.t.staff') }}</span><b data-testid="staff-preview">{{ code() }}000123</b><small class="muted">{{ t('ot.set.p_staff') }}</small></div>
      <div><span class="ottag" :style="{ background: typeColor.platform }">{{ t('ot.t.platform') }}</span><b>Grab GF-123</b></div>
      <div><span class="ottag" :style="{ background: typeColor.mall }">{{ t('ot.t.mall') }}</span><b>Hippo-1</b><small class="muted">{{ t('ot.set.p_mall') }}</small></div>
      <div><span class="ottag" :style="{ background: typeColor.web }">{{ t('ot.t.web') }}</span><b>Online-1</b><small class="muted">{{ t('ot.set.p_web') }}</small></div>
    </div>
    <p class="muted small" style="margin:0">{{ t('ot.set.note') }}</p>
  </form>
</template>

<style scoped>
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.onprev { display: grid; gap: 8px; }
.onprev > div { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; }
.onprev b { font-variant-numeric: tabular-nums; min-width: 110px; }
.seqday { display: grid; gap: 6px; }
.sdline { position: relative; height: 26px; border-radius: 6px; background: #efe9df; margin-top: 18px; }
.sdline .open { position: absolute; top: 0; bottom: 0; background: #e9b949; border-radius: 4px; }
.sdline .hot { position: absolute; top: 0; bottom: 0; background: repeating-linear-gradient(45deg, #c0392b 0 6px, #e46a5c 6px 12px); border-radius: 4px; }
.sdline .rst { position: absolute; top: -18px; bottom: -4px; width: 2px; background: #8b1d14; }
.sdline .rst span { position: absolute; top: 0; inset-inline-start: 4px; font-size: 12px; white-space: nowrap; color: #8b1d14; }
.sdaxis { position: relative; height: 16px; font-size: 11px; color: var(--muted); }
.sdaxis span { position: absolute; transform: translateX(-50%); }
.sdaxis span:first-child { transform: none; } .sdaxis span:last-child { transform: translateX(-100%); }
.sdlegend i { display: inline-block; width: 12px; height: 10px; border-radius: 2px; margin-inline-end: 4px; }
.sdlegend .open { background: #e9b949; }
.ottag { color: #fff; border-radius: 6px; padding: 1px 8px; font-size: 12px; font-weight: 700; white-space: nowrap; }
</style>
