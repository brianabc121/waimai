<script setup lang="ts">
// A store's saved place by its lasting code, /go/p/<code>
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32, mockup 08): the poster in the
// lobby leads here. One run there taking orders: straight to its page;
// several: each, to pick; none: when the next one is. Anyone may read it;
// "有拼单时提醒我" asks to be told when the store starts one here (signed in),
// and is stopped the same way. Never the place's address or its shelf.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { money, t, whenText } from '../../i18n'
import { storePath } from '../../site'
import { daysText, placeByCode, runTitle, watchPlace, type PlacePublic } from '../../runs'
import '../groups/own.css'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const p = ref<PlacePublic | null>(null)
const gone = ref(false), error = ref(''), busy = ref(false)
const tz = computed(() => p.value?.timezone)

// "I pressed 提醒我, then went to sign in": kept in this tab for the code and a quarter of an hour
const ASKED = 'place-watch-asked'
function asked(): boolean {
  try {
    const v = JSON.parse(sessionStorage.getItem(ASKED) || 'null') as { code?: string; at?: number } | null
    sessionStorage.removeItem(ASKED)
    return !!v && v.code === props.code && typeof v.at === 'number' && Date.now() - v.at < 15 * 60 * 1000
  } catch { return false }
}

onMounted(async () => {
  const back = asked()
  try {
    const v = await placeByCode(props.code)
    p.value = v
    document.title = `${v.store} · ${t('rn.pl.title', { place: v.name })}`
    // the one run there: its own page (from a run's page, ?stay keeps this one)
    if (v.runs.length === 1 && !route.query.stay && !back) { void router.replace(`/go/${v.runs[0].code}`); return }
    await loadCustomer()
    if (back && customer.verified && !v.watching) await watch(true)
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) gone.value = true
    else error.value = (e as Error).message
  }
})

async function watch(on: boolean) {
  const v = p.value
  if (!v || busy.value) return
  if (!customer.verified) {
    try { sessionStorage.setItem(ASKED, JSON.stringify({ code: props.code, at: Date.now() })) } catch { /* one more press after signing in */ }
    void router.push(loginRoute(route.fullPath, v.slug))
    return
  }
  busy.value = true; error.value = ''
  try {
    const w = await watchPlace(props.code, on)
    p.value = { ...v, watching: w, watchers: Math.max(0, v.watchers + (w === v.watching ? 0 : w ? 1 : -1)) }
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace(p.value ? storePath(p.value.slug) : '/') }
</script>

<template>
  <div class="phone warm plp" data-testid="place-page" :data-runs="p?.runs.length ?? 0" :data-watching="p?.watching || undefined">
    <header class="ugj-top plp-top">
      <button class="ugj-back" :aria-label="t('back')" data-testid="plp-back" @click="goBack"><svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <div v-if="gone" class="card plp-card" data-testid="plp-gone"><p>{{ t('rn.pl.gone') }}</p></div>
    <template v-else-if="p">
      <div class="card plp-card">
        <div class="plp-store">
          <img v-if="p.logo" class="plp-logo" :src="p.logo" alt="" /><span v-else class="plp-ph">{{ [...p.store][0] }}</span>
          <div class="grow"><b>{{ p.store }}</b><small class="plp-tag">{{ t('rn.tag') }}</small></div>
        </div>
        <h1 data-testid="plp-title">📍 {{ t('rn.pl.title', { place: p.name }) }}</h1>
        <p v-if="p.days.length" class="small muted" data-testid="plp-days">{{ t('rn.pl.days', { days: daysText(p.days) }) }}</p>
      </div>
      <div class="card plp-card">
        <template v-if="p.runs.length">
          <div class="co-label">{{ t('rn.pl.today') }}</div>
          <router-link v-for="r in p.runs" :key="r.code" :to="`/go/${r.code}`" class="plp-run" data-testid="plp-run" :data-code="r.code">
            <span class="grow"><b>{{ runTitle(r, tz) }}</b>
              <small>⏱ {{ t('rn.pl.closes', { t: whenText(r.closes_at, tz) }) }} · {{ t('rn.fee', { s: money(r.fee, p.currency) }) }}</small></span>
            <span class="btn small primary">{{ t('rn.pl.go') }}</span>
          </router-link>
        </template>
        <template v-else>
          <p class="plp-none" data-testid="plp-none">{{ t('rn.pl.none') }}</p>
          <p v-if="p.next" class="plp-next" data-testid="plp-next">{{ t('rn.pl.next', { t: whenText(p.next, tz) }) }}</p>
        </template>
        <button v-if="!p.watching" class="btn primary block big" :class="{ ghost: p.runs.length > 0 }" :disabled="busy" data-testid="plp-watch" @click="watch(true)">🔔 {{ t('rn.pl.watch') }}</button>
        <button v-else class="btn block plp-on" :disabled="busy" data-testid="plp-unwatch" @click="watch(false)">✓ {{ t('rn.pl.watching') }}</button>
        <p class="small muted plp-tip">{{ t('rn.pl.watch_tip') }}<template v-if="p.watchers"> {{ t('rn.pl.watch_h', { n: p.watchers }) }}</template></p>
        <div v-if="error" class="banner bad" data-testid="plp-error">{{ error }}</div>
        <router-link :to="storePath(p.slug)" class="btn block" data-testid="plp-store">{{ t('rn.pl.store') }}</router-link>
      </div>
    </template>
    <div v-else-if="error" class="card plp-card"><div class="banner bad">{{ error }}</div></div>
  </div>
</template>

<style scoped>
.plp { padding-bottom: 24px; }
.plp-card { margin: 12px; display: grid; gap: 10px; }
.plp-store { display: flex; align-items: center; gap: 10px; }
.plp-store .grow { display: grid; min-width: 0; }
.plp-logo, .plp-ph { width: 44px; height: 44px; border-radius: 10px; object-fit: cover; flex: none; }
.plp-ph { display: grid; place-items: center; background: #ead9cc; color: #6b5a4c; font-weight: 700; font-size: 18px; }
.plp-tag { color: var(--red); font-weight: 600; font-size: 12px; }
.plp h1 { margin: 2px 0 0; font-size: 21px; line-height: 1.3; color: #2f1810; overflow-wrap: anywhere; }
.plp-run { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 12px; background: #fffaf3; color: inherit; text-decoration: none; }
.plp-run .grow { display: grid; gap: 2px; min-width: 0; }
.plp-run small { color: var(--red); }
.plp-none { margin: 0; font-weight: 600; color: #2f1810; }
.plp-next { margin: -4px 0 4px; color: var(--red); font-weight: 600; }
.plp-on { color: #2f7a2a; border-color: #bcd9b5; background: #f3faf1; }
.btn.ghost { background: #fff; color: var(--red); border: 1px solid var(--red); }
.plp-tip { margin: -2px 0 0; text-align: center; }
</style>
