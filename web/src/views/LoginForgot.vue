<script setup lang="ts">
// A forgotten password (docs/MERCHANT_SIGNUP_DESIGN.md §10.1): a code texted
// to the account's verified number, then a new password. Every other sign-in
// of the account ends. Accounts without a verified number ask their owner or
// the platform, as before.
import './signup/signupStrings'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ApiError, post } from '../api'
import { dialOf, e164, HOME_DIAL, phoneOk as validPhone, prettyPhone, SAMPLE, splitPhone } from '../dial'
import { t } from '../i18n'
import DialPicker from './DialPicker.vue'
import LangButton from './LangButton.vue'
import { guessCountry } from './signup/guess'

const dial = ref(HOME_DIAL)
let dialSet = false
function pickDial(d: string) { dial.value = d; dialSet = true }
onMounted(async () => { const cc = await guessCountry(); if (!dialSet) dial.value = dialOf(cc) })
const phone = ref(''), code = ref(''), password = ref('')
const sentTo = ref(''), devCode = ref(''), wait = ref(0)
const error = ref(''), busy = ref(false), done = ref(false), username = ref('')
let timer = 0
const full = computed(() => e164(dial.value, phone.value))
const phoneOk = computed(() => validPhone(dial.value, phone.value, true))
onBeforeUnmount(() => clearInterval(timer))

function takeCode() {
  const v = phone.value.trim().replace(/^00/, '+')
  if (!v.startsWith('+')) return
  const sp = splitPhone(v)
  if (sp && sp.local) { dial.value = sp.dial; dialSet = true; phone.value = sp.local }
}
function describe(e: unknown): string {
  if (!(e instanceof ApiError)) return String(e)
  switch (e.code) {
    case 'NETWORK': return t('offline')
    case 'PHONE_INVALID': return t('su.e.phone_bad')
    case 'PHONE_UNKNOWN': return t('fp.unknown')
    case 'OTP_INVALID': return t('su.e.bad_code')
    case 'OTP_WAIT': return t('su.e.wait')
    case 'OTP_DAILY_LIMIT': return t('su.e.daily')
    case 'SMS_FAILED': return t('su.e.sms')
    case 'VALIDATION': return t('su.e.password')
    case 'RATE_LIMITED': return t('su.e.try_again')
    default: return e.message
  }
}

async function sendCode() {
  error.value = ''
  takeCode()
  if (!phoneOk.value) { error.value = t('su.e.phone_bad'); return }
  if (wait.value > 0 || busy.value) return
  busy.value = true
  try {
    const r = await post<{ dev_code?: string }>('/auth/password/otp', { phone: full.value })
    sentTo.value = full.value
    devCode.value = r.dev_code ?? ''
    if (r.dev_code) code.value = r.dev_code
    wait.value = 60
    clearInterval(timer)
    timer = window.setInterval(() => { if (--wait.value <= 0) clearInterval(timer) }, 1000)
  } catch (e) { error.value = describe(e) } finally { busy.value = false }
}

async function save() {
  error.value = ''
  if (!/^\d{6}$/.test(code.value)) { error.value = t('su.e.code'); return }
  if (password.value.length < 8) { error.value = t('su.e.password'); return }
  busy.value = true
  try {
    const r = await post<{ username: string }>('/auth/password/reset', { phone: sentTo.value || full.value, code: code.value, password: password.value })
    username.value = r.username
    done.value = true
  } catch (e) { error.value = describe(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="phone login">
    <div class="section stack">
      <div class="row between"><h1>{{ t('fp.title') }}</h1><LangButton class="lang" /></div>
      <template v-if="done">
        <div class="banner ok" data-testid="fp-done">{{ t('fp.done') }}</div>
        <p v-if="username && username !== sentTo" class="muted small" data-testid="fp-username">{{ t('fp.username', { name: username }) }}</p>
        <RouterLink class="btn primary block big" to="/login" data-testid="fp-to-login">{{ t('fp.back') }}</RouterLink>
      </template>
      <form v-else class="stack" data-testid="forgot" @submit.prevent="sentTo ? save() : sendCode()">
        <p class="muted small" style="margin:0">{{ t('fp.hint') }}</p>
        <div v-if="error" class="banner bad" data-testid="fp-error">{{ error }}</div>
        <label class="field"><span>{{ t('su.phone') }}</span>
          <div class="fp-inp">
            <DialPicker :model-value="dial" :label="t('su.phone')" testid="fp-dial" @update:model-value="pickDial" />
            <input v-model="phone" type="tel" inputmode="tel" autocomplete="tel-national" maxlength="20" :placeholder="SAMPLE[dial] ?? ''" data-testid="fp-phone" @blur="takeCode" />
          </div>
        </label>
        <label class="field"><span>{{ t('su.code') }}</span>
          <div class="fp-inp">
            <input v-model="code" inputmode="numeric" maxlength="6" autocomplete="one-time-code" :placeholder="t('su.code_ph')" data-testid="fp-code"
              @input="code = code.replace(/[^0-9]/g, '')" />
            <button type="button" class="fp-act" :disabled="wait > 0 || busy" data-testid="fp-send" @click="sendCode">
              {{ wait > 0 ? t('su.resend_in', { n: wait }) : sentTo ? t('su.resend') : t('su.get_code') }}</button>
          </div>
          <small v-if="sentTo" class="muted">{{ t('su.sent', { phone: prettyPhone(sentTo) }) }}<template v-if="devCode"> · {{ t('dev_code') }} {{ devCode }}</template></small>
        </label>
        <label class="field"><span>{{ t('fp.new') }}</span>
          <input v-model="password" type="password" autocomplete="new-password" :placeholder="t('su.password_ph')" data-testid="fp-password" /></label>
        <button class="btn primary block big" :disabled="busy || !sentTo" data-testid="fp-save">{{ t('fp.save') }}</button>
        <RouterLink class="fp-back" to="/login">{{ t('fp.back') }}</RouterLink>
      </form>
    </div>
  </div>
</template>

<style scoped>
.fp-inp { display: flex; align-items: center; gap: 10px; border: 1px solid #d5d9de; border-radius: 10px; min-height: 46px; padding: 0 12px; background: #fff; }
.fp-inp:focus-within { border-color: var(--brand); box-shadow: 0 0 0 3px var(--brand-soft); }
.fp-inp input { border: 0; outline: 0; flex: 1; min-width: 0; font-size: 16px; padding: 0; background: none; min-height: 44px; }
.fp-act { border: 0; background: none; color: var(--brand); font-weight: 600; font-size: 14px; white-space: nowrap; cursor: pointer; }
.fp-act:disabled { color: #9aa1ab; font-weight: 400; cursor: default; }
.fp-back { display: block; text-align: center; color: var(--brand); font-size: 14px; }
@media (min-width: 768px) { .section { background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 28px; } }
</style>
