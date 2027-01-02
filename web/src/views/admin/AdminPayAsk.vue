<script setup lang="ts">
// 让 TA 帮忙付款, the platform's side (docs/PAY_FOR_ME_DESIGN.md DF14, DF15, Q9):
// how often a customer may ask friends to pay, the countries it is off in,
// and what was asked in the last 30 days.
import { onMounted, reactive, ref } from 'vue'
import { api, get } from '../../api'
import { extend, t } from '../../i18n'
import { regionName } from '../../rates'

extend({
  'ad.pf.hint': ['顾客结算或下单以后，能把付款申请发给朋友：朋友用自己在那家店的余额付，或扫店铺的收款码转账、由店铺核对。平台不经手这笔钱。这里管次数，免得有人到处讨钱、拿没人付的单占库存。',
    'At checkout or after ordering, customers can send a friend a request to pay: from the friend’s own balance at that store, or by a transfer to the store’s payment code that the store checks. The platform never holds this money. The limits here keep people from pestering others and from holding stock with orders nobody pays.'],
  'ad.pf.open': ['同时最多几张在等人付', 'Requests waiting at once'],
  'ad.pf.day': ['每天最多发几张', 'Requests a day'],
  'ad.pf.new_day': ['新号每天最多几张', 'Requests a day, new accounts'],
  'ad.pf.new_days': ['注册不满几天又没完成过订单算新号', 'New account: days since signing up, no finished order'],
  'ad.pf.to_one': ['一天最多发给同一个人几张', 'Requests a day to the same friend'],
  'ad.pf.expired': ['连着几次没人付，当天结算时不能再找人付', 'Unpaid in a row before checkout stops offering it that day'],
  'ad.pf.countries': ['按国家', 'By country'],
  'ad.pf.c_hint': ['关掉的国家，那里的店都没有这个功能；已经发出去的照常付完。', 'Off, no store of that country has it; what was asked already can still be paid.'],
  'ad.pf.c_none': ['近 30 天还没有人用过。要关某个国家，在下面加它的两位代码。', 'Nobody has used it in the last 30 days. To turn a country off, add its two-letter code below.'],
  'ad.pf.c.country': ['国家', 'Country'], 'ad.pf.c.asked': ['30 天发了', 'Asked (30 days)'], 'ad.pf.c.credit': ['余额付好', 'Paid from a balance'],
  'ad.pf.c.transfer': ['转账付好', 'Paid by transfer'], 'ad.pf.c.expired': ['没人付过期', 'Expired'], 'ad.pf.c.on': ['开放', 'On'],
  'ad.pf.add': ['关掉一个国家（两位代码，例如 VN）', 'Turn a country off (2-letter code, e.g. VN)'],
  'ad.pf.save': ['保存', 'Save'], 'ad.pf.saved': ['已保存，马上生效', 'Saved, in effect now'],
})

interface Rules { open: number; day: number; new_day: number; new_days: number; expired: number; to_one: number }
interface Country { country: string; asked: number; credit: number; transfer: number; expired: number }
interface Settings { rules: Rules; countries_off: string[]; countries: Country[] }
// the numbers in the order they are read, each with the least and the most it may be
const FIELDS: [keyof Rules, number, number][] = [['open', 1, 20], ['day', 1, 50], ['new_day', 0, 50], ['new_days', 0, 90], ['to_one', 1, 20], ['expired', 1, 20]]

const rules = reactive<Rules>({ open: 3, day: 5, new_day: 2, new_days: 7, expired: 3, to_one: 3 })
const off = ref<string[]>([]), used = ref<Country[]>([])
const ready = ref(false), busy = ref(false), error = ref(''), saved = ref(false), add = ref('')

