<script setup lang="ts">
// Topping up the 个人推广金 (docs/LISTING_ADS_DESIGN.md TG94, 效果图 04 ④):
// there is no paying online, so the person transfers to one of the
// platform's accounts and says here how much, from which account of theirs
// (what is paid back goes only there, TG95), when, the reference's last
// characters, and a screenshot; it counts once the platform confirms it
// arrived. A screenshot is for one transfer, here or anywhere (W83).
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { exactMinor } from '../../amountText'
import { blob } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { shrink } from '../../photo'
import { refused, stableKey } from '../../retry'
import { addTgcProof, sendTopup, tbError, type TgcPage } from '../../tgBoost'

const props = defineProps<{ page: TgcPage; available: number }>()
// close says unsure when an answer was lost: the top-up may be there all the same, so the page reads it again (review bea0966 F25b-23)
const emit = defineEmits<{ close: [unsure: boolean]; sent: [] }>()
const cur = computed(() => props.page.currency)
const lim = computed(() => props.page.limits)
const accounts = computed(() => props.page.accounts)
const picked = ref(props.page.accounts[0]?.id ?? 0)
const qr = ref('')
const presets = computed(() => [10000, 20000, 50000, 100000].filter(v => !lim.value || (v >= lim.value.topup_min && v <= lim.value.topup_max)))
const local = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
const f = reactive({ amount: '', own: false, payer: '', time: local(new Date()), ref: '', proof: 0, shot: '' })
const error = ref(''), busy = ref(false), shooting = ref(false)
const keys = stableKey()
let unsure = false
let gone = false

watch(picked, async id => {
  if (qr.value) { URL.revokeObjectURL(qr.value); qr.value = '' }
  if (!accounts.value.find(x => x.id === id)?.qr) return
  try {
    const u = await blob(`/customer/tg/accounts/${id}/qr`)
    if (gone || picked.value !== id) URL.revokeObjectURL(u); else qr.value = u
  } catch { /* the account's number is shown all the same */ }
}, { immediate: true })
onBeforeUnmount(() => {
  gone = true
  if (qr.value) URL.revokeObjectURL(qr.value)
  if (f.shot) URL.revokeObjectURL(f.shot)
})

async function addShot(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || shooting.value) return
  shooting.value = true; error.value = ''
  try {
    const small = await shrink(file)
    const r = await addTgcProof(small)
    if (f.shot) URL.revokeObjectURL(f.shot)
    f.proof = r.id; f.shot = URL.createObjectURL(small)
  } catch (e) { error.value = tbError(e) } finally { shooting.value = false }
}

