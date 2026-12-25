<script setup lang="ts">
// Its keeper's panel on an entry's page (docs/YELLOW_PAGES_DESIGN.md HY33,
// HY35, HY36, 效果图 06 ③): the yellow bar three people hung and the days
// they said it, 还在营业 (a person's, or one whose number was checked, takes
// a code again), 电话换了 to its edit page, 我们已经关门了 deletes it; every
// half year 还在营业吗; what people said is wrong, a better address or hours
// taken in with one tap or set aside. Never who said it.
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { prettyPhone } from '../../dial'
import { t } from '../../i18n'
import { confirmYp, deleteYp, hoursText, settleYpFlag, ypBarDays, ypDate, ypError, ypPhoneCheck, ypPhoneCode, type YpPage } from '../../yp'

const props = defineProps<{ e: YpPage }>()
const emit = defineEmits<{ changed: [note: string] }>()
const router = useRouter()
const busy = ref(false), error = ref('')
const flags = computed(() => props.e.mine?.flags)
const folded = computed(() => props.e.state === 'folded' && props.e.mine?.fold_why === 'flags')
const stale = computed(() => props.e.state === 'folded' && props.e.mine?.fold_why === 'stale')
const barOn = computed(() => !!flags.value?.bar && (!!flags.value.bar_until || folded.value))
const askOn = computed(() => !barOn.value && (!!flags.value?.ask || stale.value))
// a person's, or one a number of which took our code, says it with a code again
const needsCode = computed(() => props.e.kind === 'person' || props.e.marks.includes('phone'))
const until = computed(() => flags.value?.bar_until ? ypDate(flags.value.bar_until) : '')
const code = reactive({ open: false, phones: [] as string[], phone: '', sent: false, code: '', busy: false, error: '' })

async function still() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await confirmYp(props.e.code); emit('changed', t('yp.still_done')) } catch (err) {
    // its number takes our code first: pick one, then again
    if (err instanceof ApiError && err.code === 'YP_PHONE_UNCHECKED') {
      const ps = ((err.details as { phones?: string[] } | undefined)?.phones ?? [])
      Object.assign(code, { open: true, phones: ps, phone: ps[0] ?? '', sent: false, code: '', error: '' })
    } else error.value = ypError(err)
  }
  busy.value = false
}
async function sendCode() {
  if (!code.phone || code.busy) return
  code.busy = true; code.error = ''
  try {
    const r = await ypPhoneCode(code.phone, props.e.country)
    code.sent = true
    if (r.dev_code) code.code = r.dev_code
  } catch (err) { code.error = ypError(err) }
  code.busy = false
}
async function checkCode() {
  if (!code.code.trim() || code.busy) return
  code.busy = true; code.error = ''
  try {
    await ypPhoneCheck(code.phone, props.e.country, code.code.trim())
    await confirmYp(props.e.code)
    code.open = false
    emit('changed', t('yp.still_done'))
  } catch (err) { code.error = ypError(err) }
  code.busy = false
}
async function closed() {
  if (!window.confirm(t('yp.closed_confirm'))) return
  try { await deleteYp(props.e.code); void router.replace('/me/directory') } catch (err) { error.value = ypError(err) }
}
async function settle(id: number, adopt: boolean) {
  error.value = ''
  try { await settleYpFlag(props.e.code, id, adopt); emit('changed', '') } catch (err) { error.value = ypError(err) }
}
</script>

