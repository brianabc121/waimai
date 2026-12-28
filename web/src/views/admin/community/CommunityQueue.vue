<script setup lang="ts">
// "内容审核" (docs/FEED_PLAZA_DESIGN.md §11.1, §11.7, mockup 09): the open
// cases, the urgent first; one case with its words, pictures, what the model
// and the word list found and who reported it; and the decision, with the
// notice the writer will get spelled out before it goes.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { isNavigationFailure, NavigationFailureType, onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { has, pick, t } from '../../../i18n'
import { avatarOf, communityError } from '../../../posts'
import '../../../hiring'
import '../channels/channels'
import { fmtDateTime } from '../util'
import './groupsAdmin'
import { caseDetail, cleanSame, decide, MUTE_DAYS, openCase, PAUSE_DAYS, queue, rules, RULES, SOURCES, translateCase, waited, type ModCase, type ModCaseDetail } from './community'
import { ApiError } from '../../../api'
import { clock } from '../../../video/plan'
import VideoFrames from './VideoFrames.vue'
import VideoWatch from './VideoWatch.vue'
import { latest } from '../../../retry'

const route = useRoute(), router = useRouter()
const status = ref<'open' | 'closed'>('open')
// ?source= opens the queue on one source (冷启动 links to its checks and takedowns)
const askedSource = String(route.query.source ?? '')
const kind = ref(''), source = ref((SOURCES as readonly string[]).includes(askedSource) ? askedSource : '')
const list = ref<ModCase[]>([]), counts = ref<Record<string, number>>({}), total = ref(0)
const error = ref(''), busy = ref(false)
const openId = computed(() => Number(route.query.case) || 0)
const cur = ref<ModCaseDetail | null>(null)

// the filters last picked are the ones shown (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = await queue(status.value, kind.value, source.value)
    if (!mine()) return
    list.value = r.cases; counts.value = r.counts; total.value = r.total
    if (!openId.value && list.value.length && window.matchMedia('(min-width: 1100px)').matches) show(list.value[0].id)
  } catch (e) { if (mine()) error.value = communityError(e) }
}
const appealDays = ref(14)
onMounted(() => { void load(); void rules().then(r => { appealDays.value = r.appeal_days }).catch(() => null) })
watch([status, kind, source], load)

