<script setup lang="ts">
// A story's comments on the writing page (docs/NEWS_DESIGN.md §6.3, opened
// from "评论 n" in the bar, docs/NEWS_DESK_DESIGN.md §4): their mode and
// when they close, the list by state, an answer as 河马新闻, picking,
// letting out and hiding. As it was on the old page's tab.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import { latest } from '../../../retry'
import {
  approveComment, deskComments, deskError, hideComment, MODES, pickComment, replyComment, setCommentMode, type NewsDeskArticle, type NewsDeskComment,
  type NewsDeskInfo,
} from './newsAdmin'

const props = defineProps<{ a: NewsDeskArticle; info: NewsDeskInfo | null }>()
// mode: how the comments are now, and until when; days: to where the days they stay open are set
const emit = defineEmits<{ error: [string]; mode: [string, string | null]; days: [] }>()
function local(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso), p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
const mode = reactive({ mode: props.a.comment_mode as string, until: local(props.a.comments_until ?? null) })
const comments = ref<NewsDeskComment[] | null>(null)
const cfilter = ref(''), answer = reactive({ to: 0, body: '' })
// the filter picked last is the one shown (review d70f746 F24-32)
const turn = latest()
async function load() {
  const mine = turn.next()
  try {
    const r = await deskComments(props.a.id, cfilter.value)
    if (mine()) comments.value = r
  } catch (e) { if (mine()) emit('error', deskError(e)) }
}
onMounted(load)
watch(cfilter, load)
async function act(f: () => Promise<unknown>) {
  try { await f(); await load() } catch (e) { emit('error', deskError(e)) }
}
// when they close is a story's that is out: one not out yet closes so many
// days after it goes out, and a time set here was written over then (review
// d70f746 F24-10)
const live = computed(() => props.a.status === 'published')
// the story's own form says so too, or its next save would set it back
// (review 5b80f72 F07b-9); and until when, or coming back here showed the
// time before and saved it again (review d70f746 F24-21)
const saveMode = () => act(async () => {
  const until = live.value && mode.until ? new Date(mode.until).toISOString() : null
  await setCommentMode(props.a.id, mode.mode, until)
  emit('mode', mode.mode, until)
})
// one press, one answer: a second before the first came back put two in public (review d70f746 F24-20)
const sending = ref(false)
async function sendAnswer() {
  if (sending.value || !answer.body.trim()) return
  sending.value = true
  await act(async () => { await replyComment(props.a.id, answer.body.trim(), answer.to); answer.body = ''; answer.to = 0 })
  sending.value = false
}
const whoIs = (c: NewsDeskComment) => c.author.kind === 'editor' ? (c.editor ? t('ad.nw.c.by_editor', { name: c.editor }) : t('ad.nw.brand')) : c.author.name
</script>

