<script setup lang="ts">
// The developers' page /developers (docs/OPEN_API_DESIGN.md §6.9, Q16):
// quick start, conventions, limits, error codes, webhooks, every endpoint
// with examples in five languages, the delivery platforms' API, the
// changelog and the Postman collections. It reads the two descriptions the
// server makes of its routes, so it never lags behind them. Open to anyone.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { setLocale, shown, t } from '../../i18n'
import { keepGet, keepSet } from '../../keep'
import './devStrings'
import '../openapi/webhookStrings'
import OpBlock from './OpBlock.vue'
import { LANGS, opID, opsOf, postman, sample, verifySample, type Lang, type Op, type Spec } from './devCode'

const origin = location.origin
const openBase = origin + '/open/v1'
const platBase = origin + '/platform/v1'

const spec = ref<Spec | null>(null)
const plat = ref<Spec | null>(null)
const failed = ref('')
const sandbox = computed(() => !!spec.value?.info?.['x-hippo-sandbox'])
// the sandbox's address, on the live site when there is one (OPEN_SANDBOX_URL)
const sandboxURL = computed(() => {
  const u = String(spec.value?.info?.['x-hippo-sandbox-url'] ?? '')
  return !sandbox.value && /^https?:\/\//.test(u) ? u : ''
})
const keyPrefix = computed(() => sandbox.value ? 'hm_test_' : 'hm_live_')

const lang = ref<Lang>((LANGS as readonly string[]).includes(keepGet('dv-lang') ?? '') ? keepGet('dv-lang') as Lang : 'curl')
watch(lang, v => keepSet('dv-lang', v))
const langName: Record<Lang, string> = { curl: 'curl', js: 'JavaScript', python: 'Python', go: 'Go', php: 'PHP' }

// ---- the endpoints ----
const ops = computed(() => spec.value ? opsOf(spec.value) : [])
// the day from which /v1 only gains, and the endpoints on their way out
const frozenSince = computed(() => String(spec.value?.info?.['x-hippo-frozen-since'] ?? ''))
const retiring = computed(() => ops.value.filter(op => op.retiring))
const platOps = computed<Op[]>(() => plat.value ? opsOf(plat.value).map(o => ({ ...o, tag: 'platform' })) : [])
const q = ref('')
const tagName = (tag: string) => t('dv.tag.' + tag) === 'dv.tag.' + tag ? tag : t('dv.tag.' + tag)
const groups = computed(() => {
  const words = q.value.trim().toLowerCase().split(/\s+/).filter(Boolean)
  const hit = (o: Op) => !words.length || words.every(w =>
    (o.method + ' ' + o.path + ' ' + o.summary + ' ' + (o.summaryZh ?? '') + ' ' + o.perms.join(' ') + ' ' + tagName(o.tag)).toLowerCase().includes(w))
  const out: { tag: string; ops: Op[] }[] = []
  for (const o of ops.value) {
    if (!hit(o)) continue
    const g = out.find(x => x.tag === o.tag)
    if (g) g.ops.push(o)
    else out.push({ tag: o.tag, ops: [o] })
  }
  return out
})
const found = computed(() => groups.value.reduce((n, g) => n + g.ops.length, 0))
const opened = reactive(new Set<string>())
const toggle = (o: Op) => { const id = opID(o); if (opened.has(id)) opened.delete(id); else opened.add(id) }

// ---- copying ----
const copied = ref('')
let copyTimer = 0
async function copy(id: string, text: string) {
  try { await navigator.clipboard.writeText(text) } catch { return }
  copied.value = id
  clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => { copied.value = '' }, 1500)
}
onBeforeUnmount(() => clearTimeout(copyTimer))