function take(s: Settings) { Object.assign(rules, s.rules); off.value = s.countries_off; used.value = s.countries; ready.value = true }
async function run(f: () => Promise<Settings>) {
  busy.value = true; error.value = ''; saved.value = false
  try { take(await f()); return true } catch (e) { error.value = (e as Error).message; return false } finally { busy.value = false }
}
onMounted(() => run(() => get<Settings>('/admin/pay-ask-settings')))
const save = async () => { saved.value = await run(() => api<Settings>('PUT', '/admin/pay-ask-settings', { rules: { ...rules }, countries_off: off.value })) }
function turn(c: string, on: boolean) { saved.value = false; off.value = on ? off.value.filter(x => x !== c) : [...new Set([...off.value, c])] }
function addOff() {
  const c = add.value.trim().toUpperCase()
  if (/^[A-Z]{2}$/.test(c)) { turn(c, false); add.value = '' }
}
// a country that is off stays on the list though nobody asked there
const rows = () => [...used.value, ...off.value.filter(c => !used.value.some(u => u.country === c)).map(c => ({ country: c, asked: 0, credit: 0, transfer: 0, expired: 0 }))]
</script>

<template>
  <p class="muted small" style="margin-top:0">{{ t('ad.pf.hint') }}</p>
  <div v-if="error" class="banner bad">{{ error }}</div>
  <form v-if="ready" class="stack" data-testid="pay-ask-settings" @submit.prevent="save">
    <div class="card pf-rules">
      <label v-for="[k, lo, hi] in FIELDS" :key="k" class="field"><span>{{ t('ad.pf.' + k) }}</span>
        <input v-model.number="rules[k]" type="number" :min="lo" :max="k === 'new_day' ? rules.day : hi" step="1" required :data-testid="'pf-' + k" @input="saved = false" /></label>
    </div>
    <div class="card flush">
      <div class="pf-h"><b>{{ t('ad.pf.countries') }}</b> <span class="muted small">{{ t('ad.pf.c_hint') }}</span></div>
      <table class="data">
        <thead><tr><th>{{ t('ad.pf.c.country') }}</th><th>{{ t('ad.pf.c.asked') }}</th><th>{{ t('ad.pf.c.credit') }}</th><th>{{ t('ad.pf.c.transfer') }}</th><th>{{ t('ad.pf.c.expired') }}</th><th>{{ t('ad.pf.c.on') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in rows()" :key="c.country" :data-cc="c.country">
            <td><b>{{ regionName(c.country) }}</b> <span class="muted small">{{ c.country }}</span></td><td class="num">{{ c.asked }}</td><td class="num">{{ c.credit }}</td><td class="num">{{ c.transfer }}</td><td class="num">{{ c.expired }}</td>
            <td><label class="check"><input type="checkbox" :checked="!off.includes(c.country)" data-testid="pf-country" @change="turn(c.country, ($event.target as HTMLInputElement).checked)" /></label></td>
          </tr>
          <tr v-if="!rows().length"><td colspan="6" class="muted">{{ t('ad.pf.c_none') }}</td></tr>
        </tbody>
      </table>
      <div class="pf-add"><input v-model="add" maxlength="2" placeholder="VN" :aria-label="t('ad.pf.add')" data-testid="pf-add-cc" @keydown.enter.prevent="addOff" />
        <button type="button" class="btn small" data-testid="pf-add" @click="addOff">+</button><span class="muted small">{{ t('ad.pf.add') }}</span></div>
    </div>
    <div class="row" style="gap:10px;align-items:center"><button class="btn primary" :disabled="busy" data-testid="pf-save">{{ t('ad.pf.save') }}</button>
      <span v-if="saved" class="small" style="color:var(--ok)" role="status" data-testid="pf-saved">{{ t('ad.pf.saved') }}</span></div>
  </form>
</template>

<style scoped>
.pf-rules { display: grid; grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 10px 18px; }
.pf-rules .field { margin: 0; }
.pf-rules input { width: 110px; }
.pf-h { padding: 10px 12px; border-bottom: 1px solid var(--line); }
.pf-add { display: flex; gap: 8px; align-items: center; padding: 10px 12px; }
.pf-add input { width: 70px; text-transform: uppercase; }
</style>
