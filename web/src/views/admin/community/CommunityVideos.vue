<script setup lang="ts">
// "视频" (docs/PLAZA_VIDEO_DESIGN.md §12): the numbers of the posts' long
// videos, how much was sent today, and the latest ones: which way each went,
// how long each step took and what went wrong.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { bytesOf, bytesText, clock } from '../../../video/plan'
import { fmtDateTime } from '../util'
import VideoUse from './VideoUse.vue'
import { CHAT_BLUR_KINDS, CHAT_LOOK_KINDS, CHAT_VIDEO_KINDS, chatVideoUse, saveVideoRules, videoRules, type ChatVideoUse, type VideoRow, type VideoRules, type VideoRulesPage } from './videos'

const page = ref<VideoRulesPage | null>(null)
// two tabs: the posts' videos, and the chats' (docs/CHAT_VIDEO_DESIGN.md §13)
const route = useRoute(), router = useRouter()
const tab = ref(route.query.tab === 'chat' ? 'chat' : 'post')
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v === 'chat' ? 'chat' : undefined } }) })
// the chats' last 24 hours, numbers only (docs/CHAT_VIDEO_DESIGN.md §13)
const use = ref<ChatVideoUse | null>(null)
watch(tab, v => { if (v === 'chat' && !use.value) chatVideoUse().then(u => { use.value = u }, e => { error.value = communityError(e) }) }, { immediate: true })
const pct = (a: number, b: number) => b > 0 ? `${Math.round(a * 1000 / b) / 10}%` : '—'
const faultLine = (f: ChatVideoUse['faults'][number]) => t('cy.vd.e.' + f.error) + (f.why ? `（${f.why}）` : '')
const lookedAny = computed(() => !!use.value && use.value.all.pass + use.value.all.held + use.value.all.doubt + use.value.all.unlooked > 0)
const CHAT_NUMS = [['person_mins', 0, 3000], ['new_mins', 0, 3000], ['store_mins', 0, 30000], ['rider_mins', 0, 3000], ['hour_count', 1, 100], ['keep_days', 7, 365]] as const
const r = reactive({} as VideoRules)
const error = ref(''), saved = ref(false), busy = ref(false)
const GROUPS = [
  ['all', [['max_mins', 1, 30], ['kbps', 500, 2500], ['fps', 24, 30], ['every_secs', 5, 60], ['person_gb', 1, 1000], ['platform_gb', 1, 100000], ['raw_gb', 1, 4]]],
  ['person', [['person_count', 0, 100], ['person_mins', 0, 3000], ['new_count', 0, 100], ['new_mins', 0, 3000], ['held_first', 0, 100], ['held_mins', 0, 30]]],
  ['store', [['store_count', 0, 100], ['store_mins', 0, 3000]]],
] as const
async function load() {
  try { page.value = await videoRules(); Object.assign(r, JSON.parse(JSON.stringify(page.value.rules))) } catch (e) { error.value = communityError(e) }
}
onMounted(load)
// the platform is told at the same share (videos_use.go videoFullPct)
const near = computed(() => !!page.value && page.value.sent_today >= page.value.rules.platform_gb * 2 ** 30 * 0.8)
const dirty = computed(() => !!page.value && JSON.stringify(r) !== JSON.stringify(page.value.rules))
async function save() {
  busy.value = true; error.value = ''; saved.value = false
  try { await saveVideoRules(JSON.parse(JSON.stringify(r))); await load(); saved.value = true } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const span = (a?: string, b?: string) => a && b ? clock(Math.max(0, (new Date(b).getTime() - new Date(a).getTime()) / 1000)) : ''
const took = (v: VideoRow) => [['sent', span(v.at, v.sent_at)], ['made', span(v.sent_at, v.made_at)], ['looked', span(v.made_at, v.ready_at)]]
  .filter(x => x[1]).map(x => t('cy.vd.k.' + x[0], { t: x[1] })).join(' · ')
const way = (v: VideoRow) => [t('cy.vd.w.' + v.route), v.client?.x ? t('cy.vd.w.x', { x: v.client.x }) : '', v.client?.around ? t('cy.vd.w.around') : '', v.rendered ? t('cy.vd.w.rendered') : ''].filter(Boolean).join(' · ')
const tag = (v: VideoRow) => v.state === 'ready' ? ['pass', 'off'].includes(v.verdict) ? 'ok' : 'warn' : v.state === 'failed' ? v.error === 'cancelled' ? '' : 'bad' : 'brand'
</script>

<template>
  <div class="adm-page cvd" data-testid="community-videos">
    <h1>{{ t('cy.vd') }}</h1>
    <div class="tabs" role="tablist">
      <button v-for="k in ['post', 'chat']" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-testid="'vd-tab-' + k" @click="tab = k">{{ t('cy.vd.t.' + k) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="vd-error">{{ error }}</div>
    <template v-if="page && tab === 'chat' && r.chat">
      <p class="muted">{{ t('cy.vc.sub') }}</p>
      <div v-if="!page.on" class="banner warn" data-testid="vc-no-store">{{ t('cy.vc.no_store') }} <router-link to="/admin/storage">{{ t('cy.vd.no_store_go') }} ›</router-link></div>
      <form class="panel rules" data-testid="vc-rules" @submit.prevent="save">
        <h2>{{ t('cy.vd.r') }}</h2>
        <label class="line"><input v-model="r.chat.off" type="checkbox" data-testid="vc-off" /> <span>{{ t('cy.vc.off') }} <small class="muted">{{ t('cy.vc.off_h') }}</small></span></label>
        <h3>{{ t('cy.vc.kinds') }}</h3>
        <table class="data kinds">
          <thead><tr><th>{{ t('cy.vc.c.kind') }}</th><th>{{ t('cy.vc.c.on') }}</th><th>{{ t('cy.vc.c.mins') }}</th><th>{{ t('cy.vc.c.look') }}</th><th>{{ t('cy.vc.c.blur') }}</th></tr></thead>
          <tbody><tr v-for="k in CHAT_VIDEO_KINDS" :key="k" :data-kind="k" data-testid="vc-kind">
            <td>{{ t('cy.vc.k.' + k) }}</td>
            <td><input v-if="r.chat.kinds[k]" v-model="r.chat.kinds[k].on" type="checkbox" :data-testid="'vc-on-' + k" /></td>
            <td><input v-if="r.chat.kinds[k]" v-model.number="r.chat.kinds[k].max_mins" type="number" min="1" max="30" step="1" required :data-testid="'vc-mins-' + k" /></td>
            <td><input v-if="r.chat.kinds[k] && CHAT_LOOK_KINDS.includes(k)" v-model="r.chat.kinds[k].look" type="checkbox" :data-testid="'vc-look-' + k" /><span v-else class="muted">—</span></td>
            <td><input v-if="r.chat.kinds[k] && CHAT_BLUR_KINDS.includes(k)" v-model="r.chat.kinds[k].blur" type="checkbox" :data-testid="'vc-blur-' + k" /><span v-else class="muted">—</span></td>
          </tr></tbody>
        </table>
        <p class="small muted">{{ t('cy.vc.look_h', { n: r.every_secs }) }}</p>
        <p class="small muted">{{ t('cy.vc.blur_h') }}</p>
        <h3>{{ t('cy.vc.day') }}</h3>
        <div class="grid">
          <label v-for="[k, lo, hi] in CHAT_NUMS" :key="k">{{ t('cy.vc.' + k) }}<input v-model.number="r.chat[k]" type="number" :min="lo" :max="hi" step="1" required :data-testid="'vc-' + k" />
            <small v-if="k === 'keep_days'" class="muted">{{ t('cy.vc.keep_h') }}</small></label>
        </div>
        <p class="muted small">{{ t('cy.vc.support_h') }}</p>
        <div class="foot"><button class="btn primary" :disabled="busy || !dirty" data-testid="vc-save">{{ t('cy.vd.save') }}</button>
          <button type="button" class="btn" @click="r.chat = JSON.parse(JSON.stringify(page.defaults.chat))">{{ t('cy.vd.reset') }}</button>
          <span v-if="saved && !dirty" class="good" data-testid="vc-saved">{{ t('cy.vd.saved') }}</span><small class="muted">{{ t('cy.vd.note') }}</small></div>
      </form>
      <section v-if="use" class="panel" data-testid="vc-use">
        <h2>{{ t('cy.vc.u') }} <small class="muted">{{ t('cy.vc.u.sub') }}</small></h2>
        <p v-if="!use.all.n" class="muted" data-testid="vc-use-none">{{ t('cy.vc.u.none') }}</p>
        <template v-else>
          <div class="tiles">
            <div data-testid="vc-use-n"><b>{{ use.all.n }}</b><span>{{ t('cy.vc.u.n') }}</span><small>{{ t('cy.vc.u.mins', { n: use.all.mins }) }}</small></div>
            <div data-testid="vc-use-bytes"><b>{{ bytesText(use.all.bytes) }}</b><span>{{ t('cy.vc.u.bytes') }}</span></div>
            <div data-testid="vc-use-ok"><b>{{ pct(use.all.ready, use.all.ready + use.all.failed) }}</b><span>{{ t('cy.vc.u.ok') }}</span><small>{{ t('cy.vc.u.ok_s', { a: use.all.ready, b: use.all.failed }) }}</small></div>
            <div data-testid="vc-use-wait"><b>{{ t('cy.vc.u.secs', { n: use.all.wait_half }) }}</b><span>{{ t('cy.vc.u.wait') }}</span></div>
            <div data-testid="vc-use-local"><b>{{ pct(use.all.local, use.all.local + use.all.copy + use.all.raw) }}</b><span>{{ t('cy.vc.u.local') }}</span><small>{{ t('cy.vc.u.ways', { c: use.all.copy, r: use.all.raw }) }}</small></div>
          </div>
          <div class="scroll"><table class="data">
            <thead><tr><th v-for="c in ['kind', 'n', 'ok', 'mins', 'bytes', 'wait']" :key="c">{{ t('cy.vc.u.c.' + c) }}</th></tr></thead>
            <tbody><tr v-for="k in use.kinds" :key="k.kind" data-testid="vc-use-kind" :data-kind="k.kind" :data-n="k.n">
              <td>{{ t('cy.vc.k.' + k.kind) }}</td><td>{{ k.n }}</td><td>{{ pct(k.ready, k.ready + k.failed) }}</td><td>{{ k.mins }}</td><td class="nw">{{ bytesText(k.bytes) }}</td>
              <td class="nw">{{ t('cy.vc.u.secs', { n: k.wait_half }) }}</td>
            </tr></tbody></table></div>
          <p v-if="lookedAny" class="small" data-testid="vc-use-look">{{ t('cy.vc.u.look', use.all) }}</p>
          <p v-if="use.faults.length" class="small fault" data-testid="vc-use-faults">{{ t('cy.vc.u.faults') }}{{ use.faults.map(f => t('cy.vc.u.fault', { what: faultLine(f), n: f.n })).join('、') }}</p>
        </template>
        <p class="private small">🔒 {{ t('cy.vc.u.private') }}</p>
      </section>
    </template>
    <template v-if="page && tab === 'post'">
      <p class="muted">{{ t('cy.vd.sub') }}</p>
      <div v-if="!page.on" class="banner warn" data-testid="vd-no-store">{{ t('cy.vd.no_store') }} <router-link to="/admin/storage">{{ t('cy.vd.no_store_go') }} ›</router-link></div>
      <div v-if="near" class="banner warn" data-testid="vd-near">{{ t('cy.vd.near', { a: bytesText(page.sent_today), b: bytesText(page.rules.platform_gb * 2 ** 30) }) }}</div>
      <p v-else class="muted small" data-testid="vd-today">{{ t('cy.vd.today', { a: bytesText(page.sent_today), b: bytesText(page.rules.platform_gb * 2 ** 30) }) }}</p>
      <form class="panel rules" @submit.prevent="save">
        <h2>{{ t('cy.vd.r') }}</h2>
        <label class="line"><input v-model="r.off" type="checkbox" data-testid="vd-off" /> <span>{{ t('cy.vd.off') }} <small class="muted">{{ t('cy.vd.off_h') }}</small></span></label>
        <label class="line"><input v-model="r.small" type="checkbox" data-testid="vd-small" /> <span>{{ t('cy.vd.small') }} <small class="muted">{{ t('cy.vd.small_h') }}</small></span></label>
        <label class="line"><input v-model="r.danmaku" type="checkbox" data-testid="vd-danmaku" /> <span>{{ t('cy.vd.danmaku') }} <small class="muted">{{ t('cy.vd.danmaku_h') }}</small></span></label>
        <template v-for="[g, nums] in GROUPS" :key="g">
        <h3>{{ t('cy.vd.g.' + g) }}</h3>
        <div class="grid">
          <label v-if="g === 'all'">{{ t('cy.vd.side') }}<select v-model.number="r.side" data-testid="vd-side"><option v-for="s in [480, 540, 720]" :key="s" :value="s">{{ s }}p</option></select></label>
          <label v-for="[k, lo, hi] in nums" :key="k">{{ t('cy.vd.' + k) }}<input v-model.number="r[k]" type="number" :min="lo" :max="hi" step="1" required :data-testid="'vd-' + k" />
            <small v-if="k === 'kbps'" class="muted">{{ t('cy.vd.kbps_h', { size: bytesText(bytesOf({ kbps: Number(r.kbps) || 0 }, 1800)) }) }}</small></label>
        </div>
        </template>
        <div class="foot"><button class="btn primary" :disabled="busy || !dirty" data-testid="vd-save">{{ t('cy.vd.save') }}</button>
          <button type="button" class="btn" @click="Object.assign(r, { ...JSON.parse(JSON.stringify(page.defaults)), chat: r.chat })">{{ t('cy.vd.reset') }}</button>
          <span v-if="saved && !dirty" class="good" data-testid="vd-saved">{{ t('cy.vd.saved') }}</span><small class="muted">{{ t('cy.vd.note') }}</small></div>
      </form>
      <VideoUse />
      <section class="panel">
        <h2>{{ t('cy.vd.latest') }}</h2>
        <p v-if="!page.latest.length" class="muted">{{ t('cy.vd.none') }}</p>
        <div v-else class="scroll"><table class="data">
          <thead><tr><th v-for="c in ['when', 'store', 'file', 'way', 'out', 'took', 'state']" :key="c">{{ t('cy.vd.c.' + c) }}</th></tr></thead>
          <tbody><tr v-for="v in page.latest" :key="v.id" data-testid="vd-row" :data-id="v.id" :data-state="v.state">
            <td class="nw">{{ fmtDateTime(v.at) }}</td><td>{{ v.customer || v.store }}<br v-if="v.customer" /><small v-if="v.customer" class="muted">{{ t('cy.vd.customer') }}</small></td>
            <td>{{ v.source.w }}×{{ v.source.h }} {{ v.source.codec }}<br /><small class="muted">{{ clock(v.source.secs) }} · {{ bytesText(v.source.size) }}</small></td>
            <td>{{ way(v) }}</td>
            <td class="nw">{{ clock(v.secs) }}<br /><small class="muted">{{ v.size ? bytesText(v.size) : '' }}</small></td>
            <td><small>{{ took(v) }}</small></td>
            <td><span class="tag" :class="tag(v)">{{ t('cy.vd.s.' + v.state) }}</span>
              <small v-if="v.error" class="muted"> {{ t('cy.vd.e.' + v.error) }}</small><small v-else-if="v.verdict" class="muted"> {{ t('cy.vd.v.' + v.verdict) }}</small>
              <small v-if="v.detail || v.reason" class="why">{{ v.detail || v.reason }}</small></td>
          </tr></tbody></table></div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.cvd { display: grid; gap: 12px; align-content: start; }
.cvd h1, .cvd p { margin: 0; }
.tabs { display: flex; gap: 6px; border-bottom: 1px solid var(--line); }
.tabs button { border: 0; background: none; font: inherit; padding: 8px 14px; cursor: pointer; color: #6b5a4c; border-bottom: 2px solid transparent; margin-bottom: -1px; }
.tabs button.on { color: var(--brand); border-bottom-color: var(--brand); font-weight: 600; }
.kinds input[type=number] { width: 90px; font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 8px; } h2 { font-size: 16px; margin: 0 0 10px; } h3 { font-size: 14px; margin: 16px 0 8px; }
.panel { background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 14px 16px; min-width: 0; }
.line { display: flex; gap: 8px; align-items: center; margin-bottom: 12px; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(210px, 1fr)); gap: 12px 16px; }
.grid label { display: grid; gap: 4px; align-content: start; font-size: 14px; }
.grid input, .grid select { font: inherit; padding: 6px 10px; border: 1px solid var(--line); border-radius: 8px; width: 100%; box-sizing: border-box; }
.foot { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; margin-top: 14px; } .good { color: #2f7d4f; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 10px; margin-bottom: 12px; }
.tiles div { display: grid; gap: 2px; background: #faf5ee; border-radius: 10px; padding: 10px 12px; }
.tiles b { font-size: 22px; } .tiles span { font-size: 13px; color: #6b5a4c; } .tiles small { font-size: 12px; color: #8a7768; }
.fault { background: #faf5ee; border-radius: 8px; padding: 8px 10px; margin-top: 10px !important; }
.private { background: #eef6f1; border: 1px solid #cfe5d7; border-radius: 8px; padding: 8px 10px; margin-top: 12px !important; color: #2f5d43; }
.scroll { overflow-x: auto; } td { vertical-align: top; } .nw { white-space: nowrap; } .why { display: block; max-width: 280px; color: #8b5b1d; overflow-wrap: anywhere; }
</style>