// ---- limits ----
type Lim = { rate: number; burst: number }
const keyLayers = ['read', 'write', 'heavy', 'quarter', 'concurrent', 'merchant', 'merchant_heavy', 'merchant_daily']
const partnerLayers = ['push', 'push_store', 'calls', 'quarter', 'concurrent', 'catalog']
// the layers the server counts by the minute (its rate over 60 a second);
// the other buckets are by the second (review 21f1e0c F13-2)
const PER_MINUTE = ['heavy', 'merchant_heavy', 'push_store', 'catalog']
function limitText(layer: string, l: Lim | undefined): string {
  if (!l) return '—'
  // 0 on the two counted layers is no limit, not "0 calls" (F13-3)
  if (layer === 'quarter' || layer === 'merchant_daily') return l.rate ? t('dv.l.count', { n: l.rate.toLocaleString() }) : t('dv.r.limit.none')
  if (layer === 'concurrent') return t('dv.l.at_once', { n: l.rate })
  if (PER_MINUTE.includes(layer)) return l.burst ? t('dv.l.bucket_min', { rate: l.rate, burst: l.burst }) : t('dv.l.per_min', { rate: l.rate })
  return t('dv.l.bucket', { rate: l.rate, burst: l.burst })
}
const keyLimits = computed<Record<string, Lim>>(() => spec.value?.['x-hippo-limits']?.key ?? {})
const partnerLimits = computed<Record<string, Lim>>(() => spec.value?.['x-hippo-limits']?.partner ?? plat.value?.['x-hippo-limits']?.partner ?? {})

// ---- error codes: [code, HTTP status], as the server answers them ----
const openErrors: [string, number][] = [
  ['UNAUTHENTICATED', 401], ['KEY_INVALID', 401], ['KEY_REVOKED', 401], ['KEY_EXPIRED', 401], ['KEY_WRONG_SITE', 401],
  ['FEE_LOCKED', 402], ['KEY_PAUSED', 403], ['IP_NOT_ALLOWED', 403], ['FORBIDDEN', 403], ['KEY_NOT_ALLOWED', 403], ['CUSTOMER_CONTACTS_OFF', 403],
  ['FEATURE_OFF', 403],
  ['API_MONEY_CAP', 403], ['NOT_FOUND', 404], ['IDEMPOTENCY_CONFLICT', 409], ['IDEMPOTENCY_IN_PROGRESS', 409],
  ['INVALID_STATE', 409], ['VERSION_CONFLICT', 409], ['QUOTE_CHANGED', 409], ['EXPORT_NOT_READY', 409], ['EXPORT_FAILED', 409],
  ['EXPORTS_WAITING', 409], ['EXPORT_EXPIRED', 410], ['VALIDATION', 422], ['RANGE_TOO_LONG', 422],
  ['CHECK_REQUIRED', 422], ['CHECK_DIGITS', 422], ['CHECK_WRONG', 422], ['PHONE_*', 422],
  ['RATE_LIMITED', 429], ['CHECK_WAIT', 429], ['INTERNAL', 500], ['SERVER_BUSY', 503],
]
const platformErrors: [string, number][] = [
  ['CLIENT_INVALID', 401], ['TOKEN_INVALID', 401], ['PARTNER_DISABLED', 401], ['PARTNER_WRONG_SITE', 401],
  ['PARTNER_PAUSED', 403], ['STORE_NOT_BOUND', 403], ['PLATFORM_NOT_YOURS', 403], ['BINDING_CODE_INVALID', 404],
  ['ORDER_NOT_FOUND', 404], ['SHOP_TAKEN', 409], ['ALREADY_DELIVERED', 409], ['DUPLICATE', 409], ['PLATFORM_NEEDED', 409],
  ['NOT_PLATFORM_DELIVERY', 409], ['NOT_STORE_DELIVERY', 409], ['EDIT_CLOSED', 409], ['IDEMPOTENCY_CONFLICT', 409], ['TOO_LARGE', 413],
  ['PLATFORM_OFF', 422], ['CURRENCY_MISMATCH', 422], ['STORE_DELIVERY_OFF', 422], ['LINE_REF_NEEDED', 422],
  ['DELIVERY_BY_FIXED', 422],
]

// ---- webhooks ----
const eventTypes = computed(() => Object.keys(spec.value?.webhooks ?? {}).sort())
const callbackTypes = computed(() => Object.keys(plat.value?.webhooks ?? {}))
const sampleEvent = JSON.stringify({
  id: 'evt_1532', type: 'order.status_changed', created_at: '2026-12-15T09:30:00Z', store_id: '1001', brand_id: '12', api_version: 'v1',
  // an order's id is its 20 digit order number (the changelog of 2026-12-17; review 21f1e0c F13-9)
  data: { object_type: 'order', object_id: '20261215123541482912', version: 4, object: { id: '20261215123541482912', status: 'preparing', '…': '…' }, previous: { status: 'pending_acceptance', acceptance_status: 'pending', '…': '…' } },
}, null, 2)
const verify = computed(() => verifySample(lang.value))
const firstCall = computed(() => {
  const stores = ops.value.find(o => o.method === 'GET' && o.path === '/stores')
  return stores ? sample(lang.value, stores, openBase) : ''
})

