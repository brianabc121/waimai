<script setup lang="ts">
// 报错 (docs/YELLOW_PAGES_DESIGN.md HY33): what is wrong with an entry, for
// its lister to fix, never who said it; with the right address or hours its
// lister takes in with one tap. Three people saying it no longer answers,
// closed or moved in 30 days hang the yellow bar.
import { computed, reactive } from 'vue'
import { t } from '../../i18n'
import { YP_FLAG_REASONS, flagYp, ypFormError, type YpFlagReason, type YpHours, type YpPage } from '../../yp'

const props = defineProps<{ e: YpPage }>()
const emit = defineEmits<{ close: []; done: [note: string] }>()
const f = reactive({ reason: '' as YpFlagReason | '', note: '', address: '', days: [true, true, true, true, true, true, true], from: '', to: '', busy: false, error: '' })
const reasons = computed(() => YP_FLAG_REASONS.filter(r => r !== 'wrong_address' || props.e.place_mode === 'shop'))
const ok = computed(() => !!f.reason && (f.reason !== 'other' || !!f.note.trim()))
// days taken off, or one time only: without both times none of it could be sent, and nobody would be told
const halfHours = computed(() => f.reason === 'wrong_hours' && (!f.from || !f.to) && (!!f.from || !!f.to || f.days.includes(false)))

// the right hours, the days it opens and from when to when, all the same
function hours(): YpHours | undefined {
  if (f.reason !== 'wrong_hours' || !f.from || !f.to) return undefined
  return { mode: 'week', days: f.days.map(on => on ? [[f.from, f.to] as [string, string]] : []) }
}
async function send() {
  if (!ok.value || f.busy || !f.reason) return
  if (halfHours.value) { f.error = t('yp.flag_hours_need'); return }
  f.busy = true; f.error = ''
  try {
    await flagYp(props.e.code, { reason: f.reason, note: f.note.trim(), address: f.reason === 'wrong_address' ? f.address.trim() : undefined, hours: hours() })
    emit('done', t('yp.flag_done'))
  } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
</script>

<template>
  <div class="sheet-mask ysheet" @click.self="emit('close')">
    <form class="sheet" data-testid="yp-flag-sheet" @submit.prevent="send">
      <div class="sheet-head"><b>{{ t('yp.flag_h') }}</b></div>
      <div class="sheet-body yf">
        <p class="muted small">{{ t('yp.flag_sub') }}</p>
        <div class="yf-chips"><button v-for="r in reasons" :key="r" type="button" :class="{ on: f.reason === r }" :data-reason="r" @click="f.reason = r">{{ t('yp.fr.' + r) }}</button></div>
        <label v-if="f.reason === 'wrong_address'" class="yf-l">{{ t('yp.flag_addr') }}<input v-model="f.address" maxlength="200" data-testid="yp-flag-address" /></label>
        <div v-if="f.reason === 'wrong_hours'" class="yf-l">{{ t('yp.flag_hours') }}
          <div class="yf-days"><span class="muted small">{{ t('yp.flag_days') }}</span>
            <button v-for="(on, i) in f.days" :key="i" type="button" :class="{ on }" :data-day="i" @click="f.days[i] = !on">{{ t('yp.day.' + i) }}</button></div>
          <div class="yf-time"><input v-model="f.from" type="time" data-testid="yp-flag-from" /> – <input v-model="f.to" type="time" data-testid="yp-flag-to" /></div>
        </div>
        <textarea v-model="f.note" rows="3" maxlength="200" :placeholder="f.reason === 'other' ? t('yp.flag_note_need') : t('yp.flag_note')" data-testid="yp-flag-note"></textarea>
        <p v-if="f.error" class="bad small" data-testid="yp-flag-error">{{ f.error }}</p>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!ok || f.busy" data-testid="yp-flag-go">{{ t('yp.flag_go') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.ysheet { z-index: 90; }
.yf { display: grid; gap: 10px; }
.yf p { margin: 0; }
.yf-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.yf-chips button, .yf-days button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 14px; cursor: pointer; }
.yf-chips button.on, .yf-days button.on { border-color: var(--red); color: var(--red); background: #fff3ee; }
.yf-l { display: grid; gap: 6px; font-size: 14px; }
.yf-l input, .yf textarea { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; box-sizing: border-box; width: 100%; }
.yf-days { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.yf-days button { padding: 3px 9px; font-size: 13px; }
.yf-time { display: flex; align-items: center; gap: 8px; }
.yf-time input { width: auto; flex: 1; }
.bad { color: var(--red); }
</style>
