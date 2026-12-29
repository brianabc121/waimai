<script setup lang="ts">
// "查一查" (docs/PLAZA_RECO_DESIGN.md §12.5, 效果图 09). A reader: what is
// kept of their liking (tags and keywords, the two ledgers and "now", how
// strong each counts), whom they are close to, their own settings, their
// last "不感兴趣", and the first page "推荐" would give them now with why
// each post is there. A post: what it is tagged as and who said so, how far
// it may travel, how long it stays useful, its first readers, who met it by
// distance and what they made of it, whom "推荐" showed it to; and the
// platform's hand on those (tags, how far, how long, kept out of "推荐").
// Looking at a reader is written to the admin log by the server.
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError } from '../../../api'
import { countryName } from '../../../coupons'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { ago, fmtDateTime } from '../util'
import { adminPlazas, type AdminPlaza } from './community'
import { recoTags, type RecoTag } from './reco'
import { recoPost, recoReader, recoReaders, saveRecoPost, type RecoPost, type RecoPostIn, type RecoReader, type RecoReaderHit } from './recoRules'
import RecoTryList from './RecoTryList.vue'

const route = useRoute()
const sub = ref<'reader' | 'post'>(route.query.post ? 'post' : 'reader')
const error = ref(''), busy = ref(false)
const cities = ref<AdminPlaza[]>([]), tags = ref<RecoTag[]>([])
const num = (v: number) => v.toFixed(2)

// ---- a reader ----
const q = ref(''), hits = ref<RecoReaderHit[] | null>(null)
const reader = ref<RecoReader | null>(null), plaza = ref(0)
async function find() {
  error.value = ''
  try { hits.value = q.value.trim() ? await recoReaders(q.value) : null } catch (e) { error.value = communityError(e) }
}
let seq = 0
async function openReader(id: number, city = 0) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const got = await recoReader(id, city)
    if (n !== seq) return
    reader.value = got; hits.value = null
    plaza.value = got.plaza_id
  } catch (e) {
    // the page is still of the city read before: the box says so again (review bea0966 F30b-12)
    if (n === seq) { error.value = communityError(e); plaza.value = reader.value?.plaza_id ?? 0 }
  } finally { if (n === seq) busy.value = false }
}
// another city's "推荐" read as them
function pickCity() { if (reader.value && plaza.value !== reader.value.plaza_id) void openReader(reader.value.id, plaza.value) }

// ---- a post ----
const postNo = ref(''), post = ref<RecoPost | null>(null), saved = ref(false)
async function openPost(id = Number(postNo.value)) {
  if (!Number.isInteger(id) || id <= 0) return
  busy.value = true; error.value = ''; saved.value = false; edit.what = ''
  try { post.value = await recoPost(id); postNo.value = String(id) }
  catch (e) { post.value = null; error.value = e instanceof ApiError && e.status === 404 ? t('cy.rl.gone') : communityError(e) } finally { busy.value = false }
}
// what is being changed: its tags (picked in order), how far, how long
const edit = reactive({ what: '' as '' | 'tags' | 'travel' | 'life', tags: [] as number[], travel: 'local', life: 'normal' })
function start(what: 'tags' | 'travel' | 'life') {
  if (!post.value) return
  edit.what = what; saved.value = false
  // one switched off since is not among those that can be pressed: it stayed
  // picked, took one of the three places and had the saving refused (review bea0966 F30b-2)
  edit.tags = post.value.tags.map(x => x.id).filter(id => tags.value.some(x => x.id === id))
  edit.travel = post.value.travel === 'local_only' ? 'local' : post.value.travel
  edit.life = post.value.life
}
function toggleTag(id: number) {
  const i = edit.tags.indexOf(id)
  if (i >= 0) edit.tags.splice(i, 1)
  else if (edit.tags.length < 3) edit.tags.push(id)
}
// why a post is not in the plaza, in words
const stateText = (s: string) => t(s === 'out' ? 'cy.rl.p.st_out' : s === 'published' ? 'cy.rl.p.st_part' : 'cy.status.' + s)
async function change(q: RecoPostIn) {
  if (!post.value || busy.value) return
  busy.value = true; error.value = ''; saved.value = false
  try {
    post.value = await saveRecoPost(post.value.id, q)
    edit.what = ''; saved.value = true
  } catch (e) { error.value = e instanceof ApiError && e.code === 'AUTHOR_KEEPS_NEAR' ? t('cy.rl.e_author') : communityError(e) } finally { busy.value = false }
}

