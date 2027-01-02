<script setup lang="ts">
// One 求租求购, /homes/wanted/<码> (docs/HOMES_DESIGN.md FY41–FY45): what is
// looked for, where, up to how much, and a line. Anyone else answers with one
// of their homes listed now (我有合适的房): the home's conversation with the
// one who looks starts with it. Its owner sees how many answered, the homes
// that fit (?fit=1 from the notice), and the buttons: 找到了, 续期 in its last
// three days (?renew=1), 修改, 删除.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { favHouse, houseDay, myHouses, type HouseCard, type MyHouse } from '../../homes'
import {
  WANT_REPORTS, answerWant, daysAgo, houseWant, moreError, reportWant, wantBudget, wantFit, wantPhase, wantShape, type HouseWant,
} from '../../homesMore'
import { copyText } from '../../voids'
import PlazaPage from '../plaza/PlazaPage.vue'
import HomeCard from './HomeCard.vue'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const w = ref<HouseWant | null>(null), error = ref(''), note = ref(''), busy = ref(false)
const fit = ref<HouseCard[] | null>(null)
const picking = ref(false), homes = ref<MyHouse[] | null>(null), pickCode = ref(''), body = ref('')
const reporting = ref(false), rp = ref({ reason: '', note: '' }), reported = ref(false), menu = ref(false)
const renewing = route.query.renew === '1'

async function load() {
  try {
    w.value = await houseWant(props.code); error.value = ''
    if (w.value.mine && w.value.phase === 'open' && w.value.status === 'published') wantFit(props.code).then(l => { fit.value = l }).catch(() => { fit.value = [] })
  } catch (e) { error.value = moreError(e) }
}
onMounted(async () => {
  if (route.query.fit === '1' || renewing) await loadCustomer()
  await load()
})
const say = (s: string) => { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 3500) }
const ended = computed(() => !!w.value && w.value.phase !== 'open')
const canRenew = computed(() => {
  const x = w.value
  return !!x && x.status !== 'removed' && x.phase !== 'found' && new Date(x.expires_at).getTime() - Date.now() < 3 * 86400000
})
async function signedIn() {
  if (customer.verified || await loadCustomer()) return true
  void router.push(loginRoute(route.fullPath))
  return false
}
// 我有合适的房 (FY43): one of my homes out now, of its deal
const fitting = computed(() => (homes.value ?? []).filter(h => h.status === 'published' && (h.phase === 'open' || h.phase === 'talking') && h.deal === w.value?.deal))
async function openAnswer() {
  if (!(await signedIn())) return
  picking.value = true
  try { homes.value = await myHouses('live'); pickCode.value = fitting.value[0]?.code ?? '' } catch (e) { say(moreError(e)); picking.value = false }
}
async function send() {
  if (!pickCode.value || busy.value) return
  busy.value = true
  try {
    const r = await answerWant(props.code, pickCode.value, body.value.trim() || t('fy.w.default_body'))
    void router.push(`/me/deals/${r.id}`)
  } catch (e) { say(moreError(e)) } finally { busy.value = false }
}
async function phase(to: 'found' | 'renew' | 'delete') {
  if (to === 'found' && !confirm(t('fy.w.found_confirm'))) return
  if (to === 'delete' && !confirm(t('fy.w.del_confirm'))) return
  busy.value = true
  try {
    await wantPhase(props.code, to)
    if (to === 'delete') { void router.replace('/me/homes?tab=wants'); return }
    await load(); say(t('fy.wf.saved'))
  } catch (e) { say(moreError(e)) } finally { busy.value = false }
}
async function fav(h: HouseCard, on: boolean) {
  h.fav = on
  try { await favHouse(h.code, on) } catch (e) { h.fav = !on; say(moreError(e)) }
}
async function openReport() { menu.value = false; if (await signedIn()) reporting.value = true }
async function sendReport() {
  if (!rp.value.reason) return
  try { await reportWant(props.code, rp.value.reason, rp.value.note.trim()); reported.value = true; reporting.value = false; say(t('fy.rp.done')) } catch (e) { say(moreError(e)) }
}
async function share() { menu.value = false; await copyText(location.origin + '/homes/wanted/' + props.code); say(t('fy.copied')) }
</script>