const d = reactive({ decision: 'remove', rule: 0, note: '', mute: 0, pause: 0, tr: '', at: null as number | null, copied: false })
// a listing, or a message of a listing's conversation: the stop is in the market, not the community (§8.6)
const market = computed(() => cur.value?.kind === 'listing' || !!cur.value?.content?.link?.startsWith('/market/'))
// a home, or a message of a home's conversation: the stop is in homes (docs/HOMES_DESIGN.md FY68)
const house = computed(() => cur.value?.kind === 'house' || cur.value?.kind === 'house_want' || !!cur.value?.content?.link?.startsWith('/homes/'))
// a private chat of two group mates (docs/USER_GROUP_DESIGN.md §21): only what
// was reported of it is here; who wrote a line is the one reported or the other
const dmSide = (sender: string) => {
  const hit = cur.value?.content?.thread?.find(m => m.id === cur.value?.target_id)
  return t(sender === 'system' ? 'cy.side.system' : !hit || hit.sender === sender ? 'cy.side_dm.it' : 'cy.side_dm.them')
}
// another case opened meanwhile: what comes back for this one is dropped
// (review 5b80f72 F07b-5)
async function read() {
  const at = openId.value
  cur.value = null; d.tr = ''
  if (!at) return
  try {
    const c = await caseDetail(at)
    if (openId.value !== at) return
    cur.value = c
    Object.assign(d, { decision: c.ai_verdict === 'pass' ? 'keep' : 'remove', rule: c.ai_rule || c.rule || (c.sources.includes('dupe') ? 5 : 0), note: '', mute: 0, pause: 0, at: null, copied: false })
  } catch (e) { if (openId.value === at) error.value = communityError(e) }
}
watch(openId, read, { immediate: true })
// ---- a long video (docs/PLAZA_VIDEO_DESIGN.md §10.3) ----
const seek = reactive({ at: 0, n: 0 }), now = ref(0)
watch(openId, () => { now.value = 0 })
function playFrom(at: number) { seek.at = at; seek.n++; now.value = at }
const video = computed(() => cur.value?.video)
const down = computed(() => d.decision === 'remove' || d.decision === 'severe')
// a video that is not their own is told about as what did not happen to them
watch(() => d.copied, on => { if (on && !d.rule) d.rule = 4 })
const thumb = (c: ModCase) => { const m = c.content?.media[0]; return m?.t === 'video' ? m : null }
// one a person points out, by its link
const link = ref('')
async function openLink() {
  if (!link.value.trim()) return
  error.value = ''
  try {
    const { id } = await openCase(link.value.trim())
    link.value = ''
    if (status.value === 'open') void load(); else status.value = 'open'
    show(id)
  } catch (e) { error.value = e instanceof ApiError && e.code === 'POST_GONE' ? t('cy.link_gone') : e instanceof ApiError && e.code === 'VALIDATION' ? t('cy.link_bad') : communityError(e) }
}
// Once another page is asked for, the address is no longer this page's to
// write: the first case, opened when the list answers, used to start a
// navigation of its own, which called off a click on the menu made while the
// list was on its way, and the page stayed where it was (e2e/plaza-reco.cjs
// timed out so). As ServiceOrdersView does.
let leaving = false
onBeforeRouteLeave(() => { leaving = true })
onBeforeUnmount(router.afterEach((_to, _from, failure) => { if (isNavigationFailure(failure, NavigationFailureType.aborted)) leaving = false }))
const show = (id?: number) => { if (!leaving) void router.replace({ query: { ...route.query, case: id ? String(id) : undefined } }) }

async function translate() {
  if (!cur.value) return
  try { d.tr = (await translateCase(cur.value.id)).text } catch (e) { error.value = communityError(e) }
}