<template>
  <div class="cmt" data-testid="news-desk-comments">
    <section class="card mbar">
      <label>{{ t('ad.nw.c.mode') }}<select v-model="mode.mode" data-testid="nc-mode"><option v-for="m in MODES" :key="m" :value="m">{{ t('ad.nw.mode.' + m) }}</option></select></label>
      <label v-if="live">{{ t('ad.nw.c.until') }}<input v-model="mode.until" type="datetime-local" data-testid="nc-until" /></label>
      <small v-else class="muted" data-testid="nc-days">{{ a.comment_days ? t('ad.nw.d.c.days', { n: a.comment_days }) : t('ad.nw.d.c.days0') }}
        <button type="button" class="btn link sm" @click="emit('days')">{{ t('ad.nw.d.c.days_set') }}</button></small>
      <button type="button" class="btn sm" data-testid="nc-mode-save" @click="saveMode">{{ t('ad.nw.c.set') }}</button>
      <span class="grow"></span>
      <select v-model="cfilter" data-testid="nc-filter"><option value="">{{ t('ad.nw.c.all') }}</option><option value="pending">{{ t('ad.nw.c.waiting') }}</option>
        <option value="published">{{ t('ad.nw.c.st.published') }}</option><option value="folded">{{ t('ad.nw.c.st.folded') }}</option></select>
    </section>
    <section v-if="a.status === 'published'" class="card answer">
      <small v-if="answer.to" class="muted">{{ t('ad.nw.c.reply') }} #{{ answer.to }} <button type="button" class="btn link sm" @click="answer.to = 0">✕</button></small>
      <textarea v-model="answer.body" rows="2" maxlength="1000" :placeholder="t('ad.nw.c.reply_ph')" data-testid="nc-answer"></textarea>
      <button type="button" class="btn primary sm" :disabled="sending || !answer.body.trim()" data-testid="nc-send" @click="sendAnswer">{{ t('ad.nw.c.send') }}</button>
    </section>
    <p v-if="comments && !comments.length" class="muted">{{ t('ad.nw.c.none') }}</p>
    <div v-for="c in comments ?? []" :key="c.id" class="card cm" data-testid="nc-row" :data-id="c.id" :data-status="c.status" :class="{ sub: c.parent_id }">
      <div class="row between"><b>{{ whoIs(c) }}</b><small class="muted">{{ fmtDateTime(c.at) }}</small></div>
      <p>{{ c.body }}</p>
      <div class="row small">
        <span class="st" :data-st="c.status">{{ t('ad.nw.c.st.' + c.status) }}</span>
        <i v-if="c.picked" class="tag gold">{{ t('ad.nw.c.pick') }}</i>
        <span v-if="c.reports" class="bad">{{ t('ad.nw.c.reports', { n: c.reports }) }}</span>
        <span class="muted">♥ {{ c.likes }}</span>
        <span class="grow"></span>
        <!-- an editor lets out what waits for the news's own review; the rest is the platform's (R24) -->
        <button v-if="info?.admin ? c.status === 'pending' || c.status === 'checking' : c.status === 'pending' && (c.sources ?? []).every(x => x === 'news_review')"
          type="button" class="btn sm" data-testid="nc-approve" @click="act(() => approveComment(a.id, c.id))">{{ t('ad.nw.c.approve') }}</button>
        <small v-else-if="c.status === 'pending' || c.status === 'checking'" class="muted" data-testid="nc-platform">{{ t('ad.nw.c.platform') }}</small>
        <button v-if="c.status === 'published' && !c.parent_id" type="button" class="btn sm" data-testid="nc-pick" @click="act(() => pickComment(a.id, c.id, !c.picked))">{{ c.picked ? t('ad.nw.c.unpick') : t('ad.nw.c.pick') }}</button>
        <button v-if="c.status === 'published' && a.status === 'published'" type="button" class="btn sm" @click="answer.to = c.id">{{ t('ad.nw.c.reply') }}</button>
        <button v-if="c.status !== 'removed' && c.author.kind !== 'editor'" type="button" class="btn sm danger" data-testid="nc-hide" @click="act(() => hideComment(a.id, c.id))">{{ t('ad.nw.c.hide') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cmt { display: grid; gap: 10px; max-width: 900px; width: 100%; margin: 0 auto; }
.card { display: grid; gap: 8px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.grow { flex: 1; }
.mbar { display: flex; flex-wrap: wrap; gap: 10px; align-items: end; }
.mbar label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.mbar select, .mbar input { width: auto; max-width: 100%; color: var(--ink); }
.answer textarea { width: 100%; }
.answer .btn { justify-self: end; }
.cm p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.cm.sub { margin-inline-start: 28px; }
.bad { color: var(--bad); }
.btn.danger { color: var(--bad); border-color: var(--bad); }
.st { font-size: 12px; border-radius: 4px; padding: 1px 6px; background: #eee; }
.st[data-st=pending], .st[data-st=checking] { background: #fbe9c8; color: #9a5b00; }
.st[data-st=published] { background: #e6f2e6; color: #2f6b2f; }
.st[data-st=removed], .st[data-st=folded] { background: #fde2e2; color: #9b1c1c; }
</style>
