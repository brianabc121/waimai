<script setup lang="ts">
// "用户处罚" (docs/FEED_PLAZA_DESIGN.md §11.4, mockup 10): find a customer
// who writes in the community, see what they wrote and what was decided,
// mute them, lift it, or take down everything of the last days at once.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDate, fmtDateTime } from '../util'
import { cleanup, houseOff, houseOn, marketOff, marketOn, MUTE_DAYS, mute, people, person, RULES, unmute, type CommunityPerson, type PeopleRow } from './community'
import { latest } from '../../../retry'
import { FOLLOW_STOP_DAYS, followGo, followStop, setUnsuggested } from './followAdmin'

const route = useRoute(), router = useRouter()
const q = ref(''), filter = ref('all')
const list = ref<PeopleRow[]>([]), error = ref(''), note = ref(''), busy = ref(false)
const id = computed(() => Number(route.query.id) || 0)
const cur = ref<CommunityPerson | null>(null)

let typing = 0
// the last search asked for is the one shown (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = (await people(q.value.trim(), filter.value)).people
    if (mine()) list.value = r
  } catch (e) { if (mine()) error.value = communityError(e) }
}
onUnmounted(() => clearTimeout(typing))
onMounted(load)
watch(filter, load)
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })
// another person opened meanwhile: what comes back for this one is dropped,
// so the panel is the person the buttons act on (review 5b80f72 F07b-5)
async function read() {
  const at = id.value
  cur.value = null
  if (!at) return
  try {
    const p = await person(at)
    if (id.value === at) cur.value = p
  } catch (e) { if (id.value === at) error.value = communityError(e) }
}
watch(id, read, { immediate: true })
const open = (r: PeopleRow) => router.replace({ query: { id: String(r.customer_id) } })