async function submit() {
  if (busy.value) return
  error.value = ''
  const amount = exactMinor(f.amount)
  if (!amount) { error.value = t('tb.e.money'); return }
  if (f.payer.trim().length < 4) { error.value = t('tb.p.e_payer'); return }
  if (!f.time) { error.value = t('tb.p.e_time'); return }
  if (!/^[0-9A-Za-z]{4,8}$/.test(f.ref.trim())) { error.value = t('tb.p.e_ref'); return }
  if (!f.proof) { error.value = t('tb.p.e_shot'); return }
  const body = { amount, account_id: picked.value, paid_at: new Date(f.time).toISOString(), ref_tail: f.ref.trim(), payer: f.payer.trim(), proof_id: f.proof, note: '' }
  busy.value = true
  try {
    await sendTopup(body, keys.for(body))
    keys.done()
    emit('sent')
  } catch (e) {
    // a refusal says nothing of the one before it whose answer was lost: that may be in, and the page is read again when
    // this closes (review 1184f67 F25a-5)
    if (refused(e)) keys.done(); else unsure = true
    error.value = tbError(e)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" data-testid="tb-pay" @click.self="busy || emit('close', unsure)">
    <form class="sheet" @submit.prevent="submit">
      <div class="sheet-head"><b>{{ t('tb.p.title') }}</b></div>
      <div class="sheet-body stack">
        <div v-if="!accounts.length" class="banner bad" data-testid="tb-pay-none">{{ t('tb.p.no_account') }}</div>
        <template v-else>
          <section>
            <h3>{{ t('tb.p.step1') }}</h3>
            <div v-if="accounts.length > 1" class="chips" role="radiogroup">
              <label v-for="a in accounts" :key="a.id" class="chip" :class="{ on: picked === a.id }"><input v-model="picked" type="radio" :value="a.id" hidden />{{ a.title }}</label>
            </div>
            <div v-for="a in accounts.filter(x => x.id === picked)" :key="a.id" class="acct" data-testid="tb-pay-account">
              <div class="grow">
                <div class="small">{{ a.title }}<template v-if="a.holder"> · {{ a.holder }}</template></div>
                <b class="no">{{ a.account_no }}</b>
                <div v-if="a.note" class="small muted">{{ a.note }}</div>
                <div class="small muted">{{ t('tb.p.only') }}</div>
              </div>
              <img v-if="qr" :src="qr" alt="" class="qr" />
            </div>
          </section>
          <section>
            <h3>{{ t('tb.p.step2') }} <small v-if="lim" class="muted">{{ t('tb.p.range', { a: money(lim.topup_min, cur), b: money(lim.topup_max, cur), c: money(lim.cap, cur) }) }}</small></h3>
            <div class="chips">
              <button v-for="v in presets" :key="v" type="button" class="chip" :class="{ on: !f.own && toMinor(f.amount) === v }" :data-amount="v" data-testid="tb-pay-preset"
                @click="f.own = false; f.amount = String(v / 100)">{{ money(v, cur) }}</button>
              <button type="button" class="chip" :class="{ on: f.own }" @click="f.own = true; f.amount = ''">{{ t('tb.b.own') }}</button>
            </div>
            <input v-if="f.own" v-model="f.amount" inputmode="decimal" :placeholder="cur" data-testid="tb-pay-amount" />
          </section>
          <section>
            <h3>{{ t('tb.p.step3') }}</h3>
            <input v-model="f.payer" maxlength="40" autocomplete="off" :placeholder="page.payer_tail ? '•••• ' + page.payer_tail : 'GCash 09xx xxx xxxx'" data-testid="tb-pay-payer" />
            <small class="muted">{{ t('tb.p.payer_hint') }}</small>
            <div class="two">
              <label>{{ t('tb.p.time') }}<input v-model="f.time" type="datetime-local" data-testid="tb-pay-time" /></label>
              <label>{{ t('tb.p.ref') }}<input v-model="f.ref" maxlength="8" autocomplete="off" data-testid="tb-pay-ref" /></label>
            </div>
          </section>
          <section>
            <h3>{{ t('tb.p.step4') }}</h3>
            <div class="shotrow">
              <img v-if="f.shot" :src="f.shot" alt="" class="shot" data-testid="tb-pay-shot" />
              <label class="btn small" :class="{ busy: shooting }"><input type="file" accept="image/*" hidden data-testid="tb-pay-photo" @change="addShot" />{{ t('tb.p.shot_add') }}</label>
              <small class="muted">{{ t('tb.p.shot_hint') }}</small>
            </div>
          </section>
          <p class="after">ⓘ {{ t('tb.p.after') }}</p>
        </template>
        <div v-if="error" class="banner bad" data-testid="tb-pay-error">{{ error }}</div>
      </div>
      <div class="sheet-foot two">
        <button type="button" class="btn" :disabled="busy" @click="emit('close', unsure)">{{ t('cancel') }}</button>
        <button v-if="accounts.length" class="btn primary" :disabled="busy || shooting" data-testid="tb-pay-submit">{{ t('tb.p.submit') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
section { display: grid; gap: 8px; }
h3 { margin: 0; font-size: 15px; font-weight: 600; }
h3 small { font-weight: 400; font-size: 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chip { border: 1px solid var(--line); border-radius: 999px; padding: 6px 14px; background: var(--paper); cursor: pointer; font: inherit; font-size: 14px; color: var(--ink); }
.chip.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fbf1e6; font-weight: 600; }
.acct { display: flex; gap: 12px; align-items: flex-start; border: 1px dashed #d9c3a5; border-radius: 12px; padding: 10px 12px; background: #fffaf2; }
.grow { flex: 1; min-width: 0; display: grid; gap: 3px; }
.no { font-size: 18px; font-variant-numeric: tabular-nums; user-select: all; }
.qr { width: 120px; height: 120px; object-fit: contain; border-radius: 8px; border: 1px solid var(--line); background: #fff; }
.hint { color: #9b1c1c; font-size: 12px; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.two label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.shotrow { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.shot { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.btn.busy { opacity: .5; pointer-events: none; }
.after { margin: 0; font-size: 13px; line-height: 1.6; color: #2f5d8a; background: #eef5fc; border-radius: 10px; padding: 8px 12px; }
</style>
