<script setup lang="ts">
// Home visits on the platform (上门服务, docs/SERVICE_DESIGN.md §5.9, Q34,
// Q35): calls for help from any store's visits (the person's or the
// customer's, with where they were) to deal with; massage stores asking to
// come to homes, to approve or turn down; and the countries where stores
// may not come to homes (on everywhere unless turned off here).
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { get, post, put } from '../../api'
import { extend, has, t } from '../../i18n'
import { mapLink, type HelpCall, type HomeAdmin, type HomeReviewStore } from '../../service'
import '../signup/signupStrings'

extend({
  'ad.hv.hint': ['店铺的上门订单：服务人员或顾客按了“一键求助”的，平台和店主同时收到；按摩类的店开上门要平台审核；可以按国家关掉上门服务。', 'Home visits of stores: a call for help from the person or the customer reaches the platform and the owner at once; massage stores need the platform\'s yes to come to homes; home visits can be turned off by country.'],
  'ad.hv.tab_help': ['求助', 'Help'], 'ad.hv.tab_stores': ['按摩上门审核', 'Massage at home'], 'ad.hv.tab_countries': ['国家开关', 'Countries'],
  'ad.hv.no_help': ['没有求助', 'No calls for help'], 'ad.hv.by_staff': ['服务人员 {name}', 'Staff {name}'], 'ad.hv.by_customer': ['顾客 {name}', 'Customer {name}'],
  'ad.hv.where': ['当时位置', 'Where they were'], 'ad.hv.handle': ['已处理', 'Dealt with'], 'ad.hv.handle_ask': ['怎么处理的（店铺能看到）', 'What was done (the store sees it)'],
  'ad.hv.handled_by': ['{who}处理', 'Dealt with by {who}'], 'ad.hv.who.store': ['店铺', 'the store'], 'ad.hv.who.platform': ['平台', 'the platform'],
  'ad.hv.no_stores': ['没有要审核的店', 'No stores to check'], 'ad.hv.licensed': ['执照已核对', 'Licence checked'], 'ad.hv.unlicensed': ['执照未核对', 'Licence not checked'],
  'ad.hv.ok': ['通过', 'Approve'], 'ad.hv.no': ['不通过', 'Turn down'], 'ad.hv.why': ['不通过的原因', 'Why'],
  'ad.hv.st.pending': ['待审核', 'To check'], 'ad.hv.st.approved': ['已通过', 'Approved'], 'ad.hv.st.rejected': ['没通过', 'Turned down'],
  'ad.hv.countries_hint': ['没列出的国家都开着。关掉以后，那个国家的店不能再约上门（已经约好的照常）。', 'Countries not listed are on. Once off, stores there take no new home visits (those booked stay).'],
  'ad.hv.country': ['国家代码', 'Country code'], 'ad.hv.note': ['备注', 'Note'], 'ad.hv.on': ['开', 'On'], 'ad.hv.off': ['关', 'Off'], 'ad.hv.save': ['保存', 'Save'],
})