onMounted(async () => {
  try {
    const [ps, ts] = await Promise.all([adminPlazas(), recoTags()])
    cities.value = ps.plazas.filter(p => p.shown).sort((a, b) => b.posts_30d - a.posts_30d || a.id - b.id)
    tags.value = ts.tags.filter(x => !x.off)
  } catch (e) { error.value = communityError(e) }
  // ?post= and ?reader= open one straight away
  if (route.query.post) void openPost(Number(route.query.post))
  else if (route.query.reader) void openReader(Number(route.query.reader))
})
watch(sub, () => { error.value = '' })
</script>

<template>
  <div class="rlk" data-testid="reco-look">
    <div class="row subs">
      <div class="seg light">
        <button type="button" :class="{ on: sub === 'reader' }" data-testid="rl-sub-reader" @click="sub = 'reader'">{{ t('cy.rl.sub_reader') }}</button>
        <button type="button" :class="{ on: sub === 'post' }" data-testid="rl-sub-post" @click="sub = 'post'">{{ t('cy.rl.sub_post') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="rl-error">{{ error }}</div>

    <!-- 查一个读者 -->
    <template v-if="sub === 'reader'">
      <p class="muted small intro">{{ t('cy.rl.reader_intro') }}</p>
      <div class="card">
        <form class="find" @submit.prevent="find"><input v-model="q" type="search" :placeholder="t('cy.ry.find')" data-testid="rl-q" />
          <button type="submit" class="btn small" data-testid="rl-find">{{ t('cy.ry.find_go') }}</button></form>
        <p v-if="hits && !hits.length" class="muted small" data-testid="rl-find-none">{{ t('cy.ry.find_none') }}</p>
        <div v-else-if="hits" class="chips">
          <button v-for="h in hits" :key="h.id" type="button" class="chip" data-testid="rl-hit" :data-id="h.id" @click="openReader(h.id)">#{{ h.id }} {{ h.nickname || h.handle }} <span v-if="h.ops" class="tag ops" data-testid="rl-hit-ops">{{ t('cy.ops') }}</span> <small class="muted">{{ h.phone }}</small></button>
        </div>
      </div>
      <template v-if="reader">
        <div class="card" data-testid="rl-reader" :data-id="reader.id" :data-on="reader.on ? 1 : 0">
          <h3>#{{ reader.id }} {{ reader.nickname || reader.handle || '—' }} <span v-if="reader.ops" class="tag ops" data-testid="rl-ops">{{ t('cy.ops') }}</span> <small class="muted">{{ reader.phone }}<template v-if="reader.handle"> · @{{ reader.handle }}</template></small></h3>
          <div class="row wrap marks" data-testid="rl-settings">
            <span class="tag" :class="reader.on ? 'ok' : 'warn'">{{ t(reader.on ? 'cy.rl.on' : 'cy.rl.off') }}</span>
            <span class="tag">{{ t(reader.orders ? 'cy.rl.orders_on' : 'cy.rl.orders_off') }}</span>
            <span class="tag" data-testid="rl-mix" :data-mix="reader.mix">{{ t('cy.rl.mix.' + reader.mix) }}</span>
            <span v-if="reader.form" class="tag">{{ t('cy.rl.form.' + reader.form) }}</span>
            <span class="small muted">{{ reader.asked_at ? t('cy.rl.asked', { t: ago(reader.asked_at) }) : t('cy.rl.not_asked') }}<template v-if="reader.reset_at"> · {{ t('cy.rl.reset', { t: ago(reader.reset_at) }) }}</template></span>
          </div>
        </div>
        <div class="cols">
          <div class="card">
            <h3>{{ t('cy.rl.tags') }}</h3>
            <p v-if="!reader.tags.length && !reader.words.length" class="muted small" data-testid="rl-no-taste">{{ t('cy.rl.none_taste') }}</p>
            <table v-if="reader.tags.length" class="tbl" data-testid="rl-tags">
              <thead><tr><th>{{ t('cy.rl.h_name') }}</th><th class="num">{{ t('cy.rl.h_strength') }}</th><th class="num">{{ t('cy.rl.h_long') }}</th><th class="num">{{ t('cy.rl.h_recent') }}</th><th class="num">{{ t('cy.rl.h_now') }}</th></tr></thead>
              <tbody>
                <tr v-for="x in reader.tags" :key="x.id" data-testid="rl-tag" :data-id="x.id" :data-strength="x.strength" :data-long="x.long" :data-muted="x.muted || undefined">
                  <td>{{ x.name }} <span v-if="x.picked" class="tag">{{ t('cy.rl.picked') }}</span><span v-if="x.muted" class="tag warn">{{ t('cy.rl.muted') }}</span><span v-if="x.rest" class="tag">{{ t('cy.rl.rest') }}</span></td>
                  <td class="num"><i class="bar" :style="{ width: Math.round(x.strength * 48) + 'px' }"></i>{{ num(x.strength) }}</td>
                  <td class="num">{{ num(x.long) }}</td><td class="num">{{ num(x.recent) }}</td><td class="num">{{ num(x.now) }}</td>
                </tr>
              </tbody>
            </table>
            <template v-if="reader.words.length">
              <h4>{{ t('cy.rl.words', { n: reader.words.length }) }}</h4>
              <table class="tbl" data-testid="rl-words">
                <tbody>
                  <tr v-for="x in reader.words" :key="x.id" data-testid="rl-word" :data-strength="x.strength">
                    <td>{{ x.name }}</td><td class="num">{{ num(x.strength) }}</td><td class="num">{{ num(x.long) }}</td><td class="num">{{ num(x.recent) }}</td><td class="num">{{ num(x.now) }}</td>
                  </tr>
                </tbody>
              </table>
            </template>
          </div>
          <div class="card">
            <h3>{{ t('cy.rl.close') }}</h3>
            <p v-if="!reader.close.length" class="muted small">{{ t('cy.rl.close_none') }}</p>
            <div v-for="w in reader.close" :key="w.kind + w.id" class="line" data-testid="rl-close" :data-who="w.kind + w.id"><span>{{ w.name }} <small class="muted">{{ t('cy.rl.kind.' + w.kind) }}</small></span><b>{{ num(w.w) }}</b></div>
            <template v-if="reader.quiet.length">
              <h4>{{ t('cy.rl.quiet') }}</h4>
              <div v-for="w in reader.quiet" :key="'q' + w.kind + w.id" class="line" data-testid="rl-quiet"><span>{{ w.name }} <small class="muted">{{ t('cy.rl.kind.' + w.kind) }}</small></span></div>
            </template>
            <template v-if="reader.no.length">
              <h4>{{ t('cy.rl.no') }}</h4>
              <div v-for="n in reader.no" :key="n.post_id" class="line" data-testid="rl-no" :data-post="n.post_id" :data-kind="n.kind">
                <span>#{{ n.post_id }} {{ n.body || '—' }} <small class="muted">{{ t('cy.rl.no.' + n.kind, { tag: n.tag ?? '' }) }} · {{ ago(n.at) }}</small></span></div>
            </template>
          </div>
        </div>
        <div class="card" data-testid="rl-page">
          <div class="row wrap between">
            <h3>{{ reader.city ? t('cy.rl.page', { city: reader.city }) : t('cy.rl.page_none') }}</h3>
            <select v-model.number="plaza" data-testid="rl-city" :aria-label="t('cy.ry.city')" @change="pickCity">
              <option v-if="!reader.plaza_id" :value="0">—</option>
              <option v-for="c in cities" :key="c.id" :value="c.id">{{ c.name }} · {{ countryName(c.country) }}</option>
            </select>
          </div>
          <RecoTryList v-if="reader.page" :page="reader.page" name="reader" />
        </div>
      </template>
    </template>

    <!-- 查一条动态 -->
    <template v-if="sub === 'post'">
      <p class="muted small intro">{{ t('cy.rl.post_intro') }}</p>
      <div class="card">
        <form class="find" @submit.prevent="openPost()"><input v-model="postNo" type="search" inputmode="numeric" :placeholder="t('cy.rl.post_ph')" data-testid="rl-post-no" />
          <button type="submit" class="btn small" :disabled="busy" data-testid="rl-post-go">{{ t('cy.rl.post_go') }}</button></form>
      </div>
      <template v-if="post">
        <div class="card" data-testid="rl-post" :data-id="post.id" :data-off="post.off ? 1 : 0" :data-travel="post.travel" :data-life="post.life">
          <div class="row wrap between">
            <h3>#{{ post.id }} {{ post.body || '—' }}</h3>
            <span v-if="saved" class="small ok" data-testid="rl-saved">✓ {{ t('cy.rl.saved') }}</span>
          </div>
          <p class="small muted meta">{{ post.author }}<template v-if="post.city"> · {{ post.city }}</template> · {{ fmtDateTime(post.at) }} ·
            <span :class="post.in ? 'ok' : 'warn'">{{ post.in ? t('cy.rl.p.in') : t('cy.rl.p.out', { s: stateText(post.status) }) }}</span></p>
          <div class="row wrap off" :class="{ is: post.off }">
            <span class="small" data-testid="rl-off-note">{{ t(post.off ? 'cy.rl.off_on' : 'cy.rl.off_off') }}</span>
            <button type="button" class="btn small" :disabled="busy" data-testid="rl-off" @click="change({ off: !post.off })">{{ t(post.off ? 'cy.rl.off_undo' : 'cy.rl.off_do') }}</button>
          </div>
        </div>
        <div class="cols">
          <div class="card">
            <h3>{{ t('cy.rl.p.about') }}</h3>
            <div class="kv" data-testid="rl-p-tags" :data-by="post.tags_by">
              <span class="k">{{ t('cy.rl.p.tags') }}<small class="muted">{{ t('cy.rl.by.' + post.tags_by) }}</small></span>
              <span class="v">
                <template v-if="edit.what !== 'tags'">
                  <span v-if="!post.tags.length" class="muted">{{ t('cy.rl.none_tags') }}</span>
                  <span v-for="x in post.tags" :key="x.id" class="tag" data-testid="rl-p-tag" :data-id="x.id" :data-w="x.w">{{ x.name }} {{ Math.round(x.w * 100) }}%</span>
                </template>
                <template v-else>
                  <small class="muted">{{ t('cy.rl.pick3') }}</small>
                  <span class="chips"><button v-for="x in tags" :key="x.id" type="button" class="chip" :class="{ on: edit.tags.includes(x.id) }" data-testid="rl-e-tag" :data-code="x.code" @click="toggleTag(x.id)">
                    <template v-if="edit.tags.includes(x.id)">{{ edit.tags.indexOf(x.id) + 1 }} · </template>{{ x.names.zh }}</button></span>
                </template>
              </span>
              <span class="ops">
                <template v-if="edit.what !== 'tags'">
                  <button type="button" class="btn small" data-testid="rl-tags-edit" @click="start('tags')">{{ t('cy.rl.change') }}</button>
                  <button v-if="post.tags_by === 'admin'" type="button" class="btn small" :disabled="busy" data-testid="rl-tags-auto" @click="change({ tags_auto: true })">{{ t('cy.rl.auto') }}</button>
                </template>
                <template v-else>
                  <button type="button" class="btn small primary" :disabled="busy || !edit.tags.length" data-testid="rl-tags-save" @click="change({ tags: edit.tags })">{{ t('cy.rl.save') }}</button>
                  <button type="button" class="btn small" @click="edit.what = ''">{{ t('cy.rl.cancel') }}</button>
                </template>
              </span>
            </div>
            <div class="kv"><span class="k">{{ t('cy.rl.p.words') }}</span><span class="v" data-testid="rl-p-words">{{ post.words.join('、') || '—' }}</span><span></span></div>
            <div class="kv" data-testid="rl-p-travel" :data-by="post.travel_by">
              <span class="k">{{ t('cy.rl.p.travel') }}<small class="muted">{{ t('cy.rl.by.' + post.travel_by) }}</small></span>
              <span class="v">
                <template v-if="edit.what !== 'travel'">{{ t('cy.rl.tr.' + post.travel) }}</template>
                <select v-else v-model="edit.travel" data-testid="rl-e-travel"><option v-for="k in ['local', 'country', 'any']" :key="k" :value="k">{{ t('cy.rl.tr.' + k) }}</option></select>
              </span>
              <span class="ops">
                <template v-if="edit.what !== 'travel'">
                  <button v-if="post.travel_by !== 'author'" type="button" class="btn small" data-testid="rl-travel-edit" @click="start('travel')">{{ t('cy.rl.change') }}</button>
                  <button v-if="post.travel_by === 'admin'" type="button" class="btn small" :disabled="busy" data-testid="rl-travel-auto" @click="change({ travel_auto: true })">{{ t('cy.rl.auto') }}</button>
                </template>
                <template v-else>
                  <button type="button" class="btn small primary" :disabled="busy" data-testid="rl-travel-save" @click="change({ travel: edit.travel })">{{ t('cy.rl.save') }}</button>
                  <button type="button" class="btn small" @click="edit.what = ''">{{ t('cy.rl.cancel') }}</button>
                </template>
              </span>
            </div>
            <div class="kv" data-testid="rl-p-life" :data-by="post.life_by">
              <span class="k">{{ t('cy.rl.p.life') }}<small class="muted">{{ t('cy.rl.by.' + post.life_by) }}</small></span>
              <span class="v">
                <template v-if="edit.what !== 'life'">{{ t('cy.rt.life.' + post.life) }}</template>
                <select v-else v-model="edit.life" data-testid="rl-e-life"><option v-for="k in ['fast', 'normal', 'ever']" :key="k" :value="k">{{ t('cy.rt.life.' + k) }}</option></select>
              </span>
              <span class="ops">
                <template v-if="edit.what !== 'life'">
                  <button type="button" class="btn small" data-testid="rl-life-edit" @click="start('life')">{{ t('cy.rl.change') }}</button>
                  <button v-if="post.life_by === 'admin'" type="button" class="btn small" :disabled="busy" data-testid="rl-life-auto" @click="change({ life_auto: true })">{{ t('cy.rl.auto') }}</button>
                </template>
                <template v-else>
                  <button type="button" class="btn small primary" :disabled="busy" data-testid="rl-life-save" @click="change({ life: edit.life })">{{ t('cy.rl.save') }}</button>
                  <button type="button" class="btn small" @click="edit.what = ''">{{ t('cy.rl.cancel') }}</button>
                </template>
              </span>
            </div>
            <div class="kv"><span class="k">{{ t('cy.rl.p.score') }}<small class="muted">{{ t('cy.rl.by.' + post.score_by) }}</small></span><span class="v" data-testid="rl-p-score">{{ post.score }}</span><span></span></div>
            <div class="kv"><span class="k">{{ t('cy.rl.p.quality') }}</span><span class="v" data-testid="rl-p-quality">{{ num(post.quality) }}</span><span></span></div>
            <div class="kv"><span class="k">{{ t('cy.rl.trial') }}</span>
              <span class="v" data-testid="rl-p-trial" :data-on="post.trial ? 1 : 0">
                <template v-if="post.trial">{{ t('cy.rl.trial_on', { n: post.views, want: post.trial_views, t: fmtDateTime(post.trial_until ?? null) }) }}</template>
                <template v-else-if="post.trial_seen != null">{{ t('cy.rl.trial_done', { n: post.trial_seen, want: post.trial_views }) }}</template>
                <template v-else>{{ t('cy.rl.trial_none') }}</template>
              </span><span></span></div>
            <div class="kv"><span class="k">{{ t('cy.rl.heat') }}</span>
              <span class="v" data-testid="rl-p-heat">{{ t('cy.rl.heat_line', { heat: post.heat, tier: post.tier, q: num(post.q / 100), people: post.people }) }}
                <small class="muted">{{ t('cy.rl.heat_more') }}</small></span><span></span></div>
          </div>
          <div class="card">
            <h3>{{ t('cy.rl.rings') }}</h3>
            <table class="tbl" data-testid="rl-rings">
              <thead><tr><th></th><th class="num">{{ t('cy.rl.r_views') }}</th><th class="num">{{ t('cy.rl.r_q') }}</th></tr></thead>
              <tbody>
                <tr v-for="r in post.rings" :key="r.scope" data-testid="rl-ring" :data-scope="r.scope" :data-views="r.views" :data-q="r.q">
                  <td>{{ t('cy.rl.r.' + r.scope) }}</td><td class="num">{{ r.views }}</td><td class="num">{{ r.q < 0 ? '—' : num(r.q / 100) }}</td></tr>
              </tbody>
            </table>
            <h4>{{ t('cy.rl.fans') }}</h4>
            <p v-if="!post.readers" class="muted small" data-testid="rl-fans-none">{{ t('cy.rl.fans_none') }}</p>
            <template v-else>
              <p class="small" data-testid="rl-fans-n" :data-n="post.readers">{{ t('cy.rl.fans_n', { n: post.readers }) }}</p>
              <div v-for="x in post.fans" :key="x.tag" class="line" data-testid="rl-fan" :data-people="x.people"><span>{{ t('cy.rl.fan_tag', { tag: x.tag }) }}</span><b>{{ x.people }}</b></div>
              <div v-if="post.no_taste" class="line" data-testid="rl-fan-blank"><span>{{ t('cy.rl.fans_blank') }}</span><b>{{ post.no_taste }}</b></div>
            </template>
            <template v-if="Object.keys(post.via).length">
              <h4>{{ t('cy.rl.via') }}</h4>
              <div v-for="(n, k) in post.via" :key="k" class="line" data-testid="rl-via" :data-via="k"><span>{{ t('cy.ry.s.' + k) }}</span><b>{{ n }}</b></div>
            </template>
            <p class="small muted tail" data-testid="rl-p-tail">{{ t('cy.rl.no_count', { n: post.no_count }) }} · {{ t('cy.rl.alike', { n: post.alike }) }}</p>
          </div>
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.rlk { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; }
.row.wrap { flex-wrap: wrap; }
.row.between { justify-content: space-between; }
.intro { margin: 0; max-width: 980px; }
.ok { color: var(--ok); } .warn { color: var(--warn); }
h3 { margin: 0 0 10px; font-size: 15px; min-width: 0; overflow-wrap: anywhere; }
h3 small { font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
h4 { margin: 14px 0 4px; font-size: 13px; color: #5d4a3c; }
.find { display: flex; gap: 6px; }
.find input, select { font: inherit; padding: 6px 10px; border: 1px solid var(--line); border-radius: 8px; background: #fff; max-width: 100%; }
.find input { width: 260px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.chip { font: inherit; font-size: 13px; border: 1px solid var(--line); border-radius: 999px; padding: 4px 12px; background: #fff; cursor: pointer; }
.chip.on { background: #8c1c13; border-color: #8c1c13; color: #fff; }
.marks .tag { margin: 0; }
.cols { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap: 12px; align-items: start; }
@media (max-width: 1000px) { .cols { grid-template-columns: minmax(0, 1fr); } }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 6px 8px; border-bottom: 1px solid var(--line); vertical-align: middle; }
.tbl th { font-size: 12px; color: var(--muted); font-weight: 600; white-space: nowrap; }
.tbl .num { text-align: end; white-space: nowrap; }
.tbl .tag { margin-inline-start: 4px; }
.bar { display: inline-block; height: 8px; border-radius: 4px; background: #8c1c13; margin-inline-end: 6px; vertical-align: middle; }
.line { display: flex; justify-content: space-between; gap: 10px; padding: 6px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.line span { min-width: 0; overflow-wrap: anywhere; }
.line b { font-variant-numeric: tabular-nums; }
.meta { margin: -4px 0 8px; }
.off { background: #f6f4ee; border-radius: 8px; padding: 8px 10px; justify-content: space-between; }
.off.is { background: var(--warn-soft); }
.kv { display: grid; grid-template-columns: 120px minmax(0, 1fr) auto; gap: 10px; align-items: start; padding: 9px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.kv .k { font-weight: 600; display: grid; gap: 2px; }
.kv .k small { font-weight: 400; font-size: 12px; }
.kv .v { min-width: 0; overflow-wrap: anywhere; display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.kv .v small { flex-basis: 100%; font-size: 12px; }
.kv .v .tag { margin: 0; }
.kv .ops { display: flex; gap: 6px; }
.tail { margin: 10px 0 0; }
/* an account of the platform: the mark the people page gives it */
.tag.ops { background: #efe9fb; color: #5a3fa6; }
</style>
