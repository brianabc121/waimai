<script setup lang="ts">
// The second step of a sign-in (docs/SECURITY_DESIGN.md SEC-6): the code
// from the authenticator app or a backup code; or, for an account that must
// have two steps and has not set them up, the setup first and then the
// backup codes, shown once.
import QRCode from 'qrcode'
import { onMounted, ref, watch } from 'vue'
import { ApiError } from '../api'
import { t } from '../i18n'
import { loginCode, type SignInStep } from '../session'
import BackupCodes from './BackupCodes.vue'
import './twoStepStrings'

const props = defineProps<{ step: SignInStep }>()
// back with a reason: the page before says it, as this form is gone (F03-24)
const emit = defineEmits<{ (e: 'done'): void; (e: 'back', why?: string): void }>()

const code = ref(props.step.dev_code ?? '')
const backup = ref(false)
const error = ref('')
const busy = ref(false)
const qr = ref('')
const codes = ref<string[] | null>(null)

onMounted(async () => {
  if (props.step.setup) qr.value = await QRCode.toDataURL(props.step.setup.uri, { margin: 1, width: 200 })
  if (code.value.length === 6) void submit()
})

// six digits are the whole code: no need to press the button
watch(code, c => { if (!backup.value && /^\d{6}$/.test(c.replace(/\s/g, '')) && !busy.value) void submit() })

function errText(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  if (e.code === 'TWO_STEP_INVALID') return t('ts.bad_code')
  if (e.code === 'TWO_STEP_EXPIRED') return t('ts.expired')
  if (e.code === 'ACCOUNT_LOCKED') return t('ts.locked')
  return e.message
}

async function submit() {
  busy.value = true; error.value = ''
  try {
    // what is checked is what is sent: spaces never count (F03-24)
    const got = await loginCode(props.step.ticket, code.value.replace(/\s/g, ''))
    if (got) codes.value = got
    else emit('done')
  } catch (e) {
    code.value = ''
    if (e instanceof ApiError && e.code === 'TWO_STEP_EXPIRED') { emit('back', errText(e)); return }
    error.value = errText(e)
  } finally { busy.value = false }
}
</script>

<template>
  <BackupCodes v-if="codes" :codes="codes" first @done="emit('done')" />
  <form v-else class="stack" data-testid="two-step" @submit.prevent="submit">
    <template v-if="step.setup">
      <h2 class="tsh">{{ t('ts.setup_title') }}</h2>
      <p class="small muted" style="margin:0">{{ t('ts.setup_hint') }}</p>
      <ol class="small tsol">
        <li>{{ t('ts.setup_1') }}</li>
        <li>{{ t('ts.setup_2') }}</li>
        <li>{{ t('ts.setup_3') }}</li>
      </ol>
      <img v-if="qr" :src="qr" class="tsqr" alt="" />
      <div class="small muted">{{ t('ts.secret') }} <code class="tssecret" data-testid="two-step-secret">{{ step.setup.secret }}</code></div>
    </template>
    <template v-else>
      <h2 class="tsh">{{ t('ts.code_title') }}</h2>
      <p class="small muted" style="margin:0">{{ t(backup ? 'ts.backup_hint' : 'ts.code_hint') }}</p>
    </template>
    <div v-if="error" class="banner bad" data-testid="two-step-error">{{ error }}</div>
    <input v-model="code" class="tscode" :inputmode="backup ? 'text' : 'numeric'" autocomplete="one-time-code" :maxlength="backup ? 12 : 6"
      :placeholder="backup ? 'xxxx-xxxx' : '000000'" required data-testid="two-step-code" />
    <button class="btn primary block big" :disabled="busy || !code" data-testid="two-step-submit">{{ t('ts.confirm') }}</button>
    <div class="row between small">
      <button v-if="!step.setup" type="button" class="btn link" data-testid="two-step-backup" @click="backup = !backup; code = ''">{{ t(backup ? 'ts.use_app' : 'ts.use_backup') }}</button>
      <button type="button" class="btn link" @click="emit('back')">{{ t('ts.back') }}</button>
    </div>
  </form>
</template>

<style scoped>
.tsh { margin: 0; font-size: 18px; }
.tsol { margin: 0; padding-left: 20px; line-height: 1.7; }
.tsqr { width: 200px; height: 200px; align-self: center; border: 1px solid var(--line); border-radius: 8px; }
.tssecret { font-size: 13px; word-break: break-all; user-select: all; }
.tscode { letter-spacing: 6px; font-size: 22px; text-align: center; font-variant-numeric: tabular-nums; }
</style>