// ---- changelog, newest first ----
// a third value marks a change that was not compatible (before the freeze)
const changes: [string, string, boolean?][] = [
  ['2027-01-02', 'dv.c.31'], ['2027-01-01', 'dv.c.30'], ['2027-01-01', 'dv.c.29'], ['2026-12-31', 'dv.c.28'], ['2026-12-25', 'dv.c.27'], ['2026-12-24', 'dv.c.26'], ['2026-12-24', 'dv.c.25'], ['2026-12-24', 'dv.c.24'], ['2026-12-24', 'dv.c.23'], ['2026-12-24', 'dv.c.22'], ['2026-12-23', 'dv.c.21'], ['2026-12-23', 'dv.c.20'], ['2026-12-23', 'dv.c.19'], ['2026-12-23', 'dv.c.18'], ['2026-12-23', 'dv.c.17', true], ['2026-12-23', 'dv.c.16'], ['2026-12-23', 'dv.c.15'], ['2026-12-22', 'dv.c.14'], ['2026-12-21', 'dv.c.13'], ['2026-12-18', 'dv.c.12', true], ['2026-12-17', 'dv.c.11', true], ['2026-12-17', 'dv.c.10'], ['2026-12-16', 'dv.c.9'], ['2026-12-16', 'dv.c.8'], ['2026-12-16', 'dv.c.7'], ['2026-12-16', 'dv.c.6'], ['2026-12-16', 'dv.c.5'], ['2026-12-16', 'dv.c.4'],
  ['2026-12-15', 'dv.c.3'], ['2026-12-15', 'dv.c.2'], ['2026-12-15', 'dv.c.1'],
]

// ---- downloads ----
function download(name: string, data: unknown) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }))
  const a = document.createElement('a')
  a.href = url; a.download = name
  document.body.appendChild(a); a.click(); a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const postmanOpen = () => spec.value && download('hippo-open-api.postman_collection.json', postman(spec.value, 'Hippo Order open API', openBase))
const postmanPlat = () => plat.value && download('hippo-platform-api.postman_collection.json', postman(plat.value, 'Hippo Order delivery platform API', platBase, 'POST /oauth/token'))

// ---- the contents and the address's #part ----
const sections = ['start', 'basics', 'limits', 'errors', 'webhooks', 'ref', 'platform', 'changes', 'downloads']
const navKey: Record<string, string> = { start: 'dv.nav.start', basics: 'dv.nav.basics', limits: 'dv.nav.limits', errors: 'dv.nav.errors',
  webhooks: 'dv.nav.webhooks', ref: 'dv.nav.ref', platform: 'dv.nav.platform', changes: 'dv.nav.changes', downloads: 'dv.nav.downloads' }
function go(id: string) {
  if (id.startsWith('op-')) opened.add(id)
  nextTick(() => {
    document.getElementById(id)?.scrollIntoView({ block: 'start' })
    history.replaceState(history.state, '', '#' + id)
  })
}
const otherLang = () => setLocale(shown.value === 'en' ? 'zh' : 'en')

onMounted(async () => {
  try {
    const [a, b] = await Promise.all([fetch('/open/v1/openapi.json'), fetch('/platform/v1/openapi.json')])
    if (!a.ok || !b.ok) throw new Error('HTTP ' + (a.ok ? b.status : a.status))
    spec.value = await a.json()
    plat.value = await b.json()
  } catch (e) { failed.value = (e as Error).message }
  if (location.hash.length > 1) go(decodeURIComponent(location.hash.slice(1)))
})
</script>

