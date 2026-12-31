<script setup lang="ts">
// The person's own two-step sign-in (docs/SECURITY_DESIGN.md SEC-6): turn
// it on with an authenticator app, get new backup codes, turn it off.
// Platform administrators and news editors must keep it on.
import QRCode from 'qrcode'
import { onMounted, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { t } from '../i18n'
import BackupCodes from './BackupCodes.vue'
import './twoStepStrings'
import './loginStrings'

const emit = defineEmits<{ (e: 'close'): void }>()

interface State { on: boolean; since?: string; required: boolean; backup_left: number }
const state = ref<State | null>(null)
// what the form is doing: nothing, turning on, new backup codes, turning off
const mode = ref<'' | 'on' | 'codes' | 'off'>('')
const setup = ref<{ secret: string; uri: string; dev_code?: string } | null>(null)
const qr = ref('')
const code = ref(''), password = ref('')
const codes = ref<string[] | null>(null)
const error = ref(''), busy = ref(false)

async function load() {
  try { state.value = await get<State>('/auth/two-step') } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

async function start(m: 'on' | 'codes' | 'off') {
  mode.value = m; code.value = ''; password.value = ''; error.value = ''
  if (m !== 'on') return
  try {
    setup.value = await post('/auth/two-step/new', {})
    qr.value = await QRCode.toDataURL(setup.value!.uri, { margin: 1, width: 200 })
    if (setup.value!.dev_code) code.value = setup.value!.dev_code
  } catch (e) { error.value = (e as Error).message }
}

function errText(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  if (e.code === 'TWO_STEP_INVALID') return t('ts.bad_code')
  if (e.code === 'BAD_PASSWORD') return t('lg.bad_password')
  if (e.code === 'ACCOUNT_LOCKED') return t('ts.locked')
  return e.message
}

async function submit() {
  busy.value = true; error.value = ''
  try {
    if (mode.value === 'on') {
      codes.value = (await post<{ backup_codes: string[] }>('/auth/two-step/on', { secret: setup.value?.secret, code: code.value, password: password.value })).backup_codes
    } else if (mode.value === 'codes') {
      codes.value = (await post<{ backup_codes: string[] }>('/auth/two-step/backup-codes', { code: code.value, password: password.value })).backup_codes
    } else {
      await post('/auth/two-step/off', { code: code.value, password: password.value })
      mode.value = ''
    }
    await load()
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
function codesSeen() { codes.value = null; mode.value = '' }
</script>

<template>
  <div class="drawer-mask" @click="emit('close')"></div>
  <div class="tsbox card stack" role="dialog" aria-modal="true" data-testid="two-step-dialog">
    <BackupCodes v-if="codes" :codes="codes" :first="mode === 'on'" @done="codesSeen" />
    <template v-else>
      <div class="row between"><h2>{{ t('ts.title') }}</h2>
        <span v-if="state" class="tag" :class="state.on ? 'ok' : 'warn'" data-testid="two-step-state">{{ t(state.on ? 'ts.is_on' : 'ts.is_off') }}</span></div>
      <p class="muted small" style="margin:0">{{ t('ts.what') }}</p>
      <div v-if="state?.on && !mode" class="small">{{ t('ts.backup_left', { n: state.backup_left }) }}</div>
      <form v-if="mode" class="stack" @submit.prevent="submit">
        <template v-if="mode === 'on' && setup">
          <ol class="small tsol"><li>{{ t('ts.setup_1') }}</li><li>{{ t('ts.setup_2') }}</li><li>{{ t('ts.setup_3') }}</li></ol>
          <img v-if="qr" :src="qr" class="tsqr" alt="" />
          <div class="small muted">{{ t('ts.secret') }} <code class="tssecret" data-testid="two-step-secret">{{ setup.secret }}</code></div>
        </template>
        <p v-else class="small muted" style="margin:0">{{ t('ts.again') }}</p>
        <label class="field"><span>{{ t(mode === 'on' ? 'ts.code_now' : 'ts.code_or_backup') }}</span>
          <input v-model="code" autocomplete="one-time-code" :inputmode="mode === 'on' ? 'numeric' : 'text'" maxlength="12" required data-testid="two-step-code" /></label>
        <label class="field"><span>{{ t('password') }}</span>
          <input v-model="password" type="password" autocomplete="current-password" required data-testid="two-step-password" /></label>
        <div v-if="error" class="banner bad" data-testid="two-step-error">{{ error }}</div>
        <div class="row" style="justify-content:flex-end;gap:8px">
          <button type="button" class="btn" @click="mode = ''">{{ t('ts.back') }}</button>
          <button class="btn primary" :class="{ danger: mode === 'off' }" :disabled="busy || !code || !password" data-testid="two-step-save">{{ t(mode === 'off' ? 'ts.turn_off' : 'ts.confirm') }}</button>
        </div>
      </form>
      <template v-else-if="state">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div class="row wrap" style="gap:8px">
          <button v-if="!state.on" class="btn primary" data-testid="two-step-start" @click="start('on')">{{ t('ts.turn_on') }}</button>
          <button v-if="state.on" class="btn" data-testid="two-step-new-codes" @click="start('codes')">{{ t('ts.new_codes') }}</button>
          <button v-if="state.on && !state.required" class="btn" data-testid="two-step-off" @click="start('off')">{{ t('ts.turn_off') }}</button>
        </div>
        <p v-if="state.required" class="small muted" style="margin:0">{{ t('ts.required') }}</p>
        <div class="row" style="justify-content:flex-end"><button class="btn" @click="emit('close')">{{ t('ts.close') }}</button></div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 40; }
.tsbox { position: fixed; left: 50%; top: 8vh; transform: translateX(-50%); width: min(440px, calc(100vw - 32px)); max-height: 86vh; overflow: auto; z-index: 41; }
.tsbox h2 { margin: 0; font-size: 17px; }
.tsol { margin: 0; padding-left: 20px; line-height: 1.7; }
.tsqr { width: 200px; height: 200px; align-self: center; border: 1px solid var(--line); border-radius: 8px; }
.tssecret { font-size: 13px; word-break: break-all; user-select: all; }
</style>
