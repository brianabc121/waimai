<script setup lang="ts">
// The person's warnings, fines, rewards and the store's rules
// (docs/STAFF_REQUEST_DESIGN.md §8, effect picture 09): a card in "我的" (and
// the back office's "我的申请" drawer) — the letters sent to me, to sign; the
// rules, to read again when they change. Signing says only that I received
// it; I may write my side while a final warning or a fine waits (§8.3). A
// fine shows its money, how it moves and what the local law says.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { blob, get, post } from '../../api'
import { locale, money, t, whenText } from '../../i18n'
import { session } from '../../session'
import { howText, jgError, lawText, levelIcon, levelText, markOn, markStart, markText, reviewText, ruleName, ruleText, stateClass, stateText,
  type ActionText, type MyActions, type MyStoreRules, type StaffAction } from '../../discipline'
import '../request/disciplineStrings'

const props = defineProps<{ openId?: number | null; desk?: boolean }>()
const emit = defineEmits<{ count: [todo: number] }>()
const bid = session.branchId!
const mine = ref<MyActions | null>(null)
const rules = ref<MyStoreRules | null>(null)
const error = ref('')
const busy = ref(false)

async function load() {
  try {
    mine.value = await get<MyActions>(`/work/actions?branch=${bid}&lang=${locale.value}`)
    emit('count', mine.value.to_ack + mine.value.unread)
    error.value = ''
  } catch (e) { error.value = jgError(e) }
}
onMounted(async () => {
  await load()
  if (props.openId) void openOne(props.openId)
})
watch(() => props.openId, id => { if (id) void openOne(id) })

type View = 'list' | 'one' | 'rules'
const view = ref<View | null>(null)
const back = ref(false)
const close = () => { view.value = null; one.value = null; void load() }

// one letter, with its photos
const one = ref<StaffAction | null>(null)
const urls = ref<Record<number, string>>({})
const big = ref<string | null>(null)
// opened again after a step on it (签收, 公开): the way back stays, and so does
// a 我的说明 not sent yet (review 5b80f72 F03-29)
async function openOne(id: number) {
  const again = view.value === 'one' && one.value?.id === id
  error.value = ''
  if (!again) { tr.value = null; explain.value = '' }
  try {
    one.value = await get<StaffAction>(`/work/actions/${id}?lang=${locale.value}`)
    if (!again) back.value = view.value === 'list'
    view.value = 'one'
    for (const f of one.value.files ?? []) if (!urls.value[f]) { try { urls.value[f] = await blob(`/staff-action-files/${f}`) } catch { /* gone */ } }
  } catch (e) { error.value = jgError(e) }
}
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
async function act(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); if (one.value) await openOne(one.value.id); await load() } catch (e) { error.value = jgError(e) }
  busy.value = false
}
const ack = () => act(() => post(`/work/actions/${one.value!.id}/ack`))
// my praise on the honour board, or off it (§8.4): never the money
const setPublic = (on: boolean) => act(() => post(`/work/actions/${one.value!.id}/public`, { on }))
const monthText = (ym: string) => new Date(`${ym}-01T00:00:00`).toLocaleDateString(locale.value, { year: 'numeric', month: 'long' })
const explain = ref('')
const sendExplain = () => { if (explain.value.trim()) void act(() => post(`/work/actions/${one.value!.id}/explain`, { text: explain.value }).then(() => { explain.value = '' })) }
// the store's words in my language, by machine, when asked (§13)
const tr = ref<ActionText | null>(null)
async function translate() {
  busy.value = true; error.value = ''
  try { tr.value = await post<ActionText>(`/staff-actions/${one.value!.id}/translate`, { lang: locale.value }) } catch (e) { error.value = jgError(e) }
  busy.value = false
}
const day = (iso: string | null) => iso ? iso.slice(0, 10) : ''
const warning = computed(() => one.value?.kind === 'warning')
const nextLevel = computed(() => one.value?.level === 'note' ? 'written' : one.value?.level === 'written' ? 'final' : '')

