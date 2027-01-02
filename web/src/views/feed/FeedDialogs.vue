<script setup lang="ts">
// The sheets over the pages of posts (docs/FEED_PLAZA_DESIGN.md §6.2, §8):
// writing a comment (with the gate the first time and the reminder before
// something unkind), reporting, a picture or a video full screen, a note.
import { computed, nextTick, onActivated, onDeactivated, reactive, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { pick, t } from '../../i18n'
import { blockPerson, plazaError, reportPerson } from '../../plaza'
import { addComment, COMMENT_MAX, joinCommunity, myCommunity, MEDIA_REASONS, PERSON_REASON, postDetail, report, REPORT_REASONS } from '../../posts'
import type { Talk } from '../../video/danmaku'
import { clock } from '../../video/plan'
import { named, sent, talkOf } from '../../video/talk'
import VideoPlayer from '../../video/VideoPlayer.vue'
import { blocked, fresh, fx, gateOr, note } from './feed'

// a list kept out of sight (App.vue) leaves the sheets to the page on the
// screen, or what is written over a video there would be sent twice
const here = ref(true)
onActivated(() => { here.value = true })
onDeactivated(() => { here.value = false })

// ---- a comment ----
const body = ref(''), error = ref(''), busy = ref(false)
const box = ref<HTMLTextAreaElement | null>(null)
const gate = reactive({ age: false, rules: false, nickname: '', age_min: 16, error: '' })
const kind = ref(false)
watch(() => fx.write, async w => {
  if (!here.value) return
  body.value = w?.text ?? ''; error.value = w?.error ? plazaError(w.error) : ''; only.value = false
  if (w) { await nextTick(); box.value?.focus() }
  // written over the video, where something was asked first: here it can be answered
  if (w?.asked && fx.write === w) void sendComment()
})
// under a post whose video was played: the second it will fly over it at, the
// one named in the words or the one the box was opened at; a press keeps it
// among the comments only (docs/VIDEO_DANMAKU_DESIGN.md DK16)
const only = ref(false)
const second = computed(() => {
  const w = fx.write
  return w && !w.reply && w.post.danmaku ? named(w.post, body.value) ?? w.at : undefined
})
const replyName = computed(() => {
  const r = fx.write?.reply
  return r ? (r.author.kind === 'brand' ? pick(r.author.name, r.author.name_en || r.author.name) : r.author.name) : ''
})

// Enter sends; Enter that only picks a word in an input method does not (F11a-3)
function enterSend(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  e.preventDefault()
  void sendComment()
}

async function sendComment(anyway = false) {
  const w = fx.write
  if (!w || busy.value || !body.value.trim()) return
  busy.value = true; error.value = ''
  try {
    const r = await addComment(w.post.id, body.value.trim(), w.reply?.id ?? 0, anyway, second.value !== undefined && only.value ? -1 : w.at)
    if (!w.reply && !only.value) sent(w.post, r.id)
    fx.write = null; kind.value = false
    if (r.status !== 'published') note(t('fd.sent_check'))
    await fresh(w.post)
  } catch (e) {
    if (gateOr(e, () => void sendComment())) return
    if (e instanceof ApiError && e.code === 'KINDNESS') { kind.value = true; return }
    error.value = plazaError(e)
  } finally { busy.value = false }
}

// the first time: what they said before, and the age the place asks (a country may ask more)
// The sheet shows at once: what is ticked or typed while that loads is kept
// (the age box only while the age asked stays the same).
watch(() => fx.gate, async g => {
  if (!g) return
  const guess = Math.max(g.age_min, 16)
  Object.assign(gate, { age: false, rules: false, nickname: '', age_min: guess, error: '' })
  const me = await myCommunity().catch(() => null)
  if (fx.gate !== g) return
  const need = Math.max(g.age_min, me?.age_min || 16)
  Object.assign(gate, { age: (gate.age && need === guess) || (!!me?.age_ok && (me?.age_said ?? 0) >= need),
    rules: gate.rules || !!me?.rules_ok, nickname: gate.nickname || (me?.nickname ?? ''), age_min: need })
})
async function join() {
  const g = fx.gate
  if (!g || !gate.age || !gate.rules) return
  try {
    await joinCommunity(gate.nickname.trim(), gate.age_min)
    fx.gate = null
    g.then()
  } catch (e) { gate.error = plazaError(e) }
}

// ---- a report ----
// of a person's page there is one more: following again and again to pester (docs/FOLLOW_DESIGN.md GS72)
const reasons = computed(() => fx.report?.media ? [...MEDIA_REASONS, ...REPORT_REASONS] : fx.report?.kind === 'person' ? [PERSON_REASON, ...REPORT_REASONS] : REPORT_REASONS)
const rep = reactive({ reason: '', note: '', block: false, busy: false, error: '' })
watch(() => fx.report, () => Object.assign(rep, { reason: '', note: '', block: false, busy: false, error: '' }))
async function sendReport() {
  const r = fx.report
  if (!r || !rep.reason || rep.busy) return
  rep.busy = true; rep.error = ''
  try {
    if (r.kind === 'person') await reportPerson(r.handle ?? '', rep.reason, rep.note.trim())
    else await report(r.kind, r.id, rep.reason, rep.note.trim())
  } catch (e) { rep.error = plazaError(e); rep.busy = false; return }
  // The report is in: the sheet closes now, so sending again cannot report twice
  // (F11a-14). "顺便拉黑 TA" (§8.5) goes after; if it fails, a note says so.
  const block = rep.block && r.handle ? r.handle : ''
  fx.report = null
  rep.busy = false
  if (!block) { note(t('fd.report_done')); return }
  try {
    await blockPerson(block, true)
    note(t('fd.report_done'))
    blocked(block)
  } catch (e) { note(t('fd.block_failed', { why: plazaError(e) })) }
}

// ---- full screen ----
const strip = ref<HTMLElement | null>(null)
const viewer = ref<HTMLElement | null>(null)
const at = ref(0)
// a list has a few comments of each post only: all of them, to fly over its
// video (docs/VIDEO_DANMAKU_DESIGN.md §4), are read with the post
const talk = ref<Talk[] | null>(null)
watch(() => fx.view, async v => {
  talk.value = null
  if (!v) return
  at.value = v.at
  if (v.post && v.media.some(m => m.t === 'video')) void postDetail(v.post).then(p => { if (fx.view === v) talk.value = talkOf(p) }, () => null)
  await nextTick()
  // Esc and the arrow keys work at once, without a click first (F11a-13)
  viewer.value?.focus({ preventScroll: true })
  const el = strip.value
  if (el) el.scrollLeft = el.clientWidth * v.at * (document.dir === 'rtl' ? -1 : 1)
})
function scrolled() {
  const el = strip.value
  if (el && el.clientWidth) at.value = Math.round(Math.abs(el.scrollLeft) / el.clientWidth)
}
function step(d: number) {
  const el = strip.value, n = fx.view?.media.length ?? 0
  if (!el || !n) return
  const to = Math.min(n - 1, Math.max(0, at.value + d))
  el.scrollTo({ left: el.clientWidth * to * (document.dir === 'rtl' ? -1 : 1), behavior: 'smooth' })
}
function keys(e: KeyboardEvent) {
  if (e.key === 'Escape') fx.view = null
  if (e.key === 'ArrowRight') step(1)
  if (e.key === 'ArrowLeft') step(-1)
}
</script>

<template>
  <template v-if="here">
  <!-- writing a comment -->
  <div v-if="fx.write" class="sheet-mask fdlg" @click.self="fx.write = null">
    <form class="sheet" data-testid="comment-sheet" @submit.prevent="sendComment()">
      <div class="sheet-body">
        <textarea ref="box" v-model="body" rows="3" :maxlength="COMMENT_MAX" data-testid="comment-box"
          :placeholder="fx.write.reply ? t('fd.reply_ph', { name: replyName }) : t('fd.comment_ph')"
          @keydown.enter.exact="enterSend"></textarea>
        <div v-if="error" class="banner bad small" data-testid="comment-error">{{ error }}</div>
        <div class="row">
          <button v-if="second !== undefined" type="button" class="fly" :class="{ only }" :aria-pressed="!only" data-testid="comment-fly" @click="only = !only; box?.focus()">
            <template v-if="only">{{ t('vdo.d.only') }}</template><template v-else>{{ t('vdo.d.at', { at: clock(second) }) }}<i aria-hidden="true">✕</i></template></button>
          <span class="small muted cnt">{{ body.length }} / {{ COMMENT_MAX }}</span>
          <button class="btn primary small" :disabled="busy || !body.trim()" data-testid="comment-send">{{ t('fd.send') }}</button>
        </div>
      </div>
    </form>
  </div>

  <!-- the first time: old enough, the rules, a nickname (§8.1) -->
  <div v-if="fx.gate" class="sheet-mask fdlg" @click.self="fx.gate = null">
    <form class="sheet" data-testid="community-gate" @submit.prevent="join">
      <div class="sheet-head"><b>{{ t('fd.gate_title') }}</b></div>
      <div class="sheet-body">
        <h4>{{ t('fd.rules_title') }}</h4>
        <ol class="rules"><li v-for="n in 6" :key="n">{{ t('fd.rule_' + n) }}</li></ol>
        <p class="small muted">{{ t('fd.rules_note') }}</p>
        <label class="chk"><input v-model="gate.age" type="checkbox" data-testid="gate-age" /> {{ t('fd.gate_age', { n: gate.age_min }) }}</label>
        <label class="chk"><input v-model="gate.rules" type="checkbox" data-testid="gate-rules" /> {{ t('fd.gate_rules') }}</label>
        <label class="field"><span class="small">{{ t('fd.gate_name') }}</span>
          <input v-model="gate.nickname" maxlength="20" :placeholder="t('fd.gate_name_ph')" data-testid="gate-name" /></label>
        <div v-if="gate.error" class="banner bad small">{{ gate.error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!gate.age || !gate.rules" data-testid="gate-ok">{{ t('fd.gate_ok') }}</button></div>
    </form>
  </div>

  <!-- before something unkind goes out (§8.4) -->
  <div v-if="kind" class="sheet-mask fdlg" @click.self="kind = false">
    <div class="sheet" data-testid="kindness">
      <div class="sheet-head"><b>{{ t('fd.kind_title') }}</b></div>
      <div class="sheet-body"><p>{{ t('fd.kind_body') }}</p></div>
      <div class="sheet-foot row">
        <button type="button" class="btn" data-testid="kind-send" :disabled="busy" @click="sendComment(true)">{{ t('fd.kind_send') }}</button>
        <button type="button" class="btn primary" data-testid="kind-edit" @click="kind = false">{{ t('fd.kind_edit') }}</button>
      </div>
    </div>
  </div>

  <!-- reporting (§8.5) -->
  <div v-if="fx.report" class="sheet-mask fdlg" @click.self="fx.report = null">
    <form class="sheet" data-testid="report-sheet" @submit.prevent="sendReport">
      <div class="sheet-head"><b>{{ t('fd.report_title') }}</b></div>
      <div class="sheet-body">
        <div class="reasons">
          <label v-for="r in reasons" :key="r" :class="{ on: rep.reason === r }"><input v-model="rep.reason" type="radio" :value="r" :data-reason="r" /> {{ t('fd.r.' + r) }}</label>
        </div>
        <textarea v-model="rep.note" rows="2" maxlength="300" :placeholder="t('fd.report_note')" data-testid="report-note"></textarea>
        <label v-if="fx.report.handle" class="chk"><input v-model="rep.block" type="checkbox" data-testid="report-block" /> {{ t('pz.report_block') }}</label>
        <div v-if="rep.error" class="banner bad small">{{ rep.error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="!rep.reason || rep.busy" data-testid="report-send">{{ t('fd.report_send') }}</button></div>
    </form>
  </div>

  <!-- a picture or the video, full screen -->
  <div v-if="fx.view" ref="viewer" class="fd-view" data-testid="media-view" tabindex="0" @keydown="keys">
    <button type="button" class="x" :aria-label="t('fd.close')" data-testid="media-close" @click="fx.view = null">✕</button>
    <div ref="strip" class="strip" @scroll.passive="scrolled">
      <div v-for="(m, i) in fx.view.media" :key="i" class="slide" @click.self="fx.view = null">
        <VideoPlayer v-if="m.t === 'video'" class="vid" :m="m" :autoplay="i === fx.view.at" :talk="talk" />
        <img v-else :src="m.url" alt="" />
      </div>
    </div>
    <template v-if="fx.view.media.length > 1">
      <button type="button" class="nav prev" aria-label="‹" @click="step(-1)">‹</button>
      <button type="button" class="nav next" aria-label="›" @click="step(1)">›</button>
      <span class="count">{{ at + 1 }} / {{ fx.view.media.length }}</span>
    </template>
  </div>

  <div v-if="fx.note" class="fd-note" role="status" data-testid="feed-note">{{ fx.note }}</div>
  </template>
</template>

<style scoped>
.fdlg { z-index: 80; }
.fdlg textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.fdlg .row { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-top: 8px; }
/* when it flies over the video */
.fly { border: 0; border-radius: 999px; background: #fdf1d3; color: #8a5a12; font: inherit; font-size: 13px; padding: 5px 12px; cursor: pointer; text-align: start; }
.fly i { font-style: normal; opacity: .55; margin-inline-start: 8px; } .fly.only { background: #f1ebe2; color: var(--muted); }
.fly + .cnt { margin-inline-start: auto; }
.fdlg .sheet-foot.row { justify-content: flex-end; margin-top: 0; }
.fdlg .banner { margin-top: 8px; }
.rules { margin: 6px 0 8px; padding-inline-start: 20px; font-size: 14px; line-height: 1.6; }
h4 { margin: 0; font-size: 15px; }
.chk { display: flex; gap: 8px; align-items: center; margin: 8px 0; font-size: 14px; }
.field { display: grid; gap: 4px; margin-top: 8px; }
.field input { font: inherit; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; }
.reasons { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-bottom: 10px; }
.reasons label { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; font-size: 14px; }
.reasons label.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); }
.fd-view { position: fixed; inset: 0; z-index: 90; background: #000; outline: none; }
.strip { display: flex; width: 100%; height: 100%; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; }
.strip::-webkit-scrollbar { display: none; }
.slide { flex: 0 0 100%; height: 100%; display: grid; place-items: center; scroll-snap-align: center; }
.slide img { max-width: 100%; max-height: 100%; object-fit: contain; }
.x { position: absolute; top: calc(10px + env(safe-area-inset-top)); inset-inline-end: 12px; z-index: 2; width: 40px; height: 40px; border-radius: 50%; border: 0; background: rgba(255, 255, 255, .15); color: #fff; font-size: 18px; cursor: pointer; }
.nav { position: absolute; top: 50%; z-index: 2; width: 44px; height: 64px; margin-top: -32px; border: 0; background: rgba(255, 255, 255, .12); color: #fff; font-size: 30px; cursor: pointer; display: none; }
.prev { inset-inline-start: 8px; }
.next { inset-inline-end: 8px; }
.count { position: absolute; bottom: calc(16px + env(safe-area-inset-bottom)); left: 50%; transform: translateX(-50%); color: #fff; font-size: 13px; }
.fd-note { position: fixed; left: 50%; bottom: calc(96px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; text-align: center; }
@media (hover: hover) { .nav { display: block; } }
</style>
