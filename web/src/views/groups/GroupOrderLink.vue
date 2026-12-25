<script setup lang="ts">
// A group order's link, /go/<code> (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// FX5, FX8, mockup 07): what anyone with it may read, signed in or not: the
// store, whose group order it is, the place's name (never its unit), when it
// closes and who added what. To add goods one signs in and takes a name for
// it; nobody comes into any group. One of it already goes to its page.
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { money, mn, t } from '../../i18n'
import { whenShort } from '../../groups'
import { GORDER_NICK_MAX, goJoin, goLink, gorderError, gorderLine, type GoLinkView } from '../../groupOrders'
import './own.css'

// the link of a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ15): its own page
const RunPage = defineAsyncComponent(() => import('../runs/RunPage.vue'))

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const view = ref<GoLinkView | null>(null), gone = ref(false)
const error = ref(''), busy = ref(false), nick = ref('')
const o = computed(() => view.value?.order)

async function load() {
  error.value = ''
  try {
    const v = await goLink(props.code)
    if (v.seat === 'in') { void router.replace(`/group-orders/${v.id}`); return }
    if (v.seat === 'run') { view.value = v; return }
    // over or closed, to one not signed in: they may be of it, and their
    // part is on the page behind signing in (review d70f746 F19-28)
    if (v.seat === 'no') await loadCustomer().catch(() => false)
    view.value = v
    if (!nick.value) nick.value = [...(v.nick ?? '')].slice(0, GORDER_NICK_MAX).join('')
    if (v.order) document.title = `${v.order.store} · ${t('ug.go.title')}`
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) gone.value = true
    else error.value = gorderError(e)
  }
}
// "I pressed join, then went to sign in": kept in this tab for this code and a quarter of an hour
const ASKED = 'go-join-asked'
function asked(): boolean {
  try {
    const v = JSON.parse(sessionStorage.getItem(ASKED) || 'null') as { code?: string; at?: number } | null
    sessionStorage.removeItem(ASKED)
    return !!v && v.code === props.code && typeof v.at === 'number' && Date.now() - v.at < 15 * 60 * 1000
  } catch { return false }
}
const naming = ref(false)
onMounted(async () => {
  const back = asked()
  await load()
  if (back && view.value?.seat === 'join') naming.value = true
})

// why one may not come in, in words
const why = computed(() => {
  const v = view.value
  if (gone.value) return t('ug.go.ln_over')
  switch (v?.seat === 'out' ? 'out' : v?.why) {
    case 'out': return t('ug.go.e.GORDER_OUT')
    case 'closed': return t('ug.go.ln_closed')
    case 'full': return t('ug.go.ln_full')
    case 'link_off': return t('ug.go.e.GORDER_LINK_OFF')
    case 'over': return t('ug.go.ln_over')
  }
  return ''
})
async function press() {
  const v = view.value
  if (!v || busy.value) return
  if (v.seat === 'sign_in') {
    try { sessionStorage.setItem(ASKED, JSON.stringify({ code: props.code, at: Date.now() })) } catch { /* one more press after signing in */ }
    await router.push(loginRoute(route.fullPath))
    return
  }
  naming.value = true
}
async function join() {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const g = await goJoin(props.code, nick.value.trim())
    await router.replace(`/group-orders/${g.id}`)
  } catch (e) { error.value = gorderError(e, o.value?.currency) } finally { busy.value = false }
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/') }
</script>

<template>
  <RunPage v-if="view?.seat === 'run' && view.run" :run="view.run" />
  <div v-else class="phone warm ugj gol" data-testid="go-link" :data-seat="view?.seat ?? (gone ? 'gone' : '')">
    <header class="ugj-top">
      <button class="ugj-back" :aria-label="t('back')" data-testid="gol-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <div v-if="view || gone" class="card ugj-card">
      <template v-if="o">
        <img v-small="60" v-if="o.logo" class="goi-logo" :src="o.logo" alt="" /><span v-else class="gol-ph">{{ [...o.store][0] }}</span>
        <h1 data-testid="gol-store">{{ o.store }}</h1>
        <p class="muted small" data-testid="gol-from">{{ t('ug.go.page_alone', { name: o.starter_name }) }} · {{ t('ug.go.way_' + o.service_type) }}<template v-if="o.place"> · {{ t('ug.go.place', { place: o.place }) }}</template></p>
        <p class="gol-state" data-testid="gol-state">{{ gorderLine(o, whenShort) }} · {{ t('ug.go.people', { n: o.people }) }}</p>
        <p v-if="o.note" class="gop-note">{{ o.note }}</p>
        <p v-if="o.treat" class="gop-treat" data-testid="gol-treat">🎁 {{ t('ug.go.treat_line', { name: o.starter_name }) }}<template v-if="o.cap"> · {{ t('ug.go.cap_line', { amt: money(o.cap, o.currency) }) }}</template></p>
        <dl v-if="o.people_list.some(p => p.lines.length)" class="ugj-facts gol-people" data-testid="gol-people">
          <template v-for="p in o.people_list" :key="p.pos">
            <template v-if="p.lines.length"><dt>{{ p.name }}</dt><dd>{{ p.lines.map(l => `${mn(l)} ×${l.qty}`).join('、') }}</dd></template>
          </template>
        </dl>
      </template>
      <div v-if="error" class="banner bad" data-testid="gol-error">{{ error }}</div>
      <div v-if="why" class="banner warn" data-testid="gol-why">{{ why }}</div>
      <template v-else-if="view && (view.seat === 'join' || view.seat === 'sign_in')">
        <template v-if="naming">
          <label class="ugj-note"><span>{{ t('ug.go.ln_nick') }}</span>
            <input v-model="nick" type="text" :maxlength="GORDER_NICK_MAX" data-testid="gol-nick" /></label>
          <p class="small muted">{{ t('ug.go.ln_nick_h') }}</p>
          <button class="btn primary block ugj-go" :disabled="busy || [...nick.trim()].length < 2" data-testid="gol-join" @click="join">{{ t('ug.go.ln_join') }}</button>
        </template>
        <button v-else class="btn primary block ugj-go" :disabled="busy" data-testid="gol-press" @click="press">{{ view.seat === 'sign_in' ? t('ug.go.ln_sign_in') : t('ug.go.ln_join') }}</button>
      </template>
      <router-link v-if="view?.seat === 'no' && !customer.verified" :to="loginRoute(route.fullPath)" class="btn primary block" data-testid="gol-sign-in">{{ t('sign_in') }}</router-link>
      <router-link v-if="why" to="/" class="btn block">{{ t('ug.go_home') }}</router-link>
    </div>
    <div v-else-if="error" class="banner bad" style="margin:16px">{{ error }}</div>
  </div>
</template>

<style>
.gol-ph { width: 56px; height: 56px; border-radius: 12px; display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; font-size: 22px; }
.goi-logo { width: 56px; height: 56px; border-radius: 12px; object-fit: cover; }
.gol-state { font-weight: 600; }
.gol-people dd { white-space: normal; }
.gop-note { margin: 0; overflow-wrap: anywhere; }
.gop-treat { font-weight: 600; color: var(--red); }
.ugj-note input { font: inherit; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; }
</style>
