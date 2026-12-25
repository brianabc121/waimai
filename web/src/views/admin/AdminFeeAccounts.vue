<script setup lang="ts">
// The accounts merchants pay their platform fees into
// (docs/PLATFORM_FEE_DESIGN.md §4.7): by country, with the number, a
// picture of the code, or both. A merchant sees those switched on for its
// store's country.
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { blob, get, post } from '../../api'
import { sendFile } from '../../directUpload'
import { type FeePayAccount } from '../../fees'
import { t } from '../../i18n'
import { shrink, unreadable } from '../../photo'
import './feePayStrings'

const list = ref<FeePayAccount[]>([])
// busy also holds the form where it is: a code still on its way went to the
// account opened meanwhile (review d70f746 F18-8)
const error = ref(''), notice = ref(''), busy = ref(false), sending = ref(false)
// the pictures are private: fetched with the session, one object URL each
const codes = reactive<Record<number, string>>({})
function dropCodes() { for (const k of Object.keys(codes)) { URL.revokeObjectURL(codes[+k]); delete codes[+k] } }
async function load() {
  error.value = ''
  try {
    list.value = (await get<{ accounts: FeePayAccount[] }>('/admin/fees/pay-accounts')).accounts
    dropCodes()
    for (const a of list.value) if (a.qr) blob(`/admin/fees/pay-accounts/${a.id}/qr`).then(u => { codes[a.id] = u }).catch(() => {})
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
onBeforeUnmount(() => { dropCodes(); if (f.shot) URL.revokeObjectURL(f.shot) })

// qr: undefined keeps the picture, 0 takes it away, an id is a new one
const blank = () => ({ id: 0, country: '', title: '', holder: '', account_no: '', note: '', sort: 0, active: true, qr: undefined as number | undefined, shot: '', had: false })
const f = reactive(blank())
function reset() { if (f.shot) URL.revokeObjectURL(f.shot); Object.assign(f, blank()) }
function edit(a: FeePayAccount) {
  reset()
  Object.assign(f, { id: a.id, country: a.country, title: a.title, holder: a.holder, account_no: a.account_no, note: a.note, sort: a.sort, active: a.active, had: a.qr })
  notice.value = ''
}
async function addCode(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file || busy.value) return
  busy.value = true; sending.value = true; error.value = ''
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>('/admin/fees/files', 'fee_qr', small)
    if (f.shot) URL.revokeObjectURL(f.shot)
    f.qr = r.id; f.shot = URL.createObjectURL(small)
  } catch (e) { error.value = unreadable(e) ? t('fw.p.unread') : (e as Error).message } finally { busy.value = false; sending.value = false }
}
function dropCode() { if (f.shot) URL.revokeObjectURL(f.shot); f.shot = ''; f.qr = 0 }
async function save() {
  if (busy.value) return
  error.value = ''; notice.value = ''
  const body: Record<string, unknown> = { country: f.country.trim().toUpperCase(), title: f.title.trim(), holder: f.holder.trim(), account_no: f.account_no.trim(),
    note: f.note.trim(), sort: Number(f.sort) || 0, active: f.active }
  if (f.qr !== undefined) body.qr_file = f.qr
  busy.value = true
  try {
    await post('/admin/fees/pay-accounts' + (f.id ? `/${f.id}` : ''), body)
    reset(); notice.value = t('ad.fee.a.saved')
    await load()
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<template>
  <div class="stack" data-testid="afee-accounts-tab">
    <p class="muted small" style="margin:0">{{ t('ad.fee.a.hint') }}</p>
    <div v-if="error" class="banner bad" data-testid="afee-a-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="afee-a-notice" @click="notice = ''">{{ notice }}</div>
    <div class="card stack">
      <h2>{{ f.id ? t('ad.fee.a.editing', { n: f.id }) : t('ad.fee.a.add') }}</h2>
      <div class="grid">
        <label>{{ t('ad.fee.a.country') }}<input v-model="f.country" maxlength="2" data-testid="afee-a-country" /></label>
        <label>{{ t('ad.fee.a.title') }}<input v-model="f.title" maxlength="60" data-testid="afee-a-title" /></label>
        <label>{{ t('ad.fee.a.holder') }}<input v-model="f.holder" maxlength="100" data-testid="afee-a-holder" /></label>
        <label>{{ t('ad.fee.a.account_no') }}<input v-model="f.account_no" maxlength="100" data-testid="afee-a-no" /></label>
        <label class="wide">{{ t('ad.fee.a.note') }}<input v-model="f.note" maxlength="300" data-testid="afee-a-note" /></label>
        <label>{{ t('ad.fee.a.sort') }}<input v-model.number="f.sort" type="number" min="0" max="9999" data-testid="afee-a-sort" /></label>
        <label class="chk"><input v-model="f.active" type="checkbox" data-testid="afee-a-active" /> {{ t('ad.fee.a.active') }}</label>
        <div class="wide"><div class="lbl">{{ t('ad.fee.a.qr') }}</div>
          <div class="row wrap" style="gap:10px">
            <img v-if="f.shot" :src="f.shot" alt="" class="code" data-testid="afee-a-shot" />
            <img v-else-if="f.qr === undefined && f.had && codes[f.id]" :src="codes[f.id]" alt="" class="code" />
            <span v-if="f.shot" class="small muted">{{ t('ad.fee.a.qr_new') }}</span>
            <label class="btn small"><input type="file" accept="image/*" hidden data-testid="afee-a-qr" @change="addCode" />{{ t(sending ? 'ad.fee.a.qr_sending' : 'ad.fee.a.qr_add') }}</label>
            <button v-if="f.shot || (f.had && f.qr === undefined)" type="button" class="btn small" :disabled="busy" data-testid="afee-a-qr-drop" @click="dropCode">{{ t('ad.fee.a.qr_drop') }}</button>
          </div>
        </div>
      </div>
      <div class="row" style="gap:8px">
        <button class="btn primary" :disabled="busy" data-testid="afee-a-save" @click="save">{{ t('ad.fee.a.save') }}</button>
        <button v-if="f.id" class="btn" :disabled="busy" @click="reset">{{ t('ad.fee.a.cancel') }}</button>
      </div>
    </div>
    <div class="card" style="padding:0;overflow:auto">
      <table class="data" data-testid="afee-accounts">
        <thead><tr><th>{{ t('ad.fee.r.country', { c: '' }) }}</th><th>{{ t('ad.fee.a.c.way') }}</th><th>{{ t('ad.fee.a.c.account') }}</th><th>{{ t('ad.fee.a.qr') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="a in list" :key="a.id" data-testid="afee-account" :data-active="a.active">
            <td>{{ a.country }} <span class="muted small">{{ a.currency }}</span></td>
            <td><b>{{ a.title }}</b> <span v-if="!a.active" class="tag">{{ t('ad.fee.a.off') }}</span><div v-if="a.note" class="small muted">{{ a.note }}</div></td>
            <td>{{ a.holder }}<div class="no">{{ a.account_no }}</div></td>
            <td><img v-if="codes[a.id]" :src="codes[a.id]" alt="" class="code" /><span v-else-if="a.qr" class="small muted">{{ t('ad.fee.a.qr_has') }}</span><span v-else>—</span></td>
            <td class="r"><button class="btn small" :disabled="busy" data-testid="afee-a-edit" @click="edit(a)">{{ t('ad.fee.a.edit') }}</button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="5" class="muted" style="text-align:center;padding:24px">{{ t('ad.fee.a.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px 14px; align-items: end; }
.grid label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.grid .wide { grid-column: 1 / -1; }
.grid .chk { display: inline-flex; align-items: center; gap: 6px; color: inherit; font-size: 14px; }
.chk input { width: auto; }
.lbl { font-size: 13px; color: var(--muted); margin-bottom: 4px; }
.code { width: 72px; height: 72px; object-fit: contain; border: 1px solid var(--line); border-radius: 8px; background: #fff; }
.no { font-variant-numeric: tabular-nums; }
h2 { margin: 0; font-size: 17px; }
</style>