const customer = computed(() => !!cur.value?.customer_id)
// the words that were hit; "#flag" is why it was held, shown with the flags
const words = computed(() => (cur.value?.hit_words ?? []).filter(w => !w.startsWith('#')))
// counted in characters both ways (an emoji is one): … only when cut (review 5b80f72 F07b-21)
const excerpt = computed(() => { const c = [...(cur.value?.content?.body ?? '')]; return c.slice(0, 20).join('') + (c.length > 20 ? '…' : '') })
const notice = computed(() => {
  const c = cur.value
  if (!c) return ''
  if (d.decision === 'keep') return t('cy.notice_keep')
  if (c.kind === 'person') return t('cy.notice_person')
  if (d.decision === 'out') return c.customer_id ? t('cy.notice_out', { ex: excerpt.value, rule: d.rule || '?', days: appealDays.value }) : t('cy.notice_store')
  if (!customer.value) return t('cy.notice_store')
  const days = d.decision === 'severe' ? -1 : d.mute
  const mute = days === -1 ? t('cy.notice_forever') : days > 0 ? t('cy.notice_mute', { n: days }) : ''
  if (video.value && d.copied) return t('cy.notice_copied', { ex: excerpt.value, mute, days: appealDays.value })
  if (video.value && d.at != null) return t('cy.notice_at', { ex: excerpt.value, at: clock(d.at), rule: d.rule || '?', mute, days: appealDays.value })
  return t('cy.notice_remove', { what: t('cy.kind_' + c.kind), ex: excerpt.value, rule: d.rule || '?', mute, days: appealDays.value })
})
// what can be decided: a post can also be kept out of the plaza (§11.4)
const choices = computed(() => cur.value?.kind === 'post' ? ['remove', 'out', 'keep', 'severe'] : ['remove', 'keep', 'severe'])
// "疑似刷屏": every one of the same words of the last two days at once (§12.3)
const cleaned = ref(-1)
// the count of another case is not shown on this one (review 5b80f72 F07b-13)
watch(openId, () => { cleaned.value = -1 })
async function cleanBatch() {
  const c = cur.value
  if (!c) return
  const rule = d.rule || 5
  if (!confirm(t('cy.clean_same_confirm', { rule }))) return
  busy.value = true; error.value = ''
  try {
    cleaned.value = (await cleanSame(c.id, rule)).removed
    await load()
    await read()
  } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const canDo = computed(() => !!cur.value && cur.value.status === 'open' && !busy.value && (d.decision === 'keep' || d.rule > 0))
async function go() {
  const c = cur.value
  if (!c || !canDo.value) return
  if (d.decision === 'severe' && !confirm(t('cy.severe_confirm'))) return
  busy.value = true; error.value = ''
  try {
    await decide(c.id, { decision: d.decision, rule: d.decision === 'keep' ? 0 : d.rule, note: d.note.trim(), mute_days: d.decision === 'remove' && customer.value ? d.mute : 0,
      pause_days: d.decision !== 'keep' && !customer.value && c.kind !== 'person' ? d.pause : 0,
      ...(video.value && down.value ? { at_secs: d.copied ? undefined : d.at ?? undefined, copied: d.copied } : {}) })
    next(c.id)
    await load()
  } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
function next(id: number) {
  const i = list.value.findIndex(x => x.id === id)
  const n = list.value[i + 1] ?? list.value.find(x => x.id !== id)
  show(n?.id)
}
const name = (c: ModCase) => c.content ? (c.content.author.kind === 'brand' ? pick(c.content.author.name, c.content.author.name_en || c.content.author.name) : c.content.author.name) : ''
const tagCls = (c: ModCase) => c.priority === 1 ? 'bad' : c.priority === 2 ? 'warn' : ''
function head(c: ModCase): string {
  const parts = c.sources.map(s => t('cy.src.' + s))
  if (c.reports) parts.push(t('cy.score', { n: c.reports, score: c.report_score }))
  if (c.ai_verdict && c.ai_verdict !== 'pass') parts.push(t('cy.ai.' + c.ai_verdict))
  return parts.join(' · ')
}
function keys(e: KeyboardEvent) {
  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) void go()
}
</script>

<template>
  <div class="page cyq" data-testid="community-queue" @keydown="keys">
    <p class="muted small" style="margin:0">{{ t('cy.intro') }}</p>
    <div class="cyq-bar">
      <div class="seg">
        <button type="button" :class="{ on: status === 'open' && kind !== 'video' }" data-testid="cyq-open" @click="status = 'open'; kind = kind === 'video' ? '' : kind">{{ t('cy.open') }} {{ total && status === 'open' && kind !== 'video' ? total : '' }}</button>
        <button type="button" :class="{ on: status === 'open' && kind === 'video' }" data-testid="cyq-videos" @click="status = 'open'; kind = 'video'">{{ t('cy.videos') }} {{ counts.video || '' }}</button>
        <button type="button" :class="{ on: status === 'closed' }" data-testid="cyq-closed" @click="status = 'closed'">{{ t('cy.closed') }}</button>
      </div>
      <span class="chips">
        <span class="tag bad">{{ t('cy.p1') }} {{ counts.p1 ?? 0 }}</span>
        <span class="tag warn">{{ t('cy.p2') }} {{ counts.p2 ?? 0 }}</span>
        <span class="tag">{{ t('cy.p3') }} {{ counts.p3 ?? 0 }}</span>
      </span>
      <select v-model="kind"><option value="">{{ t('cy.k_all') }}</option><option value="post">{{ t('cy.k_post') }}</option><option value="video">{{ t('cy.k_video') }}</option><option value="comment">{{ t('cy.k_comment') }}</option>
        <option value="gmsg">{{ t('cy.k_gmsg') }}</option><option value="group">{{ t('cy.k_group') }}</option>
        <option value="job">{{ t('cy.k_job') }}</option><option value="listing">{{ t('cy.k_listing') }}</option><option value="house">{{ t('cy.k_house') }}</option><option value="house_want">{{ t('cy.k_house_want') }}</option><option value="deal">{{ t('cy.k_deal') }}</option>
        <option value="news_comment">{{ t('cy.k_news_comment') }}</option>
        <option value="review">{{ t('cy.k_review') }}</option></select>
      <select v-model="source"><option v-for="s in SOURCES" :key="s" :value="s">{{ t('cy.src.' + s) }}</option></select>
      <form class="lk" @submit.prevent="openLink"><input v-model="link" :placeholder="t('cy.link')" data-testid="cyq-link" /><button class="btn small" :disabled="!link.trim()" data-testid="cyq-link-go">{{ t('cy.link_go') }}</button></form>
    </div>
    <div v-if="counts.video_late" class="banner warn" data-testid="cyq-video-late">{{ t('cy.video_late', { n: counts.video_late }) }}</div>
    <div v-if="error" class="banner bad" data-testid="cyq-error">{{ error }}</div>

    <div class="cyq-cols">
      <div class="cyq-list card">
        <div v-if="!list.length" class="muted small none" data-testid="cyq-none">{{ t('cy.none') }}</div>
        <button v-for="c in list" :key="c.id" type="button" class="it" :class="{ on: openId === c.id, ['p' + c.priority]: true }" data-testid="cyq-case" :data-id="c.id" @click="show(c.id)">
          <span class="row between"><span class="tag" :class="tagCls(c)">{{ head(c) }}</span>
            <small class="muted">{{ status === 'open' ? t('cy.waited', { t: waited(c.opened_at) }) : fmtDateTime(c.closed_at ?? null) }}</small></span>
          <span v-if="thumb(c)" class="tv"><span class="th"><img v-if="thumb(c)!.poster" :src="thumb(c)!.poster" alt="" loading="lazy" @error="($event.target as HTMLElement).hidden = true" /><b v-if="thumb(c)!.secs">{{ clock(thumb(c)!.secs!) }}</b></span><span class="t2">{{ c.content?.body || '—' }}</span></span>
          <span v-else class="tx">{{ c.content?.media.length && !c.content.body ? t('cy.pic') : c.content?.body || '—' }}</span>
          <small class="muted">{{ name(c) }} · {{ t('cy.kind_' + c.kind) }}</small>
        </button>
      </div>

      <div v-if="!cur" class="card muted small none">{{ t('cy.pick') }}</div>
      <template v-else>
        <div class="cyq-main">
          <div class="card" data-testid="cyq-content">
            <div class="who">
              <span class="av"><img v-if="cur.content && avatarOf(cur.content.author)" :src="avatarOf(cur.content.author)" alt="" /><i v-else>{{ [...name(cur)][0] }}</i></span>
              <div class="grow">
                <b>{{ name(cur) }}</b> <span class="tag">{{ cur.customer_id ? t('cy.customer_author') : t('cy.store_author') }}</span>
                <div class="small muted">
                  <template v-if="cur.content?.store">{{ cur.content.store }} · </template>
                  <template v-if="cur.content?.phone">{{ cur.content.phone }} · </template>
                  <template v-if="cur.person">{{ t('cy.level.' + cur.person.level) }} · {{ t('cy.c_strikes') }} {{ cur.person.strikes }}</template>
                </div>
              </div>
              <router-link v-if="cur.customer_id" class="btn small" :to="{ path: '/admin/community/people', query: { id: cur.customer_id } }" data-testid="cyq-person">{{ t('cy.see_person') }}</router-link>
            </div>
            <p v-if="cur.content?.gone" class="muted">{{ t('cy.gone') }}</p>
            <template v-else-if="cur.content">
              <div v-if="cur.kind === 'comment' && cur.content.post_body" class="small muted under">{{ t('cy.under') }}{{ cur.content.post_body }}</div>
              <div v-else-if="cur.kind === 'news_comment' && cur.content.post_body" class="small muted under" data-testid="queue-news-title">{{ t('cy.under_news') }}{{ cur.content.post_body }}</div>
              <div v-if="cur.content.group_name" class="small muted under">{{ t('cy.in_group') }}<b>{{ cur.content.group_name }}</b>
                <span v-if="cur.content.own" class="tag" data-testid="cyq-own">{{ t('ad.ug.own_tag') }}</span>
                <!-- a group customers made opens on its own page: nothing said in it but what was reported (USER_GROUP_DESIGN ZQ26) -->
                <router-link v-if="cur.content.group_id && cur.content.own" class="btn link small" data-testid="cyq-own-group"
                  :to="{ path: '/admin/community/own-groups', query: { id: cur.content.group_id, seq: cur.content.seq || undefined } }">{{ t('cy.see_group') }}</router-link>
                <router-link v-else-if="cur.content.group_id" class="btn link small" :to="{ path: '/admin/community/groups', query: { id: cur.content.group_id } }" data-testid="cyq-group">{{ t('cy.see_group') }}</router-link></div>
              <div v-if="cur.content.dm" class="small muted under" data-testid="cyq-dm"><span class="tag">{{ t('cy.dm_tag') }}</span> {{ t('cy.dm_note') }}</div>
              <div class="body" data-testid="cyq-body">{{ cur.content.body }}</div>
              <div v-if="d.tr" class="tr"><b class="small">{{ t('cy.translated') }}</b><div>{{ d.tr }}</div></div>
              <div class="small muted meta">{{ t('cy.kind_' + cur.kind) }} · {{ has('cy.status.' + cur.content.status) ? t('cy.status.' + cur.content.status) : cur.content.status }} · {{ fmtDateTime(cur.content.at) }}
                <button v-if="cur.content.lang && !cur.content.lang.startsWith('zh') && !d.tr" type="button" class="btn link small" @click="translate">{{ t('cy.translate') }}</button></div>
              <div v-if="cur.content.media.length && !video" class="pics">
                <template v-for="m in cur.content.media" :key="m.url">
                  <!-- a reported voice message of a group customers made (docs/USER_GROUP_DESIGN.md §7.4) -->
                  <audio v-if="m.t === 'voice'" :src="m.url" controls preload="none" data-testid="cyq-voice"></audio>
                  <a v-else :href="m.url" target="_blank" rel="noopener">
                    <img v-if="m.t === 'image'" :src="m.url" alt="" /><video v-else :src="m.url" :poster="m.poster" controls preload="none"></video></a>
                </template>
              </div>
            </template>
            <div v-if="cur.content?.around?.length" class="around" data-testid="cyq-around">
              <b class="small">{{ t('cy.around') }}</b>
              <div v-for="a in cur.content.around" :key="a.seq" class="ar" :class="{ this: a.this, staff: a.staff, gone: a.status !== 'published' }">
                <span class="w">{{ a.who }}<template v-if="a.staff"> · {{ t('cy.store_author') }}</template></span>
                <span class="b">{{ a.kind === 'image' ? t('cy.pic') : a.body }}</span><small class="muted">{{ fmtDateTime(a.at) }}</small>
              </div>
            </div>
            <div v-if="cur.content?.link || cur.content?.flags?.length" class="finds">
              <div v-if="cur.content.flags?.length" data-testid="cyq-flags"><span class="tag warn">{{ t('cy.flags') }}</span> {{ cur.content.flags.map(f => t('hr.flag.' + f)).join('、') }}</div>
              <a v-if="cur.content.link" :href="cur.content.link" target="_blank" rel="noopener" class="small">{{ cur.kind === 'house_want' ? t('cy.open_want') : house ? t('cy.open_house') : market ? t('cy.open_listing') : cur.kind === 'news_comment' ? t('cy.open_news') : t('cy.open_job') }} ↗</a>
            </div>
            <div v-if="cur.content?.thread?.length" class="thread" data-testid="cyq-thread">
              <h3>{{ t(cur.content.dm ? 'cy.dm_thread' : 'cy.thread') }}</h3>
              <div v-for="m in cur.content.thread" :key="m.id" class="msg" :class="[m.sender, { hit: m.id === cur.target_id }]">
                <small class="muted">{{ cur.content.dm ? dmSide(m.sender) : t((house ? 'cy.side_h.' : market ? 'cy.side_m.' : 'cy.side.') + m.sender) }} · {{ fmtDateTime(m.at) }}<template v-if="m.id === cur.target_id"> · <b>{{ t('cy.reported_msg') }}</b></template></small>
                <div>{{ m.body || m.kind }}</div>
                <div v-if="m.risk?.length || m.removed" class="small"><span v-for="r in m.risk ?? []" :key="r" class="tag warn">{{ t('cy.risk.' + r) }}</span>
                  <span v-if="m.removed" class="tag bad">{{ t('cy.status.removed') }}</span></div>
              </div>
            </div>
            <div class="finds">
              <div v-if="cur.ai_verdict"><span class="tag" :class="cur.ai_verdict === 'violation' ? 'bad' : cur.ai_verdict === 'suspect' ? 'warn' : ''">{{ t('cy.ai.' + cur.ai_verdict) }}</span>
                <template v-if="cur.ai_rule"> {{ t('cy.ai_rule', { rule: cur.ai_rule }) }}</template> {{ cur.ai_reason }}</div>
              <div v-if="words.length"><span class="tag warn">{{ t('cy.hits') }}</span> {{ words.join('、') }}</div>
            </div>
          </div>

          <VideoFrames v-if="video" :video="video" :now="now" @go="playFrom" />

          <div v-if="cur.sources.includes('dupe') && cur.status === 'open'" class="card dupe" data-testid="cyq-dupe">
            <span>{{ t('cy.same_batch') }}</span>
            <button type="button" class="btn small" :disabled="busy" data-testid="cyq-clean-same" @click="cleanBatch">{{ t('cy.clean_same') }}</button>
          </div>
          <p v-if="cleaned >= 0" class="small" data-testid="cyq-cleaned">{{ t('cy.clean_same_done', { n: cleaned }) }}</p>
          <div v-if="cur.report_list.length" class="card" data-testid="cyq-reports">
            <h3>{{ t('cy.reports') }} {{ cur.report_list.length }} <small class="muted">{{ t('cy.score', { n: cur.reports, score: cur.report_score }) }}</small></h3>
            <div v-for="r in cur.report_list" :key="r.id" class="rep">
              <span>{{ t('cy.report_by', { by: r.by, w: r.weight }) }}</span><span class="tag">{{ has('fd.r.' + r.reason) ? t('fd.r.' + r.reason) : t('cy.rr.' + r.reason) }}</span><span class="muted small">{{ r.note }}</span>
            </div>
          </div>
          <div v-if="cur.actions.length" class="card">
            <h3>{{ t('cy.history') }}</h3>
            <div v-for="a in cur.actions" :key="a.id" class="small rep">
              <span>{{ fmtDateTime(a.at) }}</span><span class="tag">{{ t('cy.a.' + a.kind) }}</span><span>{{ a.rule ? t('cy.ai_rule', { rule: a.rule }) : t('cy.ai_why', { why: a.note ?? '' }) }}</span><span class="muted">{{ a.excerpt }}</span>
            </div>
          </div>
        </div>

        <form class="card cyq-side" data-testid="cyq-decide" @submit.prevent="go">
          <VideoWatch v-if="video" :video="video" :seek="seek" @now="at => { if (cur?.id === openId) now = at }" />
          <h3>{{ t('cy.decide') }}</h3>
          <template v-if="cur.status === 'open'">
            <label class="fld"><span class="small">{{ t('cy.rule') }}</span>
              <select v-model.number="d.rule" data-testid="cyq-rule"><option :value="0" disabled>—</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select></label>
            <div class="fld"><span class="small">{{ t('cy.this') }}</span>
              <label v-for="x in choices" :key="x" class="radio" :class="{ severe: x === 'severe' }">
                <input v-model="d.decision" type="radio" :value="x" :data-decision="x" /> {{ t('cy.d.' + x) }}</label>
              <p v-if="d.decision === 'severe'" class="small bad-text">{{ t('cy.severe_hint') }}</p>
            </div>
            <template v-if="video && down">
              <div class="fld"><label class="radio"><input v-model="d.copied" type="checkbox" data-testid="cyq-copied" /> {{ t('cy.copied') }}</label>
                <small class="muted" data-testid="cyq-copied-n">{{ video.stop_until ? t('cy.copied_stop', { day: fmtDateTime(video.stop_until) }) : video.copied ? t('cy.copied_n', { n: video.copied }) : t('cy.copied_first') }}</small></div>
              <div v-if="!d.copied" class="fld"><span class="small">{{ t('cy.at') }}</span>
                <span class="atr"><b v-if="d.at != null" data-testid="cyq-at">{{ clock(d.at) }}</b>
                  <button type="button" class="btn small" data-testid="cyq-at-now" @click="d.at = Math.round(now)">{{ t('cy.at_now', { at: clock(now) }) }}</button>
                  <button v-if="d.at != null" type="button" class="btn link small" @click="d.at = null">{{ t('cy.at_none') }}</button></span></div>
            </template>
            <div v-if="customer && d.decision === 'remove'" class="fld"><span class="small">{{ house ? t('cy.mute_house') : market ? t('cy.mute_market') : t('cy.mute') }}</span>
              <div class="seg">
                <button v-for="n in MUTE_DAYS" :key="n" type="button" :class="{ on: d.mute === n }" :data-mute="n" @click="d.mute = n">{{ t('cy.mute_' + n) }}</button>
              </div>
            </div>
            <div v-if="!customer && cur.kind === 'post' && d.decision !== 'keep'" class="fld"><span class="small">{{ t('cy.pause') }}</span>
              <div class="seg">
                <button v-for="n in PAUSE_DAYS" :key="n" type="button" :class="{ on: d.pause === n }" :data-pause="n" @click="d.pause = n">{{ t('cy.pause_' + n) }}</button>
              </div>
            </div>
            <label class="fld"><span class="small">{{ t('cy.note') }}</span><input v-model="d.note" maxlength="500" data-testid="cyq-note" /></label>
            <div class="notice small"><b>{{ t('cy.notice') }}</b><div>{{ notice }}</div></div>
            <div class="row between foot">
              <button type="button" class="btn" @click="next(cur.id)">{{ t('cy.skip') }}</button>
              <button class="btn primary" :disabled="!canDo" data-testid="cyq-go">{{ t('cy.do') }}</button>
            </div>
          </template>
          <p v-else class="small" data-testid="cyq-decided">{{ t('cy.decided', { who: cur.closed_by || '—', d: t('cy.d.' + cur.decision), rule: cur.rule }) }}<template v-if="cur.note"> · {{ cur.note }}</template></p>
        </form>
      </template>
    </div>
  </div>
</template>

<style scoped>
.cyq { display: grid; gap: 12px; }
.cyq-bar { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
.chips { display: inline-flex; gap: 6px; }
.cyq-bar select { width: auto; max-width: 100%; padding: 6px 8px; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; flex-wrap: wrap; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 5px 12px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.cyq-cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.cyq-list { padding: 0; overflow: hidden; display: grid; }
.none { padding: 24px; text-align: center; }
.it { display: grid; gap: 4px; text-align: start; border: 0; border-bottom: 1px solid var(--line); background: #fff; padding: 10px 12px; cursor: pointer; font: inherit; }
.it.on { background: #fff4ef; box-shadow: inset 3px 0 0 var(--brand); }
.tv { display: flex; gap: 10px; align-items: center; min-width: 0; }
.tv .th { position: relative; flex: none; width: 84px; height: 54px; border-radius: 6px; overflow: hidden; background: #2b1d16; }
.tv .th img { width: 100%; height: 100%; object-fit: cover; }
.tv .th b { position: absolute; inset-inline-end: 3px; bottom: 3px; font-size: 11px; color: #fff; background: rgba(0, 0, 0, .65); border-radius: 3px; padding: 0 4px; }
.tv .t2 { min-width: 0; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.lk { display: flex; gap: 6px; margin-inline-start: auto; } .lk input { font: inherit; font-size: 13px; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; min-width: 200px; }
.atr { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; } .atr b { color: var(--bad); font-variant-numeric: tabular-nums; }
.it .tx { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.row.between { display: flex; justify-content: space-between; gap: 8px; align-items: center; }
.cyq-main { display: grid; gap: 12px; min-width: 0; }
.who { display: flex; gap: 10px; align-items: center; }
.grow { flex: 1; min-width: 0; }
.av { width: 40px; height: 40px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; flex: none; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av i { font-style: normal; }
.under { margin-top: 10px; padding: 6px 10px; background: #f6f2ec; border-radius: 6px; }
.body { margin-top: 10px; padding: 10px 12px; background: #fbf5ec; border-radius: 8px; font-size: 15px; white-space: pre-wrap; overflow-wrap: anywhere; }
.tr { margin-top: 8px; padding: 8px 12px; border: 1px dashed var(--line); border-radius: 8px; white-space: pre-wrap; }
.meta { margin-top: 6px; }
.pics { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.pics img, .pics video { width: 120px; height: 120px; object-fit: cover; border-radius: 6px; background: #000; }
.around { margin-top: 10px; display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.ar { display: grid; grid-template-columns: 110px minmax(0, 1fr) auto; gap: 8px; font-size: 13px; padding: 3px 4px; border-radius: 6px; }
.ar .w { color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .ar .b { overflow-wrap: anywhere; }
.ar.this { background: #fff1c8; font-weight: 600; } .ar.staff .w { color: #2f7a2a; } .ar.gone .b { text-decoration: line-through; color: var(--muted); }
.finds { display: grid; gap: 6px; margin-top: 10px; font-size: 13.5px; }
h3 { margin: 0 0 8px; font-size: 15px; }
.rep { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; padding: 6px 0; border-top: 1px solid var(--line); }
.cyq-side { display: grid; gap: 12px; }
.fld { display: grid; gap: 6px; }
.fld select, .fld input { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.radio { display: flex; gap: 8px; align-items: center; }
.radio.severe { color: var(--bad); }
.dupe { display: flex; align-items: center; justify-content: space-between; gap: 10px; background: #fdf0d5; }
.bad-text { color: var(--bad); margin: 0; }
.notice { background: #f6f2ec; border-radius: 8px; padding: 8px 10px; display: grid; gap: 4px; }
.foot { margin-top: 4px; }
.thread { margin-top: 12px; display: grid; gap: 6px; max-height: 420px; overflow: auto; }
.msg { padding: 6px 10px; border-radius: 8px; background: #f6f2ec; max-width: 85%; white-space: pre-wrap; overflow-wrap: anywhere; }
.msg.other { justify-self: end; background: #eef4ff; }
.msg.system { justify-self: center; background: none; color: var(--muted); font-size: 12.5px; }
.msg.hit { outline: 2px solid var(--bad); }
@media (min-width: 1100px) {
  .cyq-cols { grid-template-columns: 300px minmax(0, 1fr) 320px; }
  .cyq-list { max-height: calc(100vh - 180px); overflow: auto; align-content: start; }
  .cyq-side { position: sticky; top: 12px; max-height: calc(100vh - 24px); overflow: auto; }
  .cyq-cols:has(.vw) { grid-template-columns: 280px minmax(0, 1fr) 380px; }
}
</style>