// the rules
async function openRules() {
  error.value = ''
  try { rules.value = await get<MyStoreRules>(`/work/store-rules?branch=${bid}&lang=${locale.value}`); view.value = 'rules' } catch (e) { error.value = jgError(e) }
}
// read in the words shown: a rule saved again meanwhile is shown anew, not
// marked read (review 5b80f72 B16-33)
async function read(ids: number[] | null) {
  busy.value = true; error.value = ''
  const seen = (rules.value?.rules ?? []).filter(r => ids ? ids.includes(r.id) : !r.read_at).map(r => ({ id: r.id, version: r.version }))
  try {
    await post(`/work/store-rules/read?branch=${bid}`, { seen })
  } catch (e) { error.value = jgError(e) }
  try {
    rules.value = await get<MyStoreRules>(`/work/store-rules?branch=${bid}&lang=${locale.value}`)
    await load()
  } catch (e) { error.value ||= jgError(e) }
  busy.value = false
}
const toAck = computed(() => (mine.value?.items ?? []).filter(x => x.can_ack))
</script>

<template>
  <div class="card stack wd" data-testid="my-discipline">
    <b class="wd-h">⚖️ {{ t('jg.w.title') }}</b>
    <button class="row between wd-row" data-testid="jg-w-actions" @click="view = 'list'">
      <span>{{ t('jg.w.actions') }}</span>
      <span class="muted"><span v-if="mine?.to_ack" class="wd-dot"></span>{{ mine?.to_ack ? t('jg.w.to_ack', { n: mine.to_ack }) : mine?.items.length ? mine.items.length : t('jg.w.none') }}
        <span class="rtl-flip">›</span></span>
    </button>
    <button class="row between wd-row" data-testid="jg-w-rules" @click="openRules">
      <span>{{ t('jg.w.rules') }}</span>
      <span class="muted"><span v-if="mine?.unread" class="wd-dot"></span>{{ mine?.unread ? t('jg.w.unread', { n: mine.unread }) : t('jg.w.all_read') }}
        <span class="rtl-flip">›</span></span>
    </button>
    <div v-if="mine?.honor" class="wd-honor" data-testid="jg-w-honor">
      <b>🏆 {{ t('jg.hb.title', { month: monthText(mine.honor.month) }) }}</b>
      <span v-for="h in mine.honor.items" :key="h.id" class="wd-honor-i" data-testid="jg-w-honor-item"><b>{{ h.name }}</b>
        <span class="muted small">{{ levelIcon[h.level] }} {{ h.reason }}</span></span>
      <span v-if="!mine.honor.items.length" class="muted small">{{ t('jg.hb.empty') }}</span>
    </div>
    <button v-for="x in toAck" :key="x.id" class="wd-sign" data-testid="jg-w-sign" :data-no="x.no" :class="x.kind" @click="openOne(x.id)">
      {{ levelIcon[x.level] }} {{ levelText(x.level) }} · {{ x.no }} <span class="rtl-flip">›</span></button>
    <div v-if="error && !view" class="banner bad small">{{ error }}</div>
  </div>

  <div v-if="view" class="sheet-mask wd-mask" @click.self="close">
    <div class="sheet wd-sheet" data-testid="jg-sheet" :data-view="view">
      <div class="sheet-head row between">
        <button v-if="view === 'one' && back" class="btn link wd-back" data-testid="jg-back" @click="view = 'list'; void load()">‹</button>
        <h2 class="grow">{{ view === 'list' ? t('jg.w.actions') : view === 'rules' ? t('jg.w.rules') : one ? `${levelText(one.level)} · ${one.no}` : '' }}</h2>
        <button class="btn link" :aria-label="t('close')" @click="close">×</button>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="jg-w-error">{{ error }}</div>

        <!-- my letters -->
        <template v-if="view === 'list'">
          <button v-for="x in mine?.items ?? []" :key="x.id" class="wd-item" :data-no="x.no" :data-state="x.state" @click="openOne(x.id)">
            <span class="row between"><b>{{ levelIcon[x.level] }} {{ levelText(x.level) }}</b><span class="ox-pill" :class="stateClass(x)">{{ stateText(x) }}</span></span>
            <span class="small muted">{{ x.no }} · {{ day(x.sent_at) }}<template v-if="x.amount"> · {{ money(x.amount, x.currency) }}</template><template v-if="x.rule"> · {{ ruleName(x.rule) }}</template></span>
          </button>
          <p v-if="!mine?.items.length" class="muted small center">{{ t('jg.w.empty') }}</p>
        </template>

        <!-- one letter -->
        <template v-if="view === 'one' && one">
          <div class="wd-top" :class="one.kind">
            <span class="ox-pill" :class="stateClass(one)" data-testid="jg-w-state">{{ stateText(one) }}</span>
            <p class="small">{{ t('jg.w.from', { name: one.issued_by, when: whenText(one.sent_at ?? one.created_at) }) }}</p>
            <p v-if="warning && one.expires_on && one.state !== 'revoked'" class="small">{{ t('jg.d.expires', { day: one.expires_on }) }}</p>
            <p v-if="one.from_level" class="small">{{ t('jg.d.from_level', { level: levelText(one.from_level) }) }}</p>
            <p v-if="one.how" class="wd-money" data-testid="jg-w-money"><b v-if="one.how !== 'record'">{{ money(one.amount, one.currency) }}</b>
              <span v-if="one.from_amount" class="small"> {{ t('jg.d.was', { n: money(one.from_amount, one.currency) }) }}</span>
              <span class="small"> · {{ howText(one.level, one.how) }}</span>
              <span v-if="one.moved" class="small"> · {{ t(one.level === 'fine' ? 'jg.d.moved_fine' : 'jg.d.moved_bonus', { n: money(one.moved, one.currency) }) }}</span></p>
          </div>
          <p v-if="one.kind === 'reward'" class="wd-thanks">{{ t('jg.l.thanks', { name: one.user_name }) }}</p>
          <label v-if="one.can_public" class="wd-box wd-public" data-testid="jg-w-public">
            <span><b>🏆 {{ t('jg.hb.put') }}</b><br /><span class="small muted">{{ t('jg.hb.put_note') }}</span></span>
            <input type="checkbox" :checked="one.public" :disabled="busy" data-testid="jg-w-public-on" @change="setPublic(($event.target as HTMLInputElement).checked)" /></label>
          <section v-if="one.rule" class="wd-sec">
            <h3>{{ t('jg.f.rule') }} · {{ ruleName(one.rule) }}</h3>
            <p>{{ one.rule.body }}</p>
            <p v-if="tr?.rule" class="wd-tr">{{ tr.rule }}</p>
            <p class="small muted">{{ one.rule.read_at ? t('jg.d.read', { name: t('jg.w.you'), day: day(one.rule.read_at) }) : one.rule.read_old ? t('jg.d.read_old', { name: t('jg.w.you') }) : t('jg.d.read_none', { name: t('jg.w.you') }) }}</p>
          </section>
          <section class="wd-sec">
            <h3>{{ one.kind === 'reward' ? t('jg.l.praise_for') : t('jg.l.facts') }}</h3>
            <p class="pre" data-testid="jg-w-facts">{{ one.facts }}</p>
            <p v-if="tr?.facts" class="wd-tr pre">{{ tr.facts }}</p>
            <table v-if="one.marks.length" class="wd-marks">
              <tr><th>{{ t('jg.m.day') }}</th><th>{{ t('jg.m.shift') }}</th><th>{{ t('jg.m.on') }}</th><th></th></tr>
              <tr v-for="m in one.marks" :key="m.day"><td>{{ m.day }}</td><td>{{ markStart(m) }}</td><td>{{ markOn(m) }}</td><td>{{ markText(m) }}</td></tr>
            </table>
            <div v-if="one.files.length" class="wd-photos">
              <img v-for="f in one.files" :key="f" :src="urls[f]" alt="" @click="big = urls[f] ?? null" />
            </div>
          </section>
          <section v-if="one.expect" class="wd-sec">
            <h3>{{ t('jg.l.expect') }}</h3>
            <p class="pre">{{ one.expect }}</p>
            <p v-if="tr?.expect" class="wd-tr pre">{{ tr.expect }}</p>
          </section>
          <section v-if="warning && one.state !== 'revoked'" class="wd-sec">
            <h3>{{ t('jg.l.again') }}</h3>
            <p>{{ nextLevel ? t('jg.l.again_text', { level: levelText(nextLevel) }) : t('jg.l.again_final') }}</p>
          </section>
          <button v-if="!tr" class="btn link small" :disabled="busy" data-testid="jg-w-translate" @click="translate">🌐 {{ t('jg.d.translate') }}</button>
          <p v-else class="small muted">{{ t('jg.a.translated') }}</p>

          <!-- what happened since -->
          <p v-if="one.ack_at" class="small ok">✓ {{ t('jg.d.acked', { when: whenText(one.ack_at) }) }}</p>
          <p v-if="one.refused_at" class="small muted">{{ t('jg.d.refused', { when: whenText(one.refused_at), name: one.witness }) }}</p>
          <p v-if="one.review" class="small">{{ t('jg.d.reviewed', { name: one.reviewed_by, result: reviewText(one) }) }}<template v-if="one.review_note">：{{ one.review_note }}</template></p>
          <section v-if="one.kind === 'fine'" class="wd-sec wd-law" data-testid="jg-w-law">
            <h3>⚖️ {{ t('jg.law.title') }}</h3>
            <p class="small">{{ lawText(mine?.law, one.country) }}</p>
          </section>
          <p v-if="one.revoked_at" class="small">{{ t('jg.d.revoked', { name: one.revoked_by, note: one.revoke_note }) }}</p>
          <section v-if="one.explain" class="wd-sec">
            <h3>{{ t('jg.w.explain') }}</h3>
            <p class="pre" data-testid="jg-w-explained">{{ one.explain }}</p>
          </section>

          <!-- what I may do -->
          <div v-if="one.can_explain && !one.explain" class="wd-box stack">
            <b>{{ t('jg.w.explain') }}</b>
            <p v-if="one.state === 'explaining' && one.explain_until" class="small" data-testid="jg-w-until">{{ t('jg.w.explain_left', { when: whenText(one.explain_until) }) }}</p>
            <textarea v-model="explain" rows="3" maxlength="2000" :placeholder="t('jg.w.explain_ph')" data-testid="jg-w-explain"></textarea>
            <button class="btn small" :disabled="busy || !explain.trim()" data-testid="jg-w-explain-send" @click="sendExplain">{{ t('jg.w.explain_send') }}</button>
          </div>
          <div v-if="one.can_ack" class="wd-box stack">
            <button class="btn primary" :disabled="busy" data-testid="jg-w-ack" @click="ack">{{ one.kind !== 'reward' ? t('jg.w.ack') : t('jg.w.seen') }}</button>
            <p v-if="one.kind !== 'reward'" class="small muted center">{{ t('jg.w.ack_note') }}</p>
          </div>
        </template>

        <!-- the store's rules -->
        <template v-if="view === 'rules' && rules">
          <p class="small muted">{{ t('jg.w.rules_hint') }}</p>
          <div v-for="r in rules.rules" :key="r.id" class="wd-rule" :class="{ unread: !r.read_at }" data-testid="jg-w-rule" :data-no="r.no" :data-read="r.read_at ? 1 : 0">
            <div class="row between"><b>{{ ruleName(r) }}</b>
              <span v-if="r.read_at" class="small ok">✓ {{ day(r.read_at) }}</span>
              <span v-else-if="r.read_old" class="ox-pill warn">{{ t('jg.w.changed') }}</span></div>
            <p>{{ ruleText(r) }}</p>
            <p v-if="r.body_tr" class="small muted">{{ r.body }}</p>
            <p v-if="r.suggest" class="small muted">{{ r.suggest_tr || r.suggest }}</p>
            <button v-if="!r.read_at" class="btn small" :disabled="busy" data-testid="jg-w-read" @click="read([r.id])">{{ t('jg.w.read') }}</button>
          </div>
          <p v-if="!rules.rules.length" class="muted small center">{{ t('jg.w.no_rules') }}</p>
          <button v-if="rules.unread" class="btn primary" :disabled="busy" data-testid="jg-w-read-all" @click="read(null)">{{ t('jg.w.read_all') }}</button>
        </template>
      </div>
    </div>
  </div>
  <div v-if="big" class="sheet-mask" @click="big = null"><img :src="big" class="wd-big" alt="" /></div>
