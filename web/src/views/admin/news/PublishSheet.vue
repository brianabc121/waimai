<script setup lang="ts">
// The publishing panel (docs/NEWS_DESK_DESIGN.md §9): before a story goes
// out, one look at where it goes, when, how much it weighs, whether it is
// pushed (ticked to say so), its comments, what the checks still want (a
// row goes back there) and how it looks — then the one button, which says
// what it does. The same panel sends a story for review, approves one,
// updates one that is out and moves a scheduled time. 更新 asks first
// whether a fact changed (§11.1): then a correction is written, and a story
// that is reviewed goes to review again, staying out as it was meanwhile.
import { computed, onMounted, onUnmounted, reactive } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import NewsPreviews from './NewsPreviews.vue'
import { WEIGHTS, type NewsDeskArticle, type NewsIn, type NewsSection } from './newsAdmin'
import { daysOf, type CheckRow } from './paperText'

type SheetMode = 'publish' | 'submit' | 'approve' | 'update' | 'reschedule'
const props = defineProps<{
  mode: SheetMode; f: NewsIn; a: NewsDeskArticle | null; section?: NewsSection; place: string; bad: CheckRow[]; left: number
  busy: boolean; error: string
  // 更新: whether a fact changed (null: not said yet); review: the story is one that is reviewed
  upd?: { fact: boolean | null }; review?: boolean
}>()
// go: what was chosen here, when and how heavy; the page sends it on. Kept
// here until then: written into the form at once, it was dropped when the
// one choosing was a reviewer whose page only reads (review d70f746 F24-1)
const emit = defineEmits<{ close: []; go: [{ publish_at: string | null; weight: string }]; jump: [string] }>()

function local(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso), p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const s = reactive({ when: props.f.publish_at || props.mode === 'reschedule' ? 'later' : 'now', at: local(props.f.publish_at), weight: props.f.weight, pushOk: false })
// a published story's change goes out when it is approved: no time to pick
const timed = computed(() => props.mode !== 'update' && !(props.mode === 'approve' && props.a?.status === 'published'))
const past = computed(() => s.when === 'later' && !!s.at && new Date(s.at).getTime() < Date.now())
const label = computed(() => {
  switch (props.mode) {
    case 'publish': return s.when === 'later' ? t('ad.nw.d.p.go.schedule') : t('ad.nw.d.p.go.publish', { place: props.place })
    case 'submit': return t('ad.nw.d.p.go.submit')
    case 'approve': return t('ad.nw.d.p.go.approve')
    case 'update': return props.upd?.fact && props.review ? t('ad.nw.d.p.go.submit') : t('ad.nw.d.p.go.update')
    default: return t('ad.nw.d.p.go.reschedule')
  }
})
const blocked = computed(() => props.busy || props.left > 0 || (props.f.push && !s.pushOk && props.mode !== 'update' && props.mode !== 'reschedule')
  || (timed.value && s.when === 'later' && (!s.at || past.value))
  || (props.mode === 'update' && (props.upd?.fact == null || props.upd.fact && !props.f.correction?.trim())))