<template>
  <div v-if="barOn || askOn || flags?.open.length" class="yk" data-testid="yp-keep">
    <section v-if="barOn" class="card yk-bar" data-testid="yp-keep-bar" :data-bar="flags?.bar">
      <p class="yk-warn">⚠ <template v-if="folded">{{ t('yp.bar_folded_mine', { what: t('yp.fr.' + flags!.bar) }) }}</template>
        <template v-else>{{ t('yp.bar_mine', { what: t('yp.fr.' + flags!.bar), days: ypBarDays(flags!.bar_days), bar: t('yp.bar.' + flags!.bar), d: until }) }}</template></p>
    </section>
    <section v-if="barOn || askOn" class="card yk-still" data-testid="yp-keep-still">
      <h3>{{ t('yp.still_q') }}</h3>
      <p v-if="askOn" class="muted small">{{ t('yp.still_last', { d: ypDate(e.confirmed_at) }) }}</p>
      <button type="button" class="btn primary block" :disabled="busy" data-testid="yp-still" @click="still">{{ needsCode ? t('yp.still_code') : t('yp.still') }}</button>
      <template v-if="barOn">
        <router-link :to="`/directory/${e.code}/edit`" class="btn block yk-red" data-testid="yp-change-phone">{{ t('yp.change_phone') }}</router-link>
        <button type="button" class="btn block" data-testid="yp-closed-now" @click="closed">{{ t('yp.closed_now') }}</button>
      </template>
    </section>
    <section v-for="f in flags?.open ?? []" :key="f.id" class="card yk-flag" data-testid="yp-keep-flag" :data-reason="f.reason">
      <p class="yk-h">✎ {{ t('yp.flagged_x', { what: t('yp.fr.' + f.reason) }) }} <small>{{ ypDate(f.at) }}</small></p>
      <p v-if="f.note" class="yk-note">“{{ f.note }}”</p>
      <p v-if="f.fix?.address" class="yk-fix">{{ t('yp.fix_addr', { v: f.fix.address }) }}</p>
      <p v-if="f.fix?.hours" class="yk-fix">{{ t('yp.fix_hours', { v: hoursText(f.fix.hours) }) }}</p>
      <div class="yk-acts">
        <button v-if="f.fix && (f.fix.hours || (f.fix.address && e.place_mode === 'shop'))" type="button" class="btn primary small" data-testid="yp-adopt" @click="settle(f.id, true)">{{ t('yp.adopt') }}</button>
        <button type="button" class="btn small" data-testid="yp-ignore" @click="settle(f.id, false)">{{ t('yp.ignore') }}</button>
      </div>
    </section>
    <p v-if="error" class="bad small" data-testid="yp-keep-error">{{ error }}</p>
    <p class="muted small">{{ t('yp.flags_note') }}</p>

    <div v-if="code.open" class="sheet-mask ysheet" @click.self="code.open = false">
      <form class="sheet" data-testid="yp-code-sheet" @submit.prevent="code.sent ? checkCode() : sendCode()">
        <div class="sheet-head"><b>{{ t('yp.code_h') }}</b></div>
        <div class="sheet-body yk-code">
          <p class="muted small">{{ t('yp.claim_pick') }}</p>
          <label v-for="p in code.phones" :key="p" class="yk-pick"><input v-model="code.phone" type="radio" :value="p" :disabled="code.sent" /> {{ prettyPhone(p) }}</label>
          <input v-if="code.sent" v-model="code.code" inputmode="numeric" maxlength="8" :placeholder="t('yp.code_ph')" data-testid="yp-code-input" />
          <p v-if="code.error" class="bad small">{{ code.error }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="code.busy || !code.phone || (code.sent && !code.code.trim())" data-testid="yp-code-go">
          {{ code.sent ? t('yp.code_go') : t('yp.send_code') }}</button></div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.yk { display: grid; gap: 10px; }
.yk-bar { background: #fff8e1; border: 1px solid #f0d49a; }
.yk-warn { margin: 0; color: #7a4c00; line-height: 1.6; font-size: 14px; }
.yk-still { display: grid; gap: 8px; }
.yk-still h3 { margin: 0; font-size: 15px; }
.yk-still p { margin: 0; }
.yk-red { border-color: var(--red); color: var(--red); background: #fff; text-align: center; text-decoration: none; box-sizing: border-box; }
.yk-flag { display: grid; gap: 4px; }
.yk-flag p { margin: 0; }
.yk-h { font-weight: 600; font-size: 14px; }
.yk-h small { color: var(--muted); font-weight: 400; }
.yk-note { font-size: 14px; }
.yk-fix { font-size: 13.5px; color: #23784b; }
.yk-acts { display: flex; gap: 8px; margin-top: 4px; }
.bad { color: var(--red); margin: 0; }
.ysheet { z-index: 90; }
.yk-code { display: grid; gap: 8px; }
.yk-code p { margin: 0; }
.yk-pick { display: flex; gap: 8px; align-items: center; font-size: 15px; }
.yk-code input[inputmode] { font: inherit; font-size: 18px; letter-spacing: .2em; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; }
</style>
