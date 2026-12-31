<script setup lang="ts">
// 这是我的私人号码，我没登过 (docs/YELLOW_PAGES_DESIGN.md HY34): one whose
// private number is on an entry proves it with the code we text it; its
// numbers are hidden at once (号码核对中) and the platform takes it off.
import { computed, reactive } from 'vue'
import { t } from '../../i18n'
import { complainYpNumber, ypFormError, ypNumberCode, type YpPage } from '../../yp'
import { useCodeWait } from './codeWait'

const props = defineProps<{ e: YpPage }>()
const emit = defineEmits<{ close: []; done: [note: string] }>()
const phones = computed(() => props.e.masked ?? [])
const f = reactive({ phone: Math.max(0, phones.value.findIndex(p => p.texts)), sent: false, code: '', busy: false, error: '' })

const wait = useCodeWait()

async function sendCode() {
  if (f.busy) return
  f.busy = true; f.error = ''
  try {
    const r = await ypNumberCode(props.e.code, f.phone)
    f.sent = true; f.code = r.dev_code ?? ''
    wait.sent(f.phone)
  } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
// the code went to the wrong one: another number
function other() { f.sent = false; f.code = ''; f.error = '' }
async function go() {
  if (!f.sent) return sendCode()
  if (f.busy) return
  f.busy = true; f.error = ''
  try {
    await complainYpNumber(props.e.code, f.phone, f.code.trim())
    emit('done', t('yp.num_done'))
  } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
</script>

<template>
  <div class="sheet-mask ysheet" @click.self="emit('close')">
    <form class="sheet" data-testid="yp-number-sheet" @submit.prevent="go">
      <div class="sheet-head"><b>{{ t('yp.my_number') }}</b></div>
      <div class="sheet-body yn">
        <p class="small">{{ t('yp.num_d') }}</p>
        <p class="muted small">{{ t('yp.num_pick') }}</p>
        <label v-for="(p, i) in phones" :key="i" class="yn-pick"><input v-model="f.phone" type="radio" :value="i" :disabled="!p.texts || f.sent" /> {{ p.masked }}<small v-if="!p.texts"> · {{ t('yp.no_texts') }}</small></label>
        <input v-if="f.sent" v-model="f.code" class="yn-code" inputmode="numeric" maxlength="8" :placeholder="t('yp.code_ph')" data-testid="yp-number-code" />
        <p v-if="f.sent" class="yn-again small">
          <button type="button" class="lnk" :disabled="f.busy || wait.left(f.phone) > 0" data-testid="yp-number-again" @click="sendCode">{{ wait.left(f.phone) ? t('yp.code_again_in', { n: wait.left(f.phone) }) : t('yp.code_again') }}</button>
          <button v-if="phones.filter(p => p.texts).length > 1" type="button" class="lnk" data-testid="yp-number-other" @click="other">{{ t('yp.code_other') }}</button></p>
        <p v-if="f.error" class="bad small" data-testid="yp-number-error">{{ f.error }}</p>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="f.busy || !phones[f.phone]?.texts || (f.sent ? !f.code.trim() : wait.left(f.phone) > 0)" data-testid="yp-number-go">
        {{ f.sent ? t('yp.num_go') : wait.left(f.phone) ? t('yp.code_again_in', { n: wait.left(f.phone) }) : t('yp.send_code') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.ysheet { z-index: 90; }
.yn { display: grid; gap: 8px; }
.yn p { margin: 0; line-height: 1.6; }
.yn-pick { display: flex; gap: 8px; align-items: center; font-size: 15px; }
.yn-pick small { color: var(--muted); }
.yn-code { font: inherit; font-size: 20px; letter-spacing: .3em; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; }
.yn-again { display: flex; gap: 14px; }
.lnk { border: 0; background: none; padding: 0; color: var(--red); font: inherit; cursor: pointer; min-height: 0; text-decoration: underline; }
.lnk:disabled { color: var(--muted); cursor: default; text-decoration: none; }
.bad { color: var(--red); }
</style>