<template>
  <div class="dv">
    <header class="dv-top">
      <a href="/developers" class="dv-brand"><b>{{ t('dv.brand') }}</b><span>{{ t('dv.title') }}</span></a>
      <div class="dv-acts">
        <button type="button" class="dv-btn" data-testid="dv-lang" @click="otherLang">{{ t('dv.lang_other') }}</button>
        <a class="dv-btn primary" href="/merchant/open-api" data-testid="dv-console">{{ t('dv.console') }}</a>
      </div>
    </header>
    <div v-if="sandbox" class="dv-sandbox" data-testid="dv-sandbox">{{ t('dv.sandbox') }}</div>

    <div class="dv-body">
      <nav class="dv-nav" :aria-label="t('dv.menu')">
        <a v-for="s in sections" :key="s" :href="'#' + s" :data-testid="'dv-nav-' + s" @click.prevent="go(s)">{{ t(navKey[s]) }}</a>
      </nav>

      <main class="dv-main">
        <h1>{{ t('dv.title') }}</h1>
        <p class="lead">{{ t('dv.sub') }}</p>
        <p v-if="failed" class="err" data-testid="dv-failed">{{ t('dv.r.failed', { e: failed }) }}</p>

        <div class="langs" role="tablist" data-testid="dv-langs">
          <button v-for="l in LANGS" :key="l" type="button" role="tab" :aria-selected="lang === l" :class="{ on: lang === l }"
            :data-lang="l" @click="lang = l">{{ langName[l] }}</button>
        </div>

        <section id="start">
          <h2>{{ t('dv.nav.start') }}</h2>
          <p v-if="sandboxURL" class="dv-try" data-testid="dv-try">{{ t('dv.s.try') }}
            <a :href="sandboxURL + '/developers'" rel="noopener">{{ sandboxURL }}</a></p>
          <p v-if="sandbox" class="dv-try" data-testid="dv-try-here">{{ t('dv.s.try_here') }}</p>
          <h3>{{ t('dv.s.1') }}</h3>
          <p>{{ t('dv.s.1_text') }}</p>
          <h3>{{ t('dv.s.2') }}</h3>
          <p>{{ t('dv.s.2_text') }}</p>
          <pre class="code" data-testid="dv-first"><code>{{ firstCall }}</code></pre>
          <p>{{ t('dv.s.2_more') }}</p>
          <h3>{{ t('dv.s.3') }}</h3>
          <p>{{ t('dv.s.3_text') }}</p>
        </section>

        <section id="basics">
          <h2>{{ t('dv.nav.basics') }}</h2>
          <dl class="kv">
            <dt>{{ t('dv.b.base') }}</dt><dd><code data-testid="dv-base">{{ openBase }}</code></dd>
            <dt>{{ t('dv.b.auth') }}</dt><dd><code>Authorization: Bearer {{ keyPrefix }}…</code><br />{{ t('dv.b.auth_text') }}</dd>
            <dt>{{ t('dv.b.ids') }}</dt><dd>{{ t('dv.b.ids_text') }}</dd>
            <dt>{{ t('dv.b.money') }}</dt><dd>{{ t('dv.b.money_text') }}</dd>
            <dt>{{ t('dv.b.time') }}</dt><dd>{{ t('dv.b.time_text') }}</dd>
            <dt>{{ t('dv.b.pages') }}</dt><dd>{{ t('dv.b.pages_text') }}</dd>
            <dt>{{ t('dv.b.idem') }}</dt><dd>{{ t('dv.b.idem_text') }}</dd>
            <dt>{{ t('dv.b.errors') }}</dt><dd>{{ t('dv.b.errors_text') }}</dd>
            <dt>{{ t('dv.b.version') }}</dt>
            <dd data-testid="dv-version">{{ t('dv.b.version_text', { since: frozenSince }) }}
              <div v-if="!retiring.length" class="muted">{{ t('dv.b.retiring_none') }}</div>
              <ul v-else class="retiring-list" data-testid="dv-retiring-list">
                <li v-for="op in retiring" :key="opID(op)"><a :href="'#' + opID(op)" @click.prevent="q = ''; go(opID(op))"><code>{{ op.method }} {{ op.path }}</code></a>
                  {{ t('dv.r.retiring', { since: op.retiring!.since, sunset: op.retiring!.sunset, instead: op.retiring!.instead }) }}</li>
              </ul></dd>
            <dt>{{ t('dv.b.two') }}</dt><dd>{{ t('dv.b.two_text') }}</dd>
          </dl>
        </section>

        <section id="limits">
          <h2>{{ t('dv.nav.limits') }}</h2>
          <p>{{ t('dv.l.intro') }}</p>
          <div class="two">
            <table class="tbl" data-testid="dv-limits-key">
              <caption>{{ t('dv.l.keys') }}</caption>
              <thead><tr><th>{{ t('dv.l.layer') }}</th><th>{{ t('dv.l.value') }}</th></tr></thead>
              <tbody><tr v-for="l in keyLayers" :key="l" :data-layer="l"><td>{{ t('dv.l.' + l) }} <code class="muted">{{ l }}</code></td><td>{{ limitText(l, keyLimits[l]) }}</td></tr></tbody>
            </table>
            <table class="tbl" data-testid="dv-limits-partner">
              <caption>{{ t('dv.l.partners') }}</caption>
              <thead><tr><th>{{ t('dv.l.layer') }}</th><th>{{ t('dv.l.value') }}</th></tr></thead>
              <tbody><tr v-for="l in partnerLayers" :key="l" :data-layer="l"><td>{{ t('dv.l.' + l) }} <code class="muted">{{ l }}</code></td><td>{{ limitText(l, partnerLimits[l]) }}</td></tr></tbody>
            </table>
          </div>
          <ul>
            <li>{{ t('dv.l.test') }}</li>
            <li>{{ t('dv.l.busy') }}</li>
            <li>{{ t('dv.l.back') }}</li>
          </ul>
        </section>

        <section id="errors">
          <h2>{{ t('dv.nav.errors') }}</h2>
          <table class="tbl" data-testid="dv-errors">
            <caption>{{ t('dv.e.open') }}</caption>
            <thead><tr><th>{{ t('dv.e.code') }}</th><th>HTTP</th><th>{{ t('dv.e.what') }}</th></tr></thead>
            <tbody><tr v-for="[c, st] in openErrors" :key="c" :data-code="c"><td><code>{{ c }}</code></td><td>{{ st }}</td><td>{{ t('dv.e.' + c) }}</td></tr></tbody>
          </table>
          <table class="tbl">
            <caption>{{ t('dv.e.platform') }}</caption>
            <thead><tr><th>{{ t('dv.e.code') }}</th><th>HTTP</th><th>{{ t('dv.e.what') }}</th></tr></thead>
            <tbody><tr v-for="[c, st] in platformErrors" :key="c" :data-code="c"><td><code>{{ c }}</code></td><td>{{ st }}</td><td>{{ t('dv.e.' + c) }}</td></tr></tbody>
          </table>
        </section>

        <section id="webhooks">
          <h2>{{ t('dv.nav.webhooks') }}</h2>
          <p>{{ t('dv.w.intro') }}</p>
          <p>{{ t('dv.w.order') }}</p>
          <p data-testid="dv-w-object">{{ t('dv.w.object') }}</p>
          <p>{{ t('dv.w.poll') }}</p>
          <p>{{ t('dv.w.sign') }}</p>
          <h3>{{ t('dv.w.sample') }}</h3>
          <pre class="code"><code>{{ sampleEvent }}</code></pre>
          <h3 class="row-h">{{ t('dv.w.verify') }}
            <button type="button" class="copy" data-testid="dv-copy-verify" @click="copy('verify', verify)">{{ copied === 'verify' ? t('dv.r.copied') : t('dv.r.copy') }}</button>
          </h3>
          <pre class="code" data-testid="dv-verify"><code>{{ verify }}</code></pre>
          <h3>{{ t('dv.w.types') }}</h3>
          <table class="tbl" data-testid="dv-events">
            <thead><tr><th>{{ t('dv.w.type') }}</th><th>{{ t('dv.w.what') }}</th></tr></thead>
            <tbody><tr v-for="ty in eventTypes" :key="ty" :data-type="ty"><td><code>{{ ty }}</code></td><td>{{ t('oa.w.t.' + ty) }}</td></tr></tbody>
          </table>
        </section>

        <section id="ref">
          <h2>{{ t('dv.nav.ref') }}</h2>
          <div class="ref-bar">
            <input v-model="q" type="search" :placeholder="t('dv.r.search')" data-testid="dv-search" />
            <span class="muted">{{ spec ? t('dv.r.count', { n: found }) : failed ? '' : t('dv.r.loading') }}</span>
          </div>
          <p v-if="spec && !found" class="muted" data-testid="dv-none">{{ t('dv.r.none') }}</p>
          <div v-for="g in groups" :key="g.tag" class="group" :data-tag="g.tag">
            <h3>{{ tagName(g.tag) }}</h3>
            <OpBlock v-for="o in g.ops" :key="o.method + o.path" :op="o" :base="openBase" env-var="HIPPO_KEY" :lang="lang"
              :open="opened.has(opID(o))" :copied="copied" @toggle="toggle(o)" @copy="copy" />
          </div>
        </section>

        <section id="platform">
          <h2>{{ t('dv.nav.platform') }}</h2>
          <p>{{ t('dv.p.intro') }}</p>
          <ol class="steps">
            <li><b>{{ t('dv.p.1') }}</b> {{ t('dv.p.1_text') }}</li>
            <li><b>{{ t('dv.p.2') }}</b> {{ t('dv.p.2_text') }}</li>
            <li><b>{{ t('dv.p.3') }}</b> {{ t('dv.p.3_text') }}</li>
            <li><b>{{ t('dv.p.4') }}</b> {{ t('dv.p.4_text') }}</li>
            <li data-testid="dv-p-delivery"><b>{{ t('dv.p.5') }}</b> {{ t('dv.p.5_text') }}</li>
            <li data-testid="dv-p-address"><b>{{ t('dv.p.6') }}</b> {{ t('dv.p.6_text') }}</li>
            <li data-testid="dv-p-rider"><b>{{ t('dv.p.7') }}</b> {{ t('dv.p.7_text') }}</li>
            <li data-testid="dv-p-change"><b>{{ t('dv.p.8') }}</b> {{ t('dv.p.8_text') }}</li>
            <li data-testid="dv-p-credit"><b>{{ t('dv.p.9') }}</b> {{ t('dv.p.9_text') }}</li>
          </ol>
          <p class="dv-try" data-testid="dv-sim">{{ t('dv.p.sim') }}
            <a v-if="sandboxURL" :href="sandboxURL + '/developers#platform'" rel="noopener">{{ sandboxURL }}</a></p>
          <h3>{{ t('dv.p.ref') }}</h3>
          <div data-testid="dv-platform-ops">
            <OpBlock v-for="o in platOps" :key="o.method + o.path" :op="o" :base="platBase" env-var="HIPPO_TOKEN" :lang="lang"
              :open="opened.has(opID(o))" :copied="copied" @toggle="toggle(o)" @copy="copy" />
          </div>
          <h3>{{ t('dv.p.callbacks') }}</h3>
          <table class="tbl" data-testid="dv-callbacks">
            <thead><tr><th>{{ t('dv.w.type') }}</th><th>{{ t('dv.w.what') }}</th></tr></thead>
            <tbody><tr v-for="ty in callbackTypes" :key="ty" :data-type="ty"><td><code>{{ ty }}</code></td><td>{{ t('dv.cb.' + ty) }}</td></tr></tbody>
          </table>
        </section>

        <section id="changes">
          <h2>{{ t('dv.nav.changes') }}</h2>
          <ul class="changes" data-testid="dv-changes">
            <li v-for="[d, k, broke] in changes" :key="k"><time>{{ d }}</time>
              <span><span v-if="broke" class="tag retiring-tag" data-testid="dv-broke">{{ t('dv.tag.broke') }}</span>{{ t(k) }}</span></li>
          </ul>
        </section>

        <section id="downloads">
          <h2>{{ t('dv.nav.downloads') }}</h2>
          <ul class="downloads">
            <li><a href="/open/v1/openapi.json" target="_blank" rel="noopener" data-testid="dv-spec-open">{{ t('dv.d.open') }}</a> <code class="muted">/open/v1/openapi.json</code></li>
            <li><a href="/platform/v1/openapi.json" target="_blank" rel="noopener" data-testid="dv-spec-plat">{{ t('dv.d.plat') }}</a> <code class="muted">/platform/v1/openapi.json</code></li>
            <li><button type="button" class="dv-link" :disabled="!spec" data-testid="dv-postman-open" @click="postmanOpen">{{ t('dv.d.pm_open') }}</button></li>
            <li><button type="button" class="dv-link" :disabled="!plat" data-testid="dv-postman-plat" @click="postmanPlat">{{ t('dv.d.pm_plat') }}</button></li>
          </ul>
          <p class="muted">{{ t('dv.d.hint') }}</p>
          <p class="muted">{{ t('dv.d.sdk') }}</p>
        </section>
      </main>
    </div>
  </div>