const tab = ref<'help' | 'stores' | 'countries'>('help')
const data = ref<HomeAdmin | null>(null), error = ref(''), busy = ref(false)
async function run(f: () => Promise<unknown>) {
  error.value = ''; busy.value = true
  try { await f() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const load = async () => { data.value = await get<HomeAdmin>('/admin/home-visits') }
let timer = 0
onMounted(() => { void run(load); timer = window.setInterval(() => void load().catch(() => null), 30000) })
onBeforeUnmount(() => clearInterval(timer))

const openHelp = computed(() => (data.value?.help ?? []).filter(h => !h.handled_at))
// the time of a call, in the store's time
const when = (h: HelpCall) => new Date(h.created_at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: h.timezone || undefined })
const who = (h: HelpCall) => h.side === 'staff' ? t('ad.hv.by_staff', { name: h.staff_name }) : t('ad.hv.by_customer', { name: h.customer })
const handle = (h: HelpCall) => {
  const note = prompt(t('ad.hv.handle_ask'), '')
  if (note === null) return
  void run(async () => { await post(`/admin/home-visits/help/${h.id}/handle`, { note }); await load() })
}
const indName = (k: string) => has('su.t.' + k) ? t('su.t.' + k) : k
const review = (s: HomeReviewStore, ok: boolean) => {
  const note = ok ? '' : prompt(t('ad.hv.why'), '')
  if (note === null) return
  void run(async () => { await post(`/admin/home-visits/stores/${s.branch_id}/review`, { ok, note }); await load() })
}
const country = ref({ country_code: '', enabled: false, note: '' })
const saveCountry = (c: { country_code: string; enabled: boolean; note: string }) =>
  run(async () => { await put('/admin/home-visits/countries', c); await load(); country.value = { country_code: '', enabled: false, note: '' } })
</script>

<template>
  <div class="page stack" data-testid="admin-home-visits">
    <h1>{{ t('ad.hv.nav') }}</h1>
    <p class="muted small">{{ t('ad.hv.hint') }}</p>
    <div class="tabs" role="tablist">
      <button v-for="x in (['help', 'stores', 'countries'] as const)" :key="x" :class="{ on: tab === x }" :data-testid="'ahv-tab-' + x" @click="tab = x">
        {{ t('ad.hv.tab_' + x) }}<template v-if="x === 'help' && openHelp.length"> ({{ openHelp.length }})</template></button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="tab === 'help'">
      <div v-if="!data?.help.length" class="card muted">{{ t('ad.hv.no_help') }}</div>
      <div v-for="h in data?.help ?? []" :key="h.id" class="card stack" :class="{ sos: !h.handled_at }" data-testid="ahv-help">
        <div class="row between"><b>{{ h.store }} · {{ h.public_no }}</b><span class="small">{{ when(h) }}</span></div>
        <div class="small">{{ who(h) }} · {{ h.address }}</div>
        <div v-if="h.note" class="small">“{{ h.note }}”</div>
        <div class="row gap">
          <a v-if="mapLink(h.lat, h.lng)" class="btn small" :href="mapLink(h.lat, h.lng)" target="_blank" rel="noopener">{{ t('ad.hv.where') }} ›</a>
          <span class="grow"></span>
          <button v-if="!h.handled_at" class="btn small primary" :disabled="busy" data-testid="ahv-handle" @click="handle(h)">{{ t('ad.hv.handle') }}</button>
          <span v-else class="muted small">{{ t('ad.hv.handled_by', { who: t('ad.hv.who.' + h.handled_by) }) }}<template v-if="h.handle_note">：{{ h.handle_note }}</template></span>
        </div>
      </div>
    </template>

    <template v-else-if="tab === 'stores'">
      <div v-if="!data?.stores.length" class="card muted">{{ t('ad.hv.no_stores') }}</div>
      <table v-else class="data">
        <tbody>
          <tr v-for="s in data.stores" :key="s.branch_id" data-testid="ahv-store">
            <td><b>{{ s.name }}</b><div class="muted small">{{ s.country_code }} {{ s.city }} · {{ indName(s.industry) }}</div></td>
            <td>{{ t('ad.hv.st.' + s.review) }}<div v-if="s.note" class="muted small">{{ s.note }}</div></td>
            <td class="small">{{ s.licensed ? t('ad.hv.licensed') : t('ad.hv.unlicensed') }}</td>
            <td class="right nowrap">
              <button v-if="s.review !== 'approved'" class="btn small primary" :disabled="busy" data-testid="ahv-approve" @click="review(s, true)">{{ t('ad.hv.ok') }}</button>
              <button v-if="s.review !== 'rejected'" class="btn small" :disabled="busy" @click="review(s, false)">{{ t('ad.hv.no') }}</button></td>
          </tr>
        </tbody>
      </table>
    </template>

    <template v-else>
      <p class="muted small">{{ t('ad.hv.countries_hint') }}</p>
      <table class="data">
        <tbody>
          <tr v-for="c in data?.countries ?? []" :key="c.country_code" data-testid="ahv-country">
            <td><b>{{ c.country_code }}</b></td><td>{{ c.enabled ? t('ad.hv.on') : t('ad.hv.off') }}</td><td class="small">{{ c.note }}</td>
            <td class="right"><button class="btn small" :disabled="busy" @click="saveCountry({ ...c, enabled: !c.enabled })">{{ c.enabled ? t('ad.hv.off') : t('ad.hv.on') }}</button></td>
          </tr>
        </tbody>
      </table>
      <form class="row gap wrap" @submit.prevent="saveCountry(country)">
        <input v-model="country.country_code" maxlength="2" :placeholder="t('ad.hv.country')" style="width:110px" data-testid="ahv-country-code" />
        <label class="check"><input v-model="country.enabled" type="checkbox" />{{ t('ad.hv.on') }}</label>
        <input v-model="country.note" maxlength="200" :placeholder="t('ad.hv.note')" class="grow" />
        <button class="btn primary" :disabled="busy || country.country_code.trim().length !== 2" data-testid="ahv-country-save">{{ t('ad.hv.save') }}</button>
      </form>
    </template>
  </div>
</template>

<style scoped>
.tabs { align-self: start; }
.gap { gap: 8px; }
.sos { border-color: #f3b8b1; background: #fde8e6; }
</style>
