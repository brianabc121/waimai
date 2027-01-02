<script setup lang="ts">
// "社区记录" (docs/FEED_PLAZA_DESIGN.md §11.4, §11.5): what the platform did
// about what this customer wrote, and one appeal for each, in time. On top,
// the heat of their posts in the plaza, and with hot posts read in cities
// further away, the tier of each, which cities read it and why one stays at
// home; what the platform decided about a post's reach is in the record with
// its reason, to appeal (docs/PLAZA_HEAT_DESIGN.md §8). 热度 2.0
// (docs/PLAZA_RECO_DESIGN.md §11, RC34, RC73): what each heat is made of, what
// the next tier still asks for, and how the post does against posts of its
// kind, in three words and no number.
import { nextTick, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { appealMine, communityError, HEAT_ACTIONS, heatParts, myActions, myHeat, reachWords, seenWords, STOPS, type ModAction, type MyHeat, type MyHeatPost } from '../../posts'
import { clock } from '../../video/plan'
import MeIntro from './MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'

const route = useRoute()
const lit = Number(route.query.action) || 0
const list = ref<ModAction[]>([])
const busy = ref(true), error = ref('')
const draft = reactive<Record<number, string>>({})
const open = ref(0)
const heat = ref<MyHeat | null>(null)

async function load() {
  busy.value = true
  try { list.value = (await myActions()).actions } catch (e) { error.value = communityError(e) }
  busy.value = false
}
// the heat is an extra: the record shows without it
onMounted(async () => { try { heat.value = await myHeat() } catch { heat.value = null } })
onMounted(async () => {
  await load()
  if (lit) { await nextTick(); document.querySelector(`[data-action="${lit}"]`)?.scrollIntoView({ block: 'center' }) }
})

// "点开 120 · 认真看 80 · 点赞 40"
const madeOf = (p: MyHeatPost) => heatParts(p.lines).map(l => `${t('fd.ht.k.' + l.kind)} ${l.people}`).join(' · ')
const day = (s?: string) => s ? new Date(s).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const canAppeal = (a: ModAction) => !a.appeal && !!a.appeal_until && new Date(a.appeal_until).getTime() > Date.now()
async function send(a: ModAction) {
  const text = (draft[a.id] ?? '').trim()
  if (!text) return
  try {
    await appealMine(a.id, text)
    open.value = 0
    await load()
  } catch (e) { error.value = communityError(e) }
}
</script>

<template>
  <PlazaPage channel="feed" :title="t('fd.me_title')" back="/me" :open="false" list tab="me">
    <MeIntro :title="t('mi.community')" :sub="t('mi.community_sub')" icon="M8.5 4h7v3h-7zM8.5 5.5H5.5v15h13v-15h-3M8.5 11.5h7M8.5 15h4.5" />
    <div v-if="error" class="banner bad" data-testid="community-error">{{ error }}</div>
    <div v-if="heat" class="card heat" data-testid="my-heat">
      <b>🔥 {{ t('fd.ht.title') }}</b>
      <p class="small muted">{{ t('fd.ht.sub', { days: heat.days }) }} {{ t('fd.ht.far_sub') }}</p>
      <p v-if="!heat.far_ok" class="small off" data-testid="my-heat-off">{{ t('fd.ht.off_hint') }} <router-link to="/me/privacy">{{ t('fd.ht.off_go') }}</router-link></p>
      <p v-if="!heat.posts.length" class="small muted" data-testid="my-heat-none">{{ t('fd.ht.none') }}</p>
      <router-link v-for="p in heat.posts" :key="p.id" :to="'/p/' + p.id" class="hp" data-testid="my-heat-post" :data-id="p.id" :data-heat="p.heat">
        <img v-small="80" v-if="p.thumb" :src="p.thumb" alt="" />
        <span class="tx"><span class="bd">{{ p.body }}</span><small class="muted">{{ day(p.at) }} · {{ t('fd.ht.nums', { likes: p.likes, comments: p.comments }) }}</small>
          <small class="rc" :class="{ far: (p.city_n ?? 0) > 0 || p.all || p.world }" data-testid="my-heat-reach" :data-tier="p.tier ?? 0" :data-cities="p.city_n ?? 0">{{ reachWords(p).where }}</small>
          <small v-if="reachWords(p).note" class="rn" :class="{ stay: !!p.stay || !!p.back }" data-testid="my-heat-note" :data-stay="p.stay || undefined" :data-back="p.back ? '1' : undefined">{{ reachWords(p).note }}</small>
          <small v-if="seenWords(p, heat).trial" class="tr" data-testid="my-heat-trial" :data-seen="p.seen ?? 0">{{ seenWords(p, heat).trial }}</small>
          <small v-if="seenWords(p, heat).seen" class="sn muted" data-testid="my-heat-seen" :data-seen="p.seen ?? 0" :data-far="p.seen_far ?? 0" :data-cities="p.seen_city_n ?? 0">{{ seenWords(p, heat).seen }}</small>
          <small v-if="p.vs || p.people" class="vs" :class="p.vs" data-testid="my-heat-vs" :data-vs="p.vs || undefined"><template v-if="p.vs">{{ t('fd.ht.vs.' + p.vs) }}</template><template v-if="p.vs && p.people"> · </template><template v-if="p.people">{{ t('fd.ht.people', { n: p.people }) }}</template></small>
          <small v-if="madeOf(p)" class="mo muted" data-testid="my-heat-lines">{{ madeOf(p) }}</small></span>
        <b class="n">{{ t('fd.ht.heat', { n: p.heat }) }}</b>
      </router-link>
    </div>
    <p v-if="!busy && !list.length" class="muted none" data-testid="community-none">{{ t('fd.me_none') }}</p>
    <div class="own-list">
    <div v-for="a in list" :key="a.id" class="card act" :class="{ lit: lit === a.id }" data-testid="community-action" :data-action="a.id">
      <div class="row between">
        <b>{{ t('fd.a.' + a.kind) }}<template v-if="STOPS.includes(a.kind)"> · {{ a.forever ? t('fd.a_forever') : t('fd.a_until', { day: day(a.until) }) }}</template>
          <template v-if="a.kind === 'follow_stop'"> · {{ t('fd.a_until', { day: day(a.until) }) }}</template>
          <template v-if="a.kind === 'fans_fake'"> · {{ t('fd.a_fans', { n: a.removed }) }}</template>
          <template v-if="a.kind === 'cleanup'"> · {{ t('fd.a_removed', { n: a.removed }) }}</template></b>
        <time class="small muted">{{ day(a.at) }}</time>
      </div>
      <p v-if="a.excerpt" class="ex">“{{ a.excerpt }}”</p>
      <!-- what the platform decided about a post's reach breaks no rule: it says why in its own words -->
      <!-- followers found made up break no rule either: why, and how long the account is not suggested -->
      <div v-if="a.kind === 'fans_fake'" class="small muted" data-testid="action-why">{{ t('fd.a_fans_why') }}<template v-if="a.days"> · {{ t('fd.a_fans_days', { days: a.days }) }}</template><template v-if="a.lifted"> · {{ t('fd.lifted') }}</template></div>
      <div v-else-if="HEAT_ACTIONS.includes(a.kind)" class="small muted" data-testid="action-why">{{ t('fd.a_why', { why: a.note ?? '' }) }}<template v-if="a.lifted"> · {{ t('fd.lifted') }}</template></div>
      <div v-else class="small muted">{{ t('fd.a_rule', { rule: a.rule }) }}<template v-if="a.copied"> · {{ t('fd.a_copied') }}</template><template v-if="a.at_secs != null"> · {{ t('fd.a_at', { at: clock(a.at_secs) }) }}</template><template v-if="a.auto"> · {{ t('fd.a_auto') }}</template><template v-if="a.lifted"> · {{ t('fd.lifted') }}</template></div>
      <div v-if="a.appeal" class="ap" :data-appeal="a.appeal">
        <span class="tag" :class="a.appeal === 'overturned' ? 'ok' : a.appeal === 'open' ? 'info' : ''">{{ t('fd.ap.' + a.appeal) }}</span>
        <span v-if="a.appeal_note" class="small">{{ a.appeal_note }}</span>
      </div>
      <template v-else-if="canAppeal(a)">
        <div v-if="open === a.id" class="form">
          <textarea v-model="draft[a.id]" rows="3" maxlength="500" :placeholder="t('fd.appeal_ph')" data-testid="appeal-text"></textarea>
          <button class="btn primary small" :disabled="!(draft[a.id] ?? '').trim()" data-testid="appeal-send" @click="send(a)">{{ t('fd.appeal_send') }}</button>
        </div>
        <div v-else class="row between">
          <span class="small muted">{{ t('fd.appeal_by', { day: day(a.appeal_until) }) }}</span>
          <button class="btn small" data-testid="appeal-open" @click="open = a.id">{{ t('fd.appeal') }}</button>
        </div>
      </template>
    </div>
    </div>
  </PlazaPage>
</template>

<style scoped>
.none { text-align: center; padding: 30px 0; }
.heat { display: grid; gap: 6px; }
.heat p { margin: 0; }
.hp { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-top: 1px solid var(--line); color: inherit; text-decoration: none; min-width: 0; }
.hp img { width: 40px; height: 40px; border-radius: 8px; object-fit: cover; flex: none; }
.hp .tx { flex: 1; min-width: 0; display: grid; gap: 2px; }
.hp .bd { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; }
.hp .rc { color: #6f5a4b; }
.hp .rc.far { color: #b3401f; font-weight: 600; }
.hp .rn { color: var(--muted); }
.hp .rn.stay { color: #b7791f; }
.hp .tr { color: #8a5a00; }
.hp .sn { overflow-wrap: anywhere; }
.hp .vs { color: #6f5a4b; }
.hp .vs.more { color: #2f7d4f; }
.hp .mo { overflow-wrap: anywhere; }
.hp { align-items: flex-start; }
.heat .off { color: #b7791f; }
.heat .off a { color: var(--red); font-weight: 600; }
.hp .n { color: #c0561b; white-space: nowrap; font-variant-numeric: tabular-nums; font-size: 14px; }
.act { display: grid; gap: 6px; }
.act.lit { outline: 2px solid var(--gold, #d4a24c); }
.ex { margin: 0; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; }
.ap { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.form { display: grid; gap: 8px; }
.form textarea { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: vertical; }
.form .btn { justify-self: end; }
</style>