</template>

<style>
.dv { --dv-ink: #1f2328; --dv-mute: #656d76; --dv-line: #d8dee4; --dv-soft: #f6f8fa; --dv-accent: #9b1c1c;
  color: var(--dv-ink); background: #fff; min-height: 100vh; font-size: 15px; line-height: 1.65; }
.dv code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: .88em; }
.dv .muted { color: var(--dv-mute); }
.dv-top { position: sticky; top: 0; z-index: 5; display: flex; align-items: center; justify-content: space-between; gap: 12px;
  padding: 10px 20px; background: var(--dv-accent); color: #fff; }
.dv-brand { color: #fff; text-decoration: none; display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; }
.dv-brand span { opacity: .85; font-size: 14px; }
.dv-acts { display: flex; gap: 8px; }
.dv-btn { border: 1px solid rgba(255,255,255,.6); background: transparent; color: #fff; padding: 4px 12px; border-radius: 6px;
  font-size: 14px; cursor: pointer; text-decoration: none; white-space: nowrap; }
.dv-btn.primary { background: #fff; color: var(--dv-accent); border-color: #fff; }
.dv-try { background: #f3f7ff; border-left: 3px solid #4a7bd0; padding: 8px 12px; border-radius: 4px; }
.dv-try a { word-break: break-all; }
.dv-sandbox { background: #fff4d6; color: #7a4b00; padding: 8px 20px; font-size: 14px; border-bottom: 1px solid #f0d58a; }
.dv-body { display: grid; grid-template-columns: 220px minmax(0, 1fr); max-width: 1180px; margin: 0 auto; }
.dv-nav { position: sticky; top: 52px; align-self: start; display: flex; flex-direction: column; padding: 24px 12px; gap: 2px; }
.dv-nav a { color: var(--dv-mute); text-decoration: none; padding: 4px 10px; border-radius: 6px; font-size: 14px; }
.dv-nav a:hover { background: var(--dv-soft); color: var(--dv-ink); }
.dv-main { padding: 24px 28px 80px; min-width: 0; }
.dv-main h1 { font-size: 28px; margin: 0 0 4px; }
.dv-main .lead { color: var(--dv-mute); margin: 0 0 16px; }
.dv-main section { padding-top: 12px; scroll-margin-top: 60px; }
.dv-main h2 { font-size: 21px; border-bottom: 1px solid var(--dv-line); padding-bottom: 6px; margin: 28px 0 12px; }
.dv-main h3 { font-size: 16px; margin: 18px 0 6px; }
.dv-main h4 { font-size: 14px; margin: 12px 0 4px; }
.dv .err { color: #b42318; }
.dv .langs { position: sticky; top: 52px; z-index: 4; display: flex; gap: 4px; flex-wrap: wrap; padding: 8px 0; background: #fff; }
.dv .langs button { border: 1px solid var(--dv-line); background: #fff; border-radius: 999px; padding: 2px 12px; font-size: 13px; cursor: pointer; }
.dv .langs button.on { background: var(--dv-ink); color: #fff; border-color: var(--dv-ink); }
.dv pre.code { background: #0d1117; color: #e6edf3; padding: 12px 14px; border-radius: 8px; overflow-x: auto; font-size: 13px;
  line-height: 1.5; margin: 6px 0 12px; white-space: pre; }
.dv pre.code code { font-size: 13px; }
.dv .kv { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 8px 16px; margin: 0; }
.dv .kv dt { font-weight: 600; }
.dv .kv dd { margin: 0; }
.dv .two { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.dv table.tbl { width: 100%; border-collapse: collapse; margin: 8px 0 16px; font-size: 14px; }
.dv table.tbl caption { text-align: left; font-weight: 600; padding: 4px 0; }
.dv table.tbl th, .dv table.tbl td { border-bottom: 1px solid var(--dv-line); padding: 6px 8px; text-align: left; vertical-align: top; }
.dv table.tbl th { background: var(--dv-soft); font-weight: 600; }
/* What a row means is prose with names of codes and events in it
   (merchant.fee_unlocked): a long name breaks before it pushes the table off
   a phone's side. */
.dv table.tbl td:last-child { overflow-wrap: anywhere; }
.dv .ref-bar { display: flex; gap: 12px; align-items: center; margin-bottom: 8px; }
.dv .ref-bar input { flex: 1; max-width: 420px; padding: 6px 10px; border: 1px solid var(--dv-line); border-radius: 6px; font-size: 14px; }
.dv .group h3 { margin-top: 20px; }
.dv .op { border: 1px solid var(--dv-line); border-radius: 8px; margin: 6px 0; scroll-margin-top: 100px; }
.dv .op.open { border-color: #b8c0c8; }
.dv .op-head { width: 100%; display: flex; gap: 10px; align-items: baseline; padding: 8px 10px; background: none; border: 0;
  text-align: left; cursor: pointer; font: inherit; color: inherit; flex-wrap: wrap; }
.dv .op-head:hover { background: var(--dv-soft); }
.dv .op-head .m { font: 700 12px ui-monospace, monospace; min-width: 52px; padding: 1px 6px; border-radius: 4px; text-align: center; color: #fff; }
.dv .m.get { background: #1a7f37; } .dv .m.post { background: #0969da; } .dv .m.patch, .dv .m.put { background: #9a6700; }
.dv .m.delete { background: #cf222e; }
.dv .op-head .p { font-weight: 600; word-break: break-all; }
.dv .op-head .s { color: var(--dv-mute); font-size: 14px; flex: 1 1 240px; }
.dv .money-tag { font-size: 12px; padding: 0 6px; border-radius: 4px; background: #fff4d6; color: #7a4b00; }
.dv .retiring-tag { font-size: 12px; padding: 0 6px; border-radius: 4px; background: #fde8e6; color: #9b1c1c; margin-right: 6px; white-space: nowrap; }
.dv .retiring { margin: 0 0 10px; padding: 8px 12px; border-radius: 8px; background: #fde8e6; color: #7a1616; }
.dv .retiring-list { margin: 6px 0 0; padding-left: 18px; }
.dv .op-body { padding: 4px 12px 8px; border-top: 1px solid var(--dv-line); }
.dv .facts { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 12px; margin: 8px 0; font-size: 14px; }
.dv .facts dt { color: var(--dv-mute); }
.dv .facts dd { margin: 0; }
.dv .perm { background: var(--dv-soft); padding: 0 6px; border-radius: 4px; margin-right: 4px; }
.dv table.params { border-collapse: collapse; font-size: 14px; width: 100%; }
.dv table.params td { border-bottom: 1px solid var(--dv-line); padding: 4px 8px 4px 0; vertical-align: top; }
.dv table.params td:first-child { white-space: nowrap; }
.dv table.fields td:nth-child(2) { white-space: nowrap; }
.dv .fields-box { max-height: 360px; overflow: auto; border: 1px solid var(--dv-line); border-radius: 8px; padding: 0 10px; }
.dv .row-h { display: flex; align-items: center; gap: 10px; }
.dv .copy { font-size: 12px; border: 1px solid var(--dv-line); background: #fff; border-radius: 6px; padding: 0 8px; cursor: pointer; }
.dv .steps li { margin-bottom: 6px; }
.dv .changes { list-style: none; padding: 0; }
.dv .changes li { display: grid; grid-template-columns: 100px minmax(0, 1fr); gap: 12px; padding: 6px 0; border-bottom: 1px solid var(--dv-line); }
.dv .changes time { color: var(--dv-mute); font-variant-numeric: tabular-nums; }
.dv .downloads { padding-left: 18px; }
.dv .dv-link { background: none; border: 0; padding: 0; color: #0969da; cursor: pointer; font: inherit; }
.dv .dv-link:disabled { color: var(--dv-mute); cursor: default; }
.dv-main a { color: #0969da; }
@media (max-width: 860px) {
  .dv-body { grid-template-columns: minmax(0, 1fr); }
  .dv-nav { position: static; flex-direction: row; overflow-x: auto; padding: 8px 12px; border-bottom: 1px solid var(--dv-line); }
  .dv-nav a { white-space: nowrap; }
  .dv-main { padding: 16px 14px 60px; }
  .dv .two { grid-template-columns: minmax(0, 1fr); }
  .dv .kv { grid-template-columns: minmax(0, 1fr); gap: 2px; }
  .dv .kv dd { margin-bottom: 8px; }
  .dv-brand span { display: none; }
}
</style>
