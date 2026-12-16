<script setup lang="ts">
// A perk in a customer group (docs/CUSTOMER_GROUP_DESIGN.md §8.3, §10,
// mockup 04): a group coupon to claim; a rush, counted down before it starts
// ("提醒我"), then "立即抢" with what is left, then "已抢光"; a poll whose
// results a member sees once they voted, and the store always; a pre-order
// relay (§10.5): its goods with how many to take, what is left, and the list
// of who joined. The store and the platform see how it went instead of the buttons.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { couponStub, couponTitle } from '../../coupons'
import { money, t } from '../../i18n'
import type { PerkView } from '../../groups'

const props = defineProps<{
  p: PerkView
  viewer: 'customer' | 'store' | 'platform'
  busy?: boolean
}>()
const emit = defineEmits<{ claim: []; use: []; remind: [on: boolean]; vote: [choices: number[]]; due: []; end: []; result: []
  relay: [goods: { item_id: number; qty: number }[]] }>()

const customer = computed(() => props.viewer === 'customer')
const cur = computed(() => props.p.currency ?? '')
const coupon = computed(() => ({ kind: props.p.coupon_kind ?? 'store_free', value: props.p.value ?? 0, threshold: props.p.threshold ?? 0 }))
const stub = computed(() => couponStub(coupon.value, cur.value))
const title = computed(() => props.p.name || couponTitle(coupon.value, cur.value))

