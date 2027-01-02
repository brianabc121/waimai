<script setup lang="ts">
// 我的账号, on 设置 (docs/MERCHANT_FEATURES_DESIGN.md §22.5): with 员工 off
// there is no staff page, and the owner changes their own name, number,
// sign-in name and password here. The server's writes are the staff page's.
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, patch, post } from '../api'
import { t } from '../i18n'
import { isPhoneCheck, phoneApiText } from '../phoneMsg'
import { session, storeCountry } from '../session'
import type { StaffMember } from '../types'
import PhoneInput from './PhoneInput.vue'
import './work/strings'
import './loginStrings'
import './twoStepStrings'

const props = defineProps<{ branchId: number }>()
const me = ref<StaffMember | null>(null)
const f = reactive({ display_name: '', username: '', phone: '', cur: '', pw: '', busy: false, error: '', done: '' })
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const at = computed(() => `/merchant/branches/${props.branchId}/staff`)

async function load() {
  const r = await get<{ staff: StaffMember[] }>(at.value)
  me.value = r.staff.find(m => m.id === session.user?.id) ?? null
  if (me.value) Object.assign(f, { display_name: me.value.display_name, username: me.value.username, phone: me.value.phone })
}
onMounted(() => load().catch(e => { f.error = (e as Error).message }))

function errText(e: unknown) {
  const code = e instanceof ApiError ? e.code : ''
  if (e instanceof ApiError && isPhoneCheck(code)) { phoneBox.value?.showError(code, e.details); return phoneApiText(e, 'contact', storeCountry()) }
  if (code === 'BAD_PASSWORD') return t('lg.bad_password')
  if (code === 'ACCOUNT_LOCKED') return t('ts.locked')
  const k = 'st.e.' + code
  return t(k) !== k ? t(k) : (e as Error).message
}
async function act(fn: () => Promise<unknown>, done: string) {
  Object.assign(f, { busy: true, error: '', done: '' })
  try { await fn(); await load(); f.done = done } catch (e) { f.error = errText(e) }
  f.busy = false
}
function save() {
  if (f.phone && phoneBox.value && !phoneBox.value.check()) return
  void act(() => patch(`${at.value}/${me.value!.id}`, { username: f.username, display_name: f.display_name, phone: f.phone }), t('st.saved'))
}
const savePw = () => act(async () => {
  await post(`${at.value}/${me.value!.id}/password`, { password: f.pw, current: f.cur })
  f.cur = ''; f.pw = ''
}, t('st.own_pw_done'))
</script>

<template>
  <div class="ox-panel stack" data-testid="my-account">
    <h2>{{ t('set.mine') }}</h2>
    <p class="muted small" style="margin:0">{{ t('set.mine_hint') }}</p>
    <div v-if="f.error" class="banner bad" data-testid="my-account-error">{{ f.error }}</div>
    <div v-if="f.done" class="banner ok" data-testid="my-account-done">{{ f.done }}</div>
    <template v-if="me">
      <form class="two" @submit.prevent="save">
        <label class="field"><span>{{ t('display_name') }}</span><input v-model="f.display_name" name="display_name" required /></label>
        <label class="field"><span>{{ t('st.username') }}</span><input v-model="f.username" name="username" required autocapitalize="none" autocomplete="username" /></label>
        <div class="field"><span>{{ t('phone') }}</span><PhoneInput ref="phoneBox" v-model="f.phone" :country="storeCountry()" :label="t('phone')" :input-attrs="{ name: 'phone' }" testid="my-phone" /></div>
        <div class="end"><button class="btn primary" :disabled="f.busy" data-testid="my-account-save">{{ t('save') }}</button></div>
      </form>
      <form class="two line" @submit.prevent="savePw">
        <label class="field"><span>{{ t('st.cur_pw') }}</span><input v-model="f.cur" name="current_password" type="password" autocomplete="current-password" required /></label>
        <label class="field"><span>{{ t('st.new_pw') }}</span><input v-model="f.pw" name="new_password" type="password" minlength="8" autocomplete="new-password" required /></label>
        <div class="end"><button class="btn" :disabled="f.busy || f.pw.length < 8 || !f.cur" data-testid="my-pw-save">{{ t('set.mine_pw') }}</button></div>
      </form>
    </template>
  </div>
</template>

<style scoped>
.two { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 16px; align-items: end; }
.two .field { display: grid; gap: 4px; margin: 0; }
.two .field > span { font-size: 13px; color: var(--muted); }
.line { border-top: 1px solid var(--line); padding-top: 14px; }
@media (max-width: 640px) { .two { grid-template-columns: minmax(0, 1fr); } }
</style>
