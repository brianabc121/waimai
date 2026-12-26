<script setup lang="ts">
// Adding a mobile number to an account (docs/MERCHANT_SIGNUP_DESIGN.md §10.1):
// with a texted code. Then the number signs in like the username, and a
// forgotten password can be reset with it.
import '../signup/signupStrings'
import '../loginStrings'
import { onBeforeUnmount, ref } from 'vue'
import { ApiError, post } from '../../api'
import { browserCountry, CODES, prettyPhone } from '../../dial'
import { splitE164 } from '../../phone'
import { isPhoneCheck } from '../../phoneMsg'
import { t } from '../../i18n'
import { reloadUser, session } from '../../session'
import PhoneInput from '../PhoneInput.vue'

const emit = defineEmits<{ (e: 'close'): void }>()
const cc = browserCountry()
// the box starts on the country of the number there is, else where the browser is
const country = splitE164(session.user?.phone ?? '')?.country || (CODES[cc] ? cc : 'PH')
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const phone = ref(''), code = ref(''), password = ref('')
const sentTo = ref(''), devCode = ref(''), wait = ref(0)
const error = ref(''), notice = ref(''), busy = ref(false)
const changing = ref(!session.user?.phone_verified)
let timer = 0
onBeforeUnmount(() => clearInterval(timer))
function describe(e: unknown): string {
  if (!(e instanceof ApiError)) return String(e)
  if (isPhoneCheck(e.code)) { phoneBox.value?.showError(e.code, e.details); return '' }
  switch (e.code) {
    case 'PHONE_TAKEN': return t('pb.taken')
    case 'OTP_INVALID': return t('su.e.bad_code')
    case 'OTP_WAIT': return t('su.e.wait')
    case 'OTP_DAILY_LIMIT': return t(e.details?.retry === 'hour' ? 'su.e.hour' : 'su.e.daily')
    case 'SMS_FAILED': return t('su.e.sms')
    case 'BAD_PASSWORD': return t('lg.bad_password')
    default: return e.message
  }
}
async function sendCode() {
  error.value = ''; notice.value = ''
  if (!phoneBox.value?.check()) return
  busy.value = true
  try {
    const r = await post<{ dev_code?: string }>('/auth/phone/otp', { phone: phone.value })
    sentTo.value = phone.value
    devCode.value = r.dev_code ?? ''
    if (r.dev_code) code.value = r.dev_code
    wait.value = 60
    clearInterval(timer)
    timer = window.setInterval(() => { if (--wait.value <= 0) clearInterval(timer) }, 1000)
  } catch (e) { error.value = describe(e) } finally { busy.value = false }
}
async function bind() {
  if (!/^\d{6}$/.test(code.value)) { error.value = t('su.e.code'); return }
  if (!password.value) { error.value = t('pb.password_need'); return }
  busy.value = true; error.value = ''
  try {
    const r = await post<{ phone: string }>('/auth/phone/bind', { phone: sentTo.value, code: code.value, password: password.value })
    await reloadUser()
    notice.value = t('pb.done', { phone: prettyPhone(r.phone) })
    changing.value = false; sentTo.value = ''; code.value = ''; phone.value = ''; devCode.value = ''; password.value = ''
  } catch (e) { error.value = describe(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="pb-mask" @click="emit('close')"></div>
  <form class="pb-box card stack" data-testid="phone-dialog" @submit.prevent="sentTo ? bind() : sendCode()">
    <h2>{{ t('pb.title') }}</h2>
    <div v-if="notice" class="banner ok" data-testid="pb-done">{{ notice }}</div>
    <template v-if="session.user?.phone_verified && session.user.phone">
      <div class="row between"><span data-testid="pb-current">{{ t('pb.current', { phone: prettyPhone(session.user.phone) }) }}</span>
        <button v-if="!changing" type="button" class="btn link" data-testid="pb-change" @click="changing = true">{{ t('pb.change') }}</button></div>
    </template>
    <p v-else class="muted small" style="margin:0">{{ t('pb.none') }}</p>
    <template v-if="changing">
      <PhoneInput ref="phoneBox" v-model="phone" class="pb-pinp" use="sms" required :country="country" :label="t('su.phone')" :dial-label="t('su.phone')"
        testid="pb-phone" dial-testid="pb-dial" />
      <div class="pb-inp">
        <input v-model="code" inputmode="numeric" maxlength="6" autocomplete="one-time-code" :placeholder="t('su.code_ph')" data-testid="pb-code"
          @input="code = code.replace(/[^0-9]/g, '')" />
        <button type="button" class="pb-act" :disabled="wait > 0 || busy" data-testid="pb-send" @click="sendCode">
          {{ wait > 0 ? t('su.resend_in', { n: wait }) : sentTo ? t('su.resend') : t('su.get_code') }}</button>
      </div>
      <small v-if="devCode" class="muted">{{ t('dev_code') }} {{ devCode }}</small>
      <div class="pb-inp">
        <input v-model="password" type="password" autocomplete="current-password" :placeholder="t('pb.password')" data-testid="pb-password" />
      </div>
      <small class="muted">{{ t('pb.password_hint') }}</small>
    </template>
    <div v-if="error" class="banner bad" data-testid="pb-error">{{ error }}</div>
    <div class="row" style="justify-content:flex-end;gap:8px">
      <button type="button" class="btn" @click="emit('close')">{{ t('close') }}</button>
      <button v-if="changing" class="btn primary" :disabled="busy || !sentTo" data-testid="pb-bind">{{ t('pb.bind') }}</button>
    </div>
  </form>
</template>

<style scoped>
.pb-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 40; }
.pb-box { position: fixed; left: 50%; top: 14vh; transform: translateX(-50%); width: min(400px, calc(100vw - 32px)); z-index: 41; }
.pb-box h2 { margin: 0; font-size: 17px; }
.pb-inp { display: flex; align-items: center; gap: 10px; border: 1px solid #d5d9de; border-radius: 10px; min-height: 44px; padding: 0 12px; }
.pb-inp:focus-within { border-color: var(--brand); }
.pb-inp input { border: 0; outline: 0; flex: 1; min-width: 0; font-size: 16px; padding: 0; background: none; min-height: 42px; }
.pb-pinp :deep(.pi-row) { gap: 10px; border-color: #d5d9de; padding: 0 12px; }
.pb-act { border: 0; background: none; color: var(--brand); font-weight: 600; font-size: 14px; white-space: nowrap; cursor: pointer; }
.pb-act:disabled { color: #9aa1ab; font-weight: 400; cursor: default; }
</style>