</template>

<style scoped>
.wd { gap: 6px; }
.wd-h { font-size: 16px; }
.wd-row, .wd-item, .wd-sign { border: 0; background: none; font: inherit; text-align: start; cursor: pointer; color: inherit; width: 100%; }
.wd-row { padding: 10px 0 4px; border-top: 1px solid var(--line); }
.wd-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--bad); margin-inline-end: 6px; }
.wd-sign { border: 1px solid #efb4ab; background: #fdecea; color: #b42318; border-radius: 10px; padding: 8px 12px; font-weight: 600; }
.wd-sign.reward { border-color: #bfe0bb; background: #eef8ec; color: #2f7a2a; }
.wd-sheet { height: 92vh; max-height: 92vh; }
.wd-sheet .sheet-head { gap: 8px; }
.wd-sheet .sheet-head h2 { margin: 0; font-size: 17px; }
.wd-back { font-size: 22px; padding: 0 8px 0 0; }
.wd-item { display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fff; }
.wd-top { display: grid; gap: 2px; justify-items: start; border-radius: 12px; padding: 10px 12px; background: #fdecea; }
.wd-top.reward { background: #eef8ec; }
.wd-money { font-size: 15px; }
.wd-law { background: #fffaf0; border: 1px solid #f3dfb6; border-radius: 10px; padding: 8px 10px; }
.wd-top p { margin: 0; }
.wd-thanks { font-size: 17px; font-weight: 700; color: #2f7a2a; margin: 8px 0 0; }
.wd-sec h3 { font-size: 13px; color: var(--muted); margin: 0 0 4px; }
.wd-sec p { margin: 0 0 4px; }
.wd-tr { color: #4b5563; border-inline-start: 3px solid var(--line); padding-inline-start: 8px; }
.wd-marks { width: 100%; border-collapse: collapse; font-size: 13px; margin-top: 6px; }
.wd-marks th, .wd-marks td { border-bottom: 1px solid var(--line); padding: 4px; text-align: start; }
.wd-photos { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.wd-photos img { width: 72px; height: 72px; object-fit: cover; border-radius: 8px; cursor: zoom-in; background: #eee; }
.wd-big { max-width: 94vw; max-height: 90vh; margin: auto; display: block; }
.wd-honor { display: grid; gap: 4px; padding: 10px 12px; border-radius: 10px; background: #fff8ea; border: 1px solid #f3dfb6; }
.wd-honor-i { display: flex; gap: 8px; align-items: baseline; }
.wd-public { display: flex; justify-content: space-between; align-items: center; gap: 10px; cursor: pointer; }
.wd-public input { width: 22px; height: 22px; }
.wd-box { border: 1px solid var(--line); border-radius: 12px; padding: 10px; background: #fffaf3; gap: 8px; }
.wd-box textarea { width: 100%; }
.wd-rule { display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fff; }
.wd-rule.unread { border-color: #f3cf8f; background: #fff7e6; }
.wd-rule p { margin: 0; }
.wd-rule .btn { justify-self: start; }
.pre { white-space: pre-wrap; }
.center { text-align: center; }
.ok { color: var(--ok); }
</style>