<template>
  <PlazaPage channel="homes" :title="t('fy.w.page')" back="/homes/wanted" narrow backed>
    <template #right>
      <button v-if="w" type="button" class="btn link small wp-menu-b" :aria-label="t('fy.menu')" data-testid="want-menu" @click="menu = !menu">⋯</button>
    </template>
    <div v-if="error" class="banner bad" data-testid="want-error">{{ error }}</div>
    <div v-else-if="!w" class="muted">{{ t('loading') }}</div>
    <article v-else class="wp" data-testid="want-page" :data-code="w.code" :data-phase="w.phase" :data-status="w.status">
      <div v-if="ended" class="banner wp-ended" data-testid="want-ended">{{ t('fy.w.ph.' + w.phase) }}</div>
      <div v-if="w.mine" class="card wp-mine" :class="{ hot: renewing }" data-testid="want-mine">
        <div class="st"><b>{{ w.status === 'published' || !w.status ? t('fy.w.ph.' + w.phase) : t('fy.w.st.' + w.status) }}</b>
          <span class="muted">{{ t('fy.w.expires', { d: houseDay(w.expires_at) }) }}</span>
          <span v-if="w.answers" data-testid="want-answers">{{ t('fy.w.answers', { n: w.answers }) }} · <router-link to="/messages">{{ t('fy.w.chats') }} ›</router-link></span></div>
        <div class="ops">
          <router-link v-if="w.phase === 'open'" :to="`/homes/wanted/${w.code}/edit`" class="btn small" data-testid="want-edit">{{ t('fy.w.edit') }}</router-link>
          <button v-if="w.phase === 'open'" type="button" class="btn small" :disabled="busy" data-testid="want-found" @click="phase('found')">{{ t('fy.w.found') }}</button>
          <button v-if="canRenew" type="button" class="btn small primary" :disabled="busy" data-testid="want-renew" @click="phase('renew')">{{ t('fy.w.renew') }}</button>
          <button type="button" class="btn small link bad" :disabled="busy" data-testid="want-delete" @click="phase('delete')">{{ t('fy.w.delete') }}</button>
        </div>
      </div>

      <section class="card wp-head">
        <p class="top"><i class="dl" :class="w.deal">{{ t('fy.w.' + w.deal) }}</i><b data-testid="want-budget">{{ wantBudget(w) }}</b></p>
        <p class="pl">📍 {{ t('fy.w.places', { p: w.places.join('、') }) }}</p>
        <p v-if="w.kinds.length || wantShape(w)" class="sh">{{ wantShape(w) }}</p>
        <p v-if="w.note" class="nt" data-testid="want-note">“{{ w.note }}”</p>
        <p class="ft">{{ w.face.name }} · {{ daysAgo(w.created_at) }}<small v-if="!w.agents_ok" class="na">{{ t('fy.w.no_agents') }}</small></p>
      </section>

      <section v-if="!w.mine && !ended" class="card wp-answer" data-testid="want-answer-box">
        <small v-if="w.answered?.length" class="done" data-testid="want-answered">✓ {{ t('fy.w.answered') }}</small>
        <button v-if="!picking" type="button" class="btn primary block" data-testid="want-answer" data-help="homes-want-answer" @click="openAnswer">🏠 {{ t('fy.w.answer') }}</button>
        <template v-else>
          <b>{{ t('fy.w.pick_h') }}</b>
          <div v-if="!homes" class="muted">{{ t('loading') }}</div>
          <p v-else-if="!fitting.length" class="small muted" data-testid="want-pick-none">{{ t('fy.w.pick_none') }} <router-link to="/homes/new">{{ t('fy.new') }} ›</router-link></p>
          <template v-else>
            <label v-for="h in fitting" :key="h.code" class="pick" :class="{ on: pickCode === h.code }" data-testid="want-pick" :data-code="h.code">
              <input v-model="pickCode" type="radio" :value="h.code" />
              <span class="cv"><img v-if="h.cover" v-small="52" :src="h.cover.url" alt="" /></span><span class="grow"><b>{{ h.title }}</b></span>
            </label>
            <input v-model="body" maxlength="200" :placeholder="t('fy.w.body_ph')" data-testid="want-answer-body" />
            <button type="button" class="btn primary block" :disabled="!pickCode || busy" data-testid="want-answer-send" @click="send">{{ t('fy.w.send') }}</button>
          </template>
        </template>
        <small class="muted">{{ t('fy.w.no_phone') }}</small>
      </section>

      <section v-if="w.mine && fit" class="card" data-testid="want-fit">
        <h3>{{ t('fy.w.fit_h') }}</h3>
        <p v-if="!fit.length" class="small muted">{{ t('fy.w.fit_none') }}</p>
        <div class="fitl"><HomeCard v-for="h in fit" :key="h.code" :h="h" @fav="on => fav(h, on)" /></div>
      </section>
      <section class="card wp-safe"><h4>🛡 {{ t('fy.safety_h') }}</h4><p>{{ t('fy.safety') }}</p></section>
    </article>

    <div v-if="menu && w" class="sheet-mask" @click.self="menu = false">
      <div class="sheet wp-sheet" data-testid="want-menu-sheet">
        <button type="button" class="it" @click="share">{{ t('fy.share') }}</button>
        <button v-if="!w.mine && !reported" type="button" class="it" data-testid="want-report" @click="openReport">{{ t('fy.w.report') }}</button>
        <button type="button" class="it muted" @click="menu = false">{{ t('close') }}</button>
      </div>
    </div>
    <div v-if="reporting" class="sheet-mask" @click.self="reporting = false">
      <form class="sheet" data-testid="want-report-sheet" @submit.prevent="sendReport">
        <div class="sheet-head"><b>{{ t('fy.w.report') }}</b></div>
        <div class="sheet-body rps">
          <label v-for="r in WANT_REPORTS" :key="r" class="rp"><input v-model="rp.reason" type="radio" :value="r" :data-reason="r" /> {{ t('fy.wr.' + r) }}</label>
          <textarea v-model="rp.note" rows="2" maxlength="300" :placeholder="t('fy.rp.note')"></textarea>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!rp.reason" data-testid="want-report-send">{{ t('fy.rp.go') }}</button></div>
      </form>
    </div>
    <div v-if="note" class="wp-note" role="status" data-testid="want-note-toast">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.wp { display: grid; gap: 12px; }
