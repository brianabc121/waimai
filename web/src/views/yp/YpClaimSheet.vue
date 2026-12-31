<script setup lang="ts">
// Claiming an entry someone else listed (docs/YELLOW_PAGES_DESIGN.md HY39,
// HY40, HY43, 效果图 06 ②): 老板 or 店长, the code texted to one of its
// numbers that takes texts, and it is theirs; its number changed or a
// landline, the number it has now and photos to 平台客服 (the platform looks
// within 3 working days); one claimed by someone else, an appeal with proof
// sent the same way.
import { computed, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { askYpClaim, claimYp, ypClaimCode, ypFormError, type YpPage, type YpRole } from '../../yp'
import { useCodeWait } from './codeWait'

const props = defineProps<{ e: YpPage; appeal?: boolean }>()
const emit = defineEmits<{ close: []; done: [note: string] }>()
const mode = ref<'code' | 'photos' | 'appeal'>(props.appeal ? 'appeal' : 'code')
const phones = computed(() => props.e.masked ?? [])
const f = reactive({ role: 'owner' as YpRole, phone: Math.max(0, phones.value.findIndex(p => p.texts)), sent: false, code: '', busy: false, error: '' })
const ask = reactive({ phone: '', note: '', sent: false })
const wait = useCodeWait()

async function sendCode() {
  if (f.busy) return
  f.busy = true; f.error = ''
  try {
    const r = await ypClaimCode(props.e.code, f.phone)
    f.sent = true; f.code = r.dev_code ?? ''
    wait.sent(f.phone)
  } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
// the code did not come, or the number is no longer theirs: another one
function other() { f.sent = false; f.code = ''; f.error = '' }
async function claim() {
  if (!f.code.trim() || f.busy) return
  f.busy = true; f.error = ''
  try { await claimYp(props.e.code, { role: f.role, phone: f.phone, code: f.code.trim() }); emit('done', t('yp.claim_done')) } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
async function sendAsk() {
  if (f.busy || (mode.value === 'photos' && !ask.phone.trim())) return
  f.busy = true; f.error = ''
  try {
    await askYpClaim(props.e.code, { kind: mode.value === 'appeal' ? 'appeal' : 'photos', role: f.role, phone: ask.phone.trim() || undefined, country: props.e.country, note: ask.note.trim() || undefined })
    ask.sent = true
  } catch (err) { f.error = await ypFormError(err) }
  f.busy = false
}
</script>

<template>
  <div class="sheet-mask ysheet" @click.self="emit('close')">
    <div class="sheet" data-testid="yp-claim-sheet" :data-mode="mode">
      <div class="sheet-head"><b>{{ mode === 'appeal' ? t('yp.appeal_h') : mode === 'photos' ? t('yp.ask_photos_h') : t('yp.claim_title', { name: e.name }) }}</b></div>
      <div v-if="ask.sent" class="sheet-body yc">
        <p class="yc-ok" data-testid="yp-claim-asked">✓ {{ t('yp.ask_done') }}</p>
        <router-link to="/me/support/chat" class="btn primary block" data-testid="yp-claim-support">{{ t('yp.to_support') }}</router-link>
        <button type="button" class="btn block" @click="emit('done', t('yp.asked.' + (mode === 'appeal' ? 'appeal' : 'photos')))">{{ t('yp.ok') }}</button>
      </div>
      <form v-else class="sheet-body yc" @submit.prevent="mode === 'code' ? (f.sent ? claim() : sendCode()) : sendAsk()">
        <div class="yc-roles">
          <button v-for="r in (['owner', 'manager'] as const)" :key="r" type="button" :class="{ on: f.role === r }" :data-role="r" @click="f.role = r">{{ t('yp.role.' + r) }}</button>
        </div>
        <template v-if="mode === 'code'">
          <p v-if="phones.length === 1" class="muted small">{{ t('yp.claim_to', { n: phones[0].masked }) }}</p>
          <template v-else>
            <p class="muted small">{{ t('yp.claim_pick') }}</p>
            <label v-for="(p, i) in phones" :key="i" class="yc-pick"><input v-model="f.phone" type="radio" :value="i" :disabled="!p.texts || f.sent" /> {{ p.masked }}<small v-if="!p.texts"> · {{ t('yp.no_texts') }}</small></label>
          </template>
          <input v-if="f.sent" v-model="f.code" class="yc-code" inputmode="numeric" maxlength="8" :placeholder="t('yp.code_ph')" data-testid="yp-claim-code" />
          <p v-if="f.sent" class="yc-again small">
            <button type="button" class="lnk" :disabled="f.busy || wait.left(f.phone) > 0" data-testid="yp-claim-again" @click="sendCode">{{ wait.left(f.phone) ? t('yp.code_again_in', { n: wait.left(f.phone) }) : t('yp.code_again') }}</button>
            <button v-if="phones.filter(p => p.texts).length > 1" type="button" class="lnk" data-testid="yp-claim-other" @click="other">{{ t('yp.code_other') }}</button></p>
          <p class="small">{{ t('yp.claim_photos_q') }}<button type="button" class="lnk" data-testid="yp-claim-photos" @click="mode = 'photos'">{{ t('yp.claim_photos_go') }}</button>
            <span class="muted">（{{ t('yp.claim_photos_d') }}）</span></p>
          <p class="yc-after">✓ {{ t('yp.claim_after') }}</p>
        </template>
        <template v-else>
          <p v-if="mode === 'appeal'" class="small">{{ t('yp.appeal_d') }}</p>
          <p v-else class="small muted">{{ t('yp.claim_photos_d') }}</p>
          <label class="yc-l">{{ mode === 'appeal' ? t('yp.appeal_phone') : t('yp.ask_phone') }}
            <input v-model="ask.phone" type="tel" maxlength="30" data-testid="yp-claim-phone" /></label>
          <small v-if="mode === 'photos'" class="muted">{{ t('yp.ask_phone_d') }}</small>
          <textarea v-model="ask.note" rows="3" maxlength="500" :placeholder="t('yp.ask_note')" data-testid="yp-claim-note"></textarea>
        </template>
        <p v-if="f.error" class="bad small" data-testid="yp-claim-error">{{ f.error }}</p>
        <button v-if="mode === 'code'" class="btn primary block" :disabled="f.busy || !phones[f.phone]?.texts || (f.sent ? !f.code.trim() : wait.left(f.phone) > 0)" data-testid="yp-claim-go">
          {{ f.sent ? t('yp.claim_go') : wait.left(f.phone) ? t('yp.code_again_in', { n: wait.left(f.phone) }) : t('yp.send_code') }}</button>
        <button v-else class="btn primary block" :disabled="f.busy || (mode === 'photos' && !ask.phone.trim())" data-testid="yp-claim-ask">{{ t('yp.ask_send') }}</button>
      </form>
    </div>
  </div>
</template>

<style scoped>
.ysheet { z-index: 90; }
.yc { display: grid; gap: 10px; }
.yc p { margin: 0; line-height: 1.6; }
.yc-roles { display: grid; grid-template-columns: 1fr 1fr; border: 1px solid #e3d5c0; border-radius: 10px; overflow: hidden; }
.yc-roles button { border: 0; background: #fff; padding: 9px; font: inherit; font-size: 14.5px; color: #5b4636; cursor: pointer; }
.yc-roles button.on { background: #fdeee9; color: var(--red); font-weight: 600; box-shadow: inset 0 0 0 1.5px var(--red); }
.yc-pick { display: flex; gap: 8px; align-items: center; font-size: 15px; }
.yc-pick small { color: var(--muted); }
.yc-code { font: inherit; font-size: 20px; letter-spacing: .3em; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; }
.yc-after { background: #eef8f1; border: 1px solid #cfe9d8; border-radius: 10px; padding: 8px 10px; color: #23784b; font-size: 13px; }
.yc-ok { color: #23784b; }
.yc-again { display: flex; gap: 14px; }
.lnk:disabled { color: var(--muted); cursor: default; text-decoration: none; }
.yc-l { display: grid; gap: 4px; font-size: 14px; }
.yc-l input, .yc textarea { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; box-sizing: border-box; width: 100%; }
.lnk { border: 0; background: none; padding: 0; color: var(--red); font: inherit; cursor: pointer; min-height: 0; text-decoration: underline; }
.bad { color: var(--red); }
</style>