function go() {
  if (blocked.value) return
  emit('go', { publish_at: timed.value && s.when === 'later' && s.at ? new Date(s.at).toISOString() : null, weight: s.weight })
}
const days = computed(() => daysOf(props.f.comment_days))
const cmode = computed(() => props.f.comment_mode || props.section?.comment_mode || 'open')
function onKey(e: KeyboardEvent) { if (e.key === 'Escape') emit('close') }
onMounted(() => document.addEventListener('keydown', onKey))
onUnmounted(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="psheet-mask" @click.self="emit('close')">
    <aside class="psheet" role="dialog" :aria-label="t('ad.nw.d.p.' + mode)" data-testid="nf-sheet" :data-mode="mode">
      <header><b>{{ t('ad.nw.d.p.' + mode) }}</b><button type="button" class="x" :aria-label="t('ad.nw.d.close')" @click="emit('close')">×</button></header>
      <div class="body">
        <section>
          <h4>{{ t('ad.nw.d.p.where') }}</h4>
          <p>{{ t('ad.nw.d.p.where_line', { place, section: section?.name ?? '—' }) }}<template v-if="f.pinned_until"> · {{ t('ad.nw.d.p.pinned', { at: fmtDateTime(f.pinned_until) }) }}</template></p>
          <button type="button" class="btn link sm" @click="emit('jump', 'set:where')">{{ t('ad.nw.d.p.where_change') }}</button>
        </section>
        <section v-if="timed">
          <h4>{{ t('ad.nw.d.p.when') }}</h4>
          <div v-if="mode !== 'reschedule'" class="seg light">
            <button type="button" :class="{ on: s.when === 'now' }" data-when="now" @click="s.when = 'now'">{{ t('ad.nw.d.p.now') }}</button>
            <button type="button" :class="{ on: s.when === 'later' }" data-when="later" @click="s.when = 'later'">{{ t('ad.nw.d.p.later') }}</button>
          </div>
          <input v-if="s.when === 'later'" v-model="s.at" type="datetime-local" data-testid="nf-publish-at" />
          <small v-if="past" class="badc">{{ t('ad.nw.d.p.time_past') }}</small>
          <small v-else-if="mode === 'submit' && s.when === 'now'" class="muted">{{ t('ad.nw.d.p.after_review') }}</small>
        </section>
        <section v-if="mode === 'publish' || mode === 'submit' || mode === 'approve' && timed">
          <h4>{{ t('ad.nw.d.p.weight') }}</h4>
          <div class="seg light"><button v-for="w in WEIGHTS" :key="w" type="button" :class="{ on: s.weight === w }" :data-weight="w" @click="s.weight = w">{{ t('ad.nw.w.' + w) }}</button></div>
        </section>
        <section v-if="f.push && mode !== 'update' && mode !== 'reschedule'" class="push">
          <h4>{{ t('ad.nw.d.p.push') }}</h4>
          <p>{{ t('ad.nw.d.p.push_line', { place }) }}</p>
          <label class="tick"><input v-model="s.pushOk" type="checkbox" data-testid="nf-push-ok" /> <span>{{ t('ad.nw.d.p.push_ok') }}</span></label>
        </section>
        <section v-if="mode !== 'reschedule'">
          <h4>{{ t('ad.nw.d.p.comments') }}</h4>
          <p>{{ t('ad.nw.mode.' + cmode) }}<template v-if="cmode !== 'off'"> · {{ days ? t('ad.nw.d.p.days', { n: days }) : t('ad.nw.d.p.days0') }}</template></p>
        </section>
        <section v-if="mode === 'update' && upd">
          <h4>{{ t('ad.nw.d.p.fact_ask') }}</h4>
          <div class="seg light facts-ask">
            <button type="button" :class="{ on: upd.fact === true }" data-fact="yes" @click="upd.fact = true">{{ t('ad.nw.d.p.fact_yes') }}</button>
            <button type="button" :class="{ on: upd.fact === false }" data-fact="no" @click="upd.fact = false">{{ t('ad.nw.d.p.fact_no') }}</button>
          </div>
          <template v-if="upd.fact">
            <label class="note">{{ t('ad.nw.d.p.correction') }}<textarea v-model="f.correction" rows="2" maxlength="300" data-testid="nf-correction"></textarea></label>
            <small class="muted">{{ t('ad.nw.d.p.correction_hint') }}</small>
            <p v-if="review" class="warnc" data-testid="nf-update-review">{{ t('ad.nw.d.p.fact_review') }}</p>
          </template>
          <small v-else-if="upd.fact === false" class="muted">{{ t('ad.nw.d.p.fact_no_hint') }}</small>
          <label class="note">{{ t('ad.nw.d.p.note') }}<input v-model="f.note" maxlength="300" data-testid="nf-note" /></label>
        </section>
        <section>
          <h4>{{ t('ad.nw.d.p.checks') }}</h4>
          <p v-if="!left" class="okc">✓ {{ t('ad.nw.d.p.checks_ok') }}</p>
          <template v-else>
            <p class="badc">{{ t('ad.nw.d.p.checks_bad', { n: left }) }}</p>
            <button v-for="r in bad" :key="r.k" type="button" class="bad-row" @click="emit('jump', r.jump)">! {{ t('ad.nw.d.r.' + r.k, r.vars) }} ›</button>
          </template>
        </section>
        <section>
          <h4>{{ t('ad.nw.d.p.preview') }}</h4>
          <NewsPreviews :f="f" :section="section?.name ?? ''" :link="a?.link" start="share" />
        </section>
      </div>
      <footer>
        <p v-if="error" class="badc err" data-testid="nf-sheet-error">{{ error }}</p>
        <small class="muted">{{ t('ad.nw.d.p.esc') }}</small>
        <button type="button" class="btn" @click="emit('close')">{{ t('cancel') }}</button>
        <button type="button" class="btn primary" :disabled="blocked" data-testid="nf-go" @click="go">{{ busy ? '…' : label }}</button>
      </footer>
    </aside>
  </div>
</template>

<style scoped>
.psheet-mask { position: fixed; inset: 0; background: rgba(30, 22, 16, .35); z-index: 60; display: flex; justify-content: flex-end; }
.psheet { width: 560px; max-width: 100vw; height: 100%; background: #fff; display: flex; flex-direction: column; box-shadow: -10px 0 30px rgba(0, 0, 0, .18); animation: slide .16s ease-out; }
@keyframes slide { from { transform: translateX(40px); opacity: .6; } }
header { display: flex; align-items: center; justify-content: space-between; padding: 14px 18px; border-bottom: 1px solid var(--line); font-size: 16px; }
.x { border: 0; background: none; font-size: 24px; line-height: 1; cursor: pointer; color: #8a7767; }
.body { flex: 1; overflow: auto; padding: 14px 18px 20px; display: grid; gap: 16px; align-content: start; }
section { display: grid; gap: 6px; justify-items: start; }
section > * { max-width: 100%; }
h4 { margin: 0; font-size: 12.5px; color: #8a7767; font-weight: 600; }
section p { margin: 0; font-size: 14px; line-height: 1.5; }
.seg { display: flex; gap: 4px; }
textarea, .note input { width: 100%; font: inherit; }
section textarea { justify-self: stretch; }
.note { display: grid; gap: 4px; font-size: 12.5px; color: var(--muted); justify-self: stretch; }
.push { background: #fff7e8; border-radius: 10px; padding: 10px 12px; justify-self: stretch; }
.tick { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.bad-row { border: 0; background: #fff3f1; color: #9b1c1c; border-radius: 8px; padding: 5px 10px; text-align: start; font: inherit; font-size: 13px; cursor: pointer; }
.okc { color: #2f6b2f; } .badc { color: #9b1c1c; }
.warnc { color: #8a5300; background: #fff4e0; border-radius: 8px; padding: 6px 10px; font-size: 13px; }
.facts-ask { flex-wrap: wrap; }
@media (max-width: 760px) { .psheet { width: 100vw; } }
footer { display: flex; gap: 8px; align-items: center; justify-content: flex-end; flex-wrap: wrap; padding: 12px 18px; border-top: 1px solid var(--line); }
footer small { margin-inline-end: auto; }
footer .err { width: 100%; margin: 0; font-size: 13px; }
section :deep(.npv) { justify-self: stretch; }
</style>