// the clock of a rush before it starts, and of a poll before it ends
const now = ref(Date.now())
let timer = 0
function tick() {
  now.value = Date.now()
  if (props.p.state === 'early' && props.p.starts_at && Date.parse(props.p.starts_at) <= now.value) emit('due')
}
watch(() => props.p.state === 'early' || (props.p.kind === 'poll' && props.p.state === 'ok'), on => {
  clearInterval(timer)
  if (on) timer = window.setInterval(tick, 1000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(timer))
const two = (n: number) => String(n).padStart(2, '0')
const countdown = computed(() => {
  const ms = Math.max((props.p.starts_at ? Date.parse(props.p.starts_at) : 0) - now.value, 0), s = Math.floor(ms / 1000)
  return [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map(two)
})
const when = (at?: string) => at ? new Date(at).toLocaleString(undefined, { month: 'numeric', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' }) : ''
const leftPct = computed(() => props.p.total ? Math.round(100 * (props.p.left ?? 0) / props.p.total) : 0)

// ---- a poll ----
const picks = ref<number[]>([])
const changing = ref(false)
const voted = computed(() => !!props.p.voted?.length && !changing.value)
const canVote = computed(() => customer.value && props.p.state === 'ok' && (!props.p.voted?.length || changing.value))
const shown = computed(() => (props.p.options ?? []).some(o => o.count != null) && !canVote.value)
const votes = computed(() => (props.p.options ?? []).reduce((n, o) => n + (o.count ?? 0), 0))
const pct = (n?: number) => votes.value ? Math.round(100 * (n ?? 0) / votes.value) : 0
function choose(i: number) {
  if (!canVote.value || props.busy) return
  if (!props.p.multi) { emit('vote', [i]); changing.value = false; return }
  picks.value = picks.value.includes(i) ? picks.value.filter(x => x !== i) : [...picks.value, i]
}
function sendVotes() { if (picks.value.length) { emit('vote', [...picks.value].sort((a, b) => a - b)); changing.value = false } }
function change() { changing.value = true; picks.value = [...(props.p.voted ?? [])] }
watch(() => props.p.voted, () => { changing.value = false; picks.value = [] })
const mine = (i: number) => (props.p.voted ?? []).includes(i)

// ---- a relay ----
const qty = ref<Record<number, number>>({})
const want = computed(() => Object.values(qty.value).reduce((n, q) => n + q, 0))
const room = computed(() => props.p.cap ? Math.max((props.p.left ?? 0) - want.value, 0) : 99)
function step(id: number, by: number) {
  const n = (qty.value[id] ?? 0) + by
  if (n < 0 || (by > 0 && room.value <= 0) || n > 99) return
  qty.value = { ...qty.value, [id]: n }
}
function joinRelay() {
  if (!want.value || props.busy) return
  emit('relay', Object.entries(qty.value).map(([id, q]) => ({ item_id: Number(id), qty: q })).filter(g => g.qty > 0))
}
const relayOn = computed(() => props.p.kind === 'relay' && props.p.state === 'ok')
</script>

<template>
  <!-- a poll -->
  <div v-if="p.kind === 'poll'" class="pk pk-poll" :class="{ ended: p.state === 'ended' }" data-testid="perk" data-kind="poll" :data-state="p.state">
    <div class="pk-q"><i class="pk-tag">{{ t('grp.pk.poll') }}</i><b>{{ p.question }}</b></div>
    <div class="pk-opts">
      <button v-for="(o, i) in p.options ?? []" :key="i" type="button" class="pk-opt"
        :class="{ on: canVote ? picks.includes(i) : mine(i), lead: shown && votes > 0 && (o.count ?? 0) === Math.max(...(p.options ?? []).map(x => x.count ?? 0)) }"
        :disabled="!canVote || busy" data-testid="perk-option" @click="choose(i)">
        <span v-if="shown" class="bar" :style="{ width: pct(o.count) + '%' }"></span>
        <img v-if="o.pic" :src="o.pic" alt="" loading="lazy" />
        <span class="tx">{{ o.text }}<b v-if="mine(i) && !canVote" class="ck">✓</b></span>
        <span v-if="shown" class="n" data-testid="perk-count">{{ pct(o.count) }}%<small v-if="!customer"> · {{ o.count }}</small></span>
      </button>
    </div>
    <button v-if="canVote && p.multi" type="button" class="btn small primary pk-go" :disabled="!picks.length || busy" data-testid="perk-vote" @click="sendVotes">{{ t('grp.pk.vote') }}</button>
    <div class="pk-foot">
      <span>{{ p.voters != null ? t('grp.pk.voters', { n: p.voters }) : (p.multi ? t('grp.pk.multi') : t('grp.pk.single')) }} · {{ t('grp.pk.anon') }}</span>
      <span>{{ p.state === 'ended' ? t('grp.pk.poll_ended') : t('grp.pk.until', { t: when(p.ends_at) }) }}</span>
    </div>
    <button v-if="customer && voted && p.state === 'ok' && (p.changes_left ?? 0) > 0" type="button" class="pk-link" data-testid="perk-change" @click="change">{{ t('grp.pk.change') }}</button>
    <small v-if="customer && !shown && !canVote && p.state === 'ok'" class="pk-hint">{{ t('grp.pk.see_after') }}</small>
    <div v-if="viewer === 'store'" class="pk-acts">
      <button v-if="p.state === 'ok'" type="button" class="btn small" data-testid="perk-end" @click="emit('end')">{{ t('grp.pk.end_poll') }}</button>
      <button v-else-if="!p.result_sent" type="button" class="btn small" data-testid="perk-result" @click="emit('result')">{{ t('grp.pk.post_result') }}</button>
    </div>
  </div>

  <!-- a pre-order relay -->
  <div v-else-if="p.kind === 'relay'" class="pk pk-relay" :class="p.state" data-testid="perk" data-kind="relay" :data-state="p.state">
    <div class="pk-head"><span>📋 {{ t('grp.rl.tag') }}</span><i>{{ t('grp.pk.only') }}</i></div>
    <div class="pk-rl-body">
      <b class="pk-title">{{ p.question }}</b>
      <span class="pk-rl-when">{{ t(p.service === 'pickup' ? 'grp.rl.serve_pickup' : 'grp.rl.serve_delivery', { t: when(p.serve_at) }) }}</span>
      <small>{{ p.state === 'ended' ? t('grp.pk.poll_ended') : t('grp.pk.until', { t: when(p.ends_at) }) }}</small>
      <div class="pk-goods">
        <div v-for="o in p.options ?? []" :key="o.item_id" class="pk-good" data-testid="relay-good">
          <img v-if="o.pic" :src="o.pic" alt="" loading="lazy" />
          <span class="tx">{{ o.text }}<small v-if="o.price != null">{{ money(o.price, o.currency ?? cur) }}</small></span>
          <span v-if="customer && relayOn" class="pk-step">
            <button type="button" :disabled="!(qty[o.item_id!] ?? 0)" :aria-label="t('grp.rl.less')" @click="step(o.item_id!, -1)">−</button>
            <b data-testid="relay-qty">{{ qty[o.item_id!] ?? 0 }}</b>
            <button type="button" :disabled="room <= 0" :aria-label="t('grp.rl.more_one')" data-testid="relay-plus" @click="step(o.item_id!, 1)">＋</button>
          </span>
        </div>
      </div>
      <span class="pk-rl-count" data-testid="relay-count">{{ t('grp.rl.taken', { n: p.taken ?? 0 }) }}<template v-if="p.cap"> · {{ p.state === 'gone' ? t('grp.rl.full') : t('grp.rl.left', { n: p.left ?? 0 }) }}</template></span>
      <span v-if="p.cap" class="pk-bar"><i :style="{ width: Math.round(100 * (p.taken ?? 0) / p.cap) + '%' }"></i></span>
      <ol v-if="p.lines?.length" class="pk-rl-list" data-testid="relay-lines">
        <li v-for="(l, i) in p.lines" :key="i" :class="{ gone: l.gone, mine: l.mine }" data-testid="relay-line">{{ l.who }} · {{ l.goods }}</li>
      </ol>
      <small v-if="p.more" class="pk-hint pk-rl-more">{{ t('grp.rl.more', { n: p.more }) }}</small>
      <div v-if="customer" class="pk-acts">
        <span v-if="p.joined && !relayOn" class="pk-off">✓ {{ t('grp.rl.joined') }}</span>
        <button v-else-if="relayOn" type="button" class="btn small primary" :disabled="!want || busy" data-testid="relay-join" @click="joinRelay">
          {{ want ? t('grp.rl.join_n', { n: want }) : t('grp.rl.join') }}</button>
        <span v-else class="pk-off">{{ p.state === 'gone' ? t('grp.rl.full') : t('grp.pk.ended_short') }}</span>
      </div>
      <div v-else-if="viewer === 'store' && p.state !== 'ended'" class="pk-acts">
        <button type="button" class="btn small" data-testid="perk-end" @click="emit('end')">{{ t('grp.pk.end_poll') }}</button>
      </div>
      <small v-if="customer && relayOn" class="pk-hint pk-rl-note">{{ p.joined ? t('grp.rl.joined_again') : t('grp.rl.note') }}</small>
    </div>
  </div>

  <!-- a group coupon or a rush -->
  <div v-else class="pk pk-cp" :class="[p.kind, p.state, { claimed: p.claimed }]" data-testid="perk" :data-kind="p.kind" :data-state="p.state" :data-claimed="p.claimed || null">
    <div class="pk-head"><span>{{ p.kind === 'rush' ? '⏱ ' + t('grp.pk.rush') : t('grp.pk.coupon') }}</span><i>{{ t('grp.pk.only') }}</i></div>
    <div class="pk-row">
      <span class="pk-amt"><b>{{ stub[0] }}</b><small>{{ stub[1] }}</small></span>
      <div class="pk-body">
        <b class="pk-title">{{ title }}</b>
        <!-- a rush before it starts: when, how many, the countdown -->
        <template v-if="p.state === 'early'">
          <span>{{ t('grp.pk.starts', { t: when(p.starts_at), n: p.total ?? 0 }) }}</span>
          <span class="pk-cd" data-testid="perk-countdown">{{ t('grp.pk.in') }} <b>{{ countdown[0] }}</b>:<b>{{ countdown[1] }}</b>:<b>{{ countdown[2] }}</b></span>
        </template>
        <template v-else-if="p.kind === 'rush' && p.state === 'ok'">
          <span>{{ t('grp.pk.rushing', { n: p.left ?? 0 }) }}</span>
          <span class="pk-bar"><i :style="{ width: leftPct + '%' }"></i></span>
        </template>
        <span v-else-if="p.state === 'gone'">{{ p.gone_secs ? t('grp.pk.gone_in', { n: p.total ?? 0, s: p.gone_secs }) : t('grp.pk.gone') }}</span>
        <span v-else-if="p.state === 'ended'">{{ t('grp.pk.ended') }}</span>
        <small v-if="p.valid_days">{{ t('cm.valid_days', { n: p.valid_days }) }}<template v-if="p.kind === 'coupon' && p.left != null && p.state === 'ok'"> · {{ t('cm.left', { n: p.left }) }}</template></small>
        <!-- the store sees how it went -->
        <small v-if="!customer" class="pk-how" data-testid="perk-how">
          {{ t('grp.pk.how', { c: p.claims ?? 0, u: p.used ?? 0 }) }}<template v-if="p.spent"> · {{ t('grp.pk.spent', { m: money(p.spent, cur) }) }}</template>
        </small>
        <div v-if="customer" class="pk-acts">
          <button v-if="p.claimed" type="button" class="btn small" data-testid="perk-use" @click="emit('use')">{{ t('grp.pk.got_use') }}</button>
          <button v-else-if="p.state === 'early'" type="button" class="btn small" :class="{ primary: !p.reminded }" :disabled="busy" data-testid="perk-remind"
            @click="emit('remind', !p.reminded)">{{ p.reminded ? '✓ ' + t('grp.pk.reminded') : t('grp.pk.remind') }}</button>
          <button v-else-if="p.state === 'ok'" type="button" class="btn small primary" :disabled="busy" data-testid="perk-claim" @click="emit('claim')">
            {{ p.kind === 'rush' ? t('grp.pk.grab') : t('cm.claim') }}</button>
          <span v-else class="pk-off">{{ p.state === 'gone' ? t('grp.pk.gone_short') : t('grp.pk.ended_short') }}</span>
        </div>
        <div v-else-if="viewer === 'store' && p.state !== 'ended'" class="pk-acts">
          <button type="button" class="btn small" data-testid="perk-end" @click="emit('end')">{{ t('grp.pk.end') }}</button>
        </div>
      </div>
    </div>
    <small v-if="customer && p.state === 'early' && p.reminded" class="pk-hint">{{ t('grp.pk.remind_note') }}</small>
  </div>
</template>

<style>
.pk { width: min(300px, 74vw); background: #fff; border-radius: 12px; border: 1px solid #f0d9c8; overflow: hidden; font-size: 13px; color: var(--ink, #2b1d14); }
.pk .btn.small { padding: 4px 12px; font-size: 13px; }
.pk-head { display: flex; justify-content: space-between; align-items: center; padding: 6px 12px; background: linear-gradient(90deg, #a02c20, #c0392b); color: #fff; font-weight: 600; }
.pk-head i { font-style: normal; font-size: 11px; background: var(--gold, #f4cf73); color: #8a3b12; border-radius: 4px; padding: 0 6px; }
.pk-row { display: flex; }
.pk-amt { flex: none; width: 84px; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 10px 4px; border-inline-end: 1px dashed #f0c9bc; color: #a02c20; }
.pk-amt b { font-size: 22px; font-variant-numeric: tabular-nums; }
.pk-amt small { color: #8a6a55; font-size: 11.5px; text-align: center; }
.pk-body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; padding: 9px 12px; }
.pk-title { font-size: 14px; }
.pk-cd { color: #a02c20; }
.pk-cd b { display: inline-block; min-width: 22px; text-align: center; background: #3b1d14; color: #fff; border-radius: 4px; padding: 0 3px; font-variant-numeric: tabular-nums; }
.pk-bar { display: block; height: 5px; background: #f6e3da; border-radius: 3px; overflow: hidden; }
.pk-bar i { display: block; height: 100%; background: #a02c20; }
.pk-acts { display: flex; justify-content: flex-end; gap: 6px; margin-top: 4px; }
.pk-off { color: #a08672; font-size: 12.5px; background: #f2ece7; border-radius: 12px; padding: 3px 12px; }
.pk-how { color: #6b5a4c; }
.pk-hint { display: block; padding: 0 12px 8px; color: #8a6a55; font-size: 11.5px; }
.pk-cp.gone .pk-head, .pk-cp.ended .pk-head { background: #9b857a; }
.pk-cp.gone .pk-amt, .pk-cp.ended .pk-amt { color: #9b857a; }
.pk-cp.claimed .pk-head { background: linear-gradient(90deg, #a02c20, #c0392b); }
/* a relay */
.pk-rl-body { display: flex; flex-direction: column; gap: 4px; padding: 9px 12px; }
.pk-rl-when { color: #a02c20; font-weight: 600; }
.pk-goods { display: flex; flex-direction: column; gap: 5px; margin: 4px 0; }
.pk-good { display: flex; align-items: center; gap: 8px; }
.pk-good img { width: 36px; height: 36px; border-radius: 6px; object-fit: cover; flex: none; }
.pk-good .tx { flex: 1; min-width: 0; display: flex; flex-direction: column; overflow-wrap: anywhere; }
.pk-good .tx small { color: #a02c20; }
.pk-step { display: flex; align-items: center; gap: 6px; flex: none; }
.pk-step button { width: 26px; height: 26px; border-radius: 50%; border: 1px solid #a02c20; background: #fff; color: #a02c20; font: inherit; line-height: 1; cursor: pointer; padding: 0; }
.pk-step button:disabled { opacity: .35; cursor: default; }
.pk-step b { min-width: 16px; text-align: center; font-variant-numeric: tabular-nums; }
.pk-rl-count { color: #6b5a4c; }
.pk-rl-list { margin: 2px 0 0; padding-inline-start: 22px; color: #4b3a2e; display: grid; gap: 2px; }
.pk-rl-list li.gone { text-decoration: line-through; color: #a08672; }
.pk-rl-list li.mine { color: #a02c20; }
.pk-rl-more, .pk-rl-note { padding: 0; }
.pk-relay.gone .pk-head, .pk-relay.ended .pk-head { background: #9b857a; }
/* a poll */
.pk-poll { padding: 10px 12px; display: flex; flex-direction: column; gap: 7px; }
.pk-q { display: flex; gap: 6px; align-items: baseline; }
.pk-q b { font-size: 14.5px; }
.pk-tag { flex: none; font-style: normal; font-size: 11px; background: #e8eef9; color: #2f4f8a; border-radius: 4px; padding: 0 5px; }
.pk-opts { display: flex; flex-direction: column; gap: 6px; }
.pk-opt { position: relative; display: flex; align-items: center; gap: 8px; width: 100%; min-height: 36px; padding: 5px 10px; border: 1px solid #ead9cc; border-radius: 8px; background: #fffaf5;
  font: inherit; color: inherit; text-align: start; cursor: pointer; overflow: hidden; }
.pk-opt:disabled { cursor: default; color: inherit; opacity: 1; }
.pk-opt.on { border-color: #a02c20; box-shadow: 0 0 0 1px #a02c20 inset; }
.pk-opt .bar { position: absolute; inset-block: 0; inset-inline-start: 0; background: #fbe7b3; }
.pk-opt.lead .bar { background: #f6d58a; }
.pk-opt img { position: relative; width: 28px; height: 28px; border-radius: 6px; object-fit: cover; }
.pk-opt .tx { position: relative; flex: 1; min-width: 0; overflow-wrap: anywhere; }
.pk-opt .ck { color: #a02c20; margin-inline-start: 4px; }
.pk-opt .n { position: relative; font-weight: 600; font-variant-numeric: tabular-nums; }
.pk-opt .n small { font-weight: 400; color: #6b5a4c; }
.pk-go { align-self: flex-end; }
.pk-foot { display: flex; justify-content: space-between; gap: 8px; color: #8a6a55; font-size: 12px; flex-wrap: wrap; }
.pk-link { align-self: flex-start; border: 0; background: none; color: #a02c20; padding: 0; font: inherit; font-size: 12.5px; cursor: pointer; }
.pk-poll .pk-hint { padding: 0; }
.pk-poll.ended .pk-opt { background: #fbf8f5; }
</style>