.wp-ended { background: #f3ebe0; color: #6b5444; font-weight: 600; }
.wp-mine { display: grid; gap: 8px; border: 1.5px dashed #e3c9a3; }
.wp-mine.hot { box-shadow: 0 0 0 2px var(--red); }
.wp-mine .st { display: flex; flex-wrap: wrap; gap: 8px; align-items: baseline; font-size: 14px; }
.wp-mine .st b { color: #23784b; }
.wp-mine a { color: var(--red); }
.ops { display: flex; flex-wrap: wrap; gap: 8px; }
.bad { color: var(--red); }
.wp-head p { margin: 0 0 6px; }
.top { display: flex; align-items: center; gap: 8px; }
.top b { font-size: 21px; color: var(--red); }
.dl { font-style: normal; font-size: 12px; color: #fff; border-radius: 4px; padding: 0 6px; background: #2f7d5a; }
.dl.sale { background: #a5532a; }
.pl, .sh { font-size: 14.5px; color: #5b4636; }
.nt { font-size: 15px; line-height: 1.7; color: #3e2e22; }
.ft { font-size: 13px; color: var(--muted); display: flex; gap: 8px; align-items: center; }
.na { border: 1px solid #e3c9a3; border-radius: 4px; padding: 0 5px; color: #8a5a24; }
.wp-answer { display: grid; gap: 8px; }
.done { color: #23784b; }
.pick { display: flex; gap: 10px; align-items: center; border: 1px solid var(--line); border-radius: 10px; padding: 6px 8px; cursor: pointer; }
.pick.on { border-color: var(--red); background: #fbeee9; }
.pick input { accent-color: var(--red); }
.cv { flex: none; width: 52px; height: 40px; border-radius: 6px; overflow: hidden; background: #efe6d8; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.grow { flex: 1; min-width: 0; }
.grow b { font-size: 14px; font-weight: 600; }
.wp-answer input[type=text], .wp-answer > input { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; }
.fitl { display: grid; gap: 12px; }
.card h3 { margin: 0 0 8px; font-size: 16px; }
.wp-safe { background: #fff8e6; }
.wp-safe h4 { margin: 0 0 6px; font-size: 15px; }
.wp-safe p { margin: 0; font-size: 13px; line-height: 1.7; color: #8a5a24; }
.wp-menu-b { font-size: 22px; line-height: 1; color: inherit; }
.wp-sheet { display: grid; padding: 8px 0; }
.wp-sheet .it { border: 0; background: none; padding: 14px 18px; font: inherit; font-size: 15px; text-align: start; cursor: pointer; }
.rps { display: grid; gap: 8px; }
.rp { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.rps textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: none; }
.wp-note { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