const m = reactive({ days: 7, rule: 0, note: '' })
const c = reactive({ days: 7, rule: 0, note: '' })
const mk = reactive({ days: 7, rule: 0, note: '' })
const hs = reactive({ days: 7, rule: 0, note: '' })
// another person: the notes and rules written for the one before go (review 5b80f72 F07b-13)
watch(id, () => { for (const x of [m, c, mk, hs]) Object.assign(x, { days: 7, rule: 0, note: '' }) })
const doMarketOff = () => run(async () => { await marketOff(id.value, mk.days, mk.rule, mk.note.trim()) })
const doMarketOn = () => { if (confirm(t('cy.market_on_confirm'))) void run(async () => { await marketOn(id.value) }) }
const doHouseOff = () => run(async () => { await houseOff(id.value, hs.days, hs.rule, hs.note.trim()) })
const doHouseOn = () => { if (confirm(t('cy.house_on_confirm'))) void run(async () => { await houseOn(id.value) }) }
async function run(f: () => Promise<string | void>) {
  busy.value = true; error.value = ''; note.value = ''
  try { const msg = await f(); if (msg) note.value = msg; await read(); await load() } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
const doMute = () => run(async () => { await mute(id.value, m.days, m.rule, m.note.trim()) })
const doUnmute = () => { if (confirm(t('cy.unmute_confirm'))) void run(async () => { await unmute(id.value) }) }
// following (docs/FOLLOW_DESIGN.md GS83, GS59): kept from following anyone new
// for 7 or 30 days, let again; kept out of "推荐关注" or back in
const fs = reactive({ days: 7 as number, note: '' })
watch(id, () => Object.assign(fs, { days: 7, note: '' }))
const doFollowStop = () => run(async () => { await followStop(id.value, fs.days, fs.note.trim()) })
const doFollowGo = () => { if (confirm(t('ad.fo.go_confirm'))) void run(async () => { await followGo(id.value) }) }
const doUnsuggest = (off: boolean) => run(async () => { if (cur.value) await setUnsuggested('person', cur.value.handle, off) })
const doCleanup = () => run(async () => t('cy.cleanup_done', { n: (await cleanup(id.value, c.days, c.rule, c.note.trim())).removed }))
const state = (r: { muted_until?: string; muted_forever?: boolean }) => r.muted_forever ? t('cy.muted_forever') : r.muted_until ? t('cy.muted_until', { day: fmtDateTime(r.muted_until) }) : t('cy.ok')
</script>

<template>
  <div class="page cyp" data-testid="community-people">
    <div class="bar">
      <input v-model="q" type="search" :placeholder="t('cy.search')" data-testid="cyp-search" />
      <select v-model="filter" data-testid="cyp-filter"><option v-for="f in ['all', 'muted', 'struck']" :key="f" :value="f">{{ t('cy.f.' + f) }}</option></select>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyp-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyp-note">{{ note }}</div>
    <div class="cols">
      <div class="card list">
        <table class="data">
          <thead><tr><th>{{ t('cy.c_name') }}</th><th class="num">{{ t('cy.c_strikes') }}</th><th class="num">{{ t('cy.c_writes') }}</th><th>{{ t('cy.c_state') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in list" :key="r.customer_id" :class="{ on: id === r.customer_id }" data-testid="cyp-row" :data-id="r.customer_id" style="cursor:pointer" @click="open(r)">
              <td><b>{{ r.nickname || '—' }}</b> <router-link v-if="r.ops" class="tag ops" data-testid="cy-ops-tag" :to="{ path: '/admin/community/cold-start', query: { tab: 'accounts' } }" @click.stop>{{ t('cy.ops') }}</router-link><div class="small muted">{{ r.handle }} · {{ r.phone }}</div></td>
              <td class="num">{{ r.strikes }}</td><td class="num">{{ r.writes }}</td>
              <td><span class="tag" :class="r.muted_forever || r.muted_until ? 'bad' : 'ok'">{{ state(r) }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="cur" class="detail" data-testid="cyp-person">
        <div class="card">
          <h3>{{ cur.nickname || '—' }} <span class="tag">{{ t('cy.level.' + cur.level) }}</span> <router-link v-if="cur.ops" class="tag ops" :to="{ path: '/admin/community/cold-start', query: { tab: 'accounts' } }">{{ t('cy.ops') }}</router-link>
            <span class="tag" :class="cur.muted_forever || cur.muted_until ? 'bad' : 'ok'" data-testid="cyp-state">{{ state(cur) }}</span></h3>
          <div class="small muted">{{ cur.handle }} · {{ cur.phone }} · {{ t('cy.joined', { day: fmtDate(cur.joined) }) }}</div>
          <div class="small">{{ t('cy.counts', { p: cur.posts, c: cur.comments, r: cur.reported, x: cur.reports }) }} · {{ t('cy.listings_n', { n: cur.listings }) }} · {{ t('cy.houses_n', { n: cur.houses ?? 0 }) }} · {{ t('cy.c_strikes') }} {{ cur.strikes }}</div>
          <div v-if="cur.market_off_forever || cur.market_off_until" class="small"><span class="tag bad" data-testid="cyp-market-state">{{ cur.market_off_forever ? t('cy.market_off_forever') : t('cy.market_off_until', { day: fmtDateTime(cur.market_off_until ?? null) }) }}</span></div>
          <div v-if="cur.house_off_forever || cur.house_off_until" class="small"><span class="tag bad" data-testid="cyp-house-state">{{ cur.house_off_forever ? t('cy.house_off_forever') : t('cy.house_off_until', { day: fmtDateTime(cur.house_off_until ?? null) }) }}</span></div>
          <div v-if="cur.follow_stop_until || cur.no_suggest" class="small states">
            <span v-if="cur.follow_stop_until" class="tag bad" data-testid="cyp-follow-state">{{ t('ad.fo.stop_until', { day: fmtDateTime(cur.follow_stop_until) }) }}</span>
            <span v-if="cur.no_suggest" class="tag" data-testid="cyp-unsug-state">{{ cur.no_suggest_until ? t('ad.fo.unsug_until', { day: fmtDateTime(cur.no_suggest_until) }) : t('ad.fo.unsug_forever') }}</span>
          </div>
        </div>
        <div class="card acts">
          <form class="act" @submit.prevent="doMute">
            <b>{{ t('cy.do_mute') }}</b>
            <select v-model.number="m.days" data-testid="cyp-mute-days"><option v-for="n in MUTE_DAYS.filter(x => x)" :key="n" :value="n">{{ t('cy.mute_' + n) }}</option></select>
            <select v-model.number="m.rule" required data-testid="cyp-mute-rule"><option :value="0" disabled>{{ t('cy.rule') }}</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
            <input v-model="m.note" maxlength="500" :placeholder="t('cy.note')" />
            <button class="btn primary small" :disabled="busy || !m.rule" data-testid="cyp-mute">{{ t('cy.do_mute') }}</button>
            <button v-if="cur.muted_until || cur.muted_forever" type="button" class="btn small" :disabled="busy" data-testid="cyp-unmute" @click="doUnmute">{{ t('cy.do_unmute') }}</button>
          </form>
          <form class="act" @submit.prevent="doMarketOff">
            <b>{{ t('cy.do_market_off') }}</b>
            <select v-model.number="mk.days" data-testid="cyp-market-days"><option v-for="n in MUTE_DAYS.filter(x => x)" :key="n" :value="n">{{ t('cy.mute_' + n) }}</option></select>
            <select v-model.number="mk.rule" required data-testid="cyp-market-rule"><option :value="0" disabled>{{ t('cy.rule') }}</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
            <input v-model="mk.note" maxlength="500" :placeholder="t('cy.note')" />
            <button class="btn primary small" :disabled="busy || !mk.rule" data-testid="cyp-market-off">{{ t('cy.do_market_off') }}</button>
            <button v-if="cur.market_off_until || cur.market_off_forever" type="button" class="btn small" :disabled="busy" data-testid="cyp-market-on" @click="doMarketOn">{{ t('cy.do_market_on') }}</button>
            <small class="muted">{{ t('cy.market_hint') }}</small>
          </form>
          <form class="act" @submit.prevent="doHouseOff">
            <b>{{ t('cy.do_house_off') }}</b>
            <select v-model.number="hs.days" data-testid="cyp-house-days"><option v-for="n in MUTE_DAYS.filter(x => x)" :key="n" :value="n">{{ t('cy.mute_' + n) }}</option></select>
            <select v-model.number="hs.rule" required data-testid="cyp-house-rule"><option :value="0" disabled>{{ t('cy.rule') }}</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
            <input v-model="hs.note" maxlength="500" :placeholder="t('cy.note')" />
            <button class="btn primary small" :disabled="busy || !hs.rule" data-testid="cyp-house-off">{{ t('cy.do_house_off') }}</button>
            <button v-if="cur.house_off_until || cur.house_off_forever" type="button" class="btn small" :disabled="busy" data-testid="cyp-house-on" @click="doHouseOn">{{ t('cy.do_house_on') }}</button>
            <small class="muted">{{ t('cy.house_hint') }}</small>
          </form>
          <form class="act" @submit.prevent="doFollowStop">
            <b>{{ t('ad.fo.stop') }}</b>
            <select v-model.number="fs.days" data-testid="cyp-follow-days"><option v-for="n in FOLLOW_STOP_DAYS" :key="n" :value="n">{{ t('ad.fo.stop_days', { n }) }}</option></select>
            <input v-model="fs.note" maxlength="500" :placeholder="t('cy.note')" />
            <button class="btn primary small" :disabled="busy" data-testid="cyp-follow-stop">{{ t('ad.fo.stop') }}</button>
            <button v-if="cur.follow_stop_until" type="button" class="btn small" :disabled="busy" data-testid="cyp-follow-go" @click="doFollowGo">{{ t('ad.fo.go') }}</button>
            <button v-if="!cur.no_suggest" type="button" class="btn small" :disabled="busy || !cur.handle" data-testid="cyp-unsug" @click="doUnsuggest(true)">{{ t('ad.fo.unsug') }}</button>
            <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyp-unsug-back" @click="doUnsuggest(false)">{{ t('ad.fo.unsug_back') }}</button>
            <small class="muted">{{ t('ad.fo.stop_hint') }}</small>
          </form>
          <form class="act" @submit.prevent="doCleanup">
            <b>{{ t('cy.do_cleanup') }}</b>
            <span>{{ t('cy.cleanup_days') }}</span>
            <select v-model.number="c.days" data-testid="cyp-clean-days"><option v-for="n in [1, 7, 30]" :key="n" :value="n">{{ t('cy.days_n', { n }) }}</option></select>
            <select v-model.number="c.rule" required data-testid="cyp-clean-rule"><option :value="0" disabled>{{ t('cy.rule') }}</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
            <input v-model="c.note" maxlength="500" :placeholder="t('cy.note')" />
            <button class="btn small danger" :disabled="busy || !c.rule" data-testid="cyp-cleanup">{{ t('cy.do_cleanup') }}</button>
            <small class="muted">{{ t('cy.cleanup_hint') }}</small>
          </form>
        </div>
        <div class="card">
          <h3>{{ t('cy.history') }}</h3>
          <div v-if="!cur.actions.length" class="small muted">—</div>
          <div v-for="a in cur.actions" :key="a.id" class="line small">
            <span>{{ fmtDateTime(a.at) }}</span><span class="tag">{{ t('cy.a.' + a.kind) }}</span><span>{{ a.rule ? t('cy.ai_rule', { rule: a.rule }) : t('cy.ai_why', { why: a.note ?? '' }) }}</span>
            <span v-if="a.appeal" class="tag">{{ t('fd.ap.' + a.appeal) }}</span><span class="muted">{{ a.excerpt }}</span>
          </div>
        </div>
        <div class="card">
          <h3>{{ t('cy.recent') }}</h3>
          <div v-for="r in cur.recent" :key="r.kind + r.id" class="line small">
            <span>{{ fmtDateTime(r.at) }}</span><span class="tag">{{ t('cy.kind_' + r.kind) }}</span><span class="tag">{{ t('cy.status.' + r.status) }}</span><span>{{ r.body }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.tag.ops { background: #efe9fb; color: #5a3fa6; text-decoration: none; }
.cyp { display: grid; gap: 12px; }
.bar { display: flex; gap: 8px; flex-wrap: wrap; }
.bar input { flex: 1; min-width: 200px; }
.bar select { width: auto; }
.cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.list { padding: 0; overflow: auto; }
tr.on > td { background: #fff4ef; }
.detail { display: grid; gap: 12px; min-width: 0; }
h3 { margin: 0 0 6px; font-size: 16px; display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.acts { display: grid; gap: 12px; }
.act { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.act select { width: auto; }
.act select, .act input { font: inherit; font-size: 13px; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; }
.act input { flex: 1; min-width: 140px; }
.act small { flex-basis: 100%; }
.states { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
.line { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; padding: 6px 0; border-top: 1px solid var(--line); overflow-wrap: anywhere; }
@media (min-width: 1100px) { .cols { grid-template-columns: 420px minmax(0, 1fr); } }
</style>
