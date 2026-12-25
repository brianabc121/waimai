<script setup lang="ts">
// A poll in a group customers made (docs/USER_GROUP_DESIGN.md §11.1, mockup
// 03): its question, the answers (words, or a store or goods with their
// picture), and once the reader voted or it ended, how many chose each; a
// poll that is "公开" names them under the answer. A vote can be changed
// until it ends; its starter, the owner and the admins may end it early.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { CardView } from '../../cards'
import { intlTag, t } from '../../i18n'
import { POLL_NAMES, type OwnPoll, type OwnPollOption } from '../../ownPolls'
// the look of a poll (.pk-poll) is PerkCard.vue's: a group's bubble loads both

const props = defineProps<{ p: OwnPoll; busy?: boolean }>()
// due: its time came while the page was open (read it again)
const emit = defineEmits<{ vote: [choices: number[]]; end: []; go: [v: CardView]; due: [] }>()

const picks = ref<number[]>([])
const changing = ref(false)
const open = computed(() => props.p.state === 'open')
const voted = computed(() => !!props.p.voted?.length)
const canVote = computed(() => open.value && (!voted.value || changing.value))
const shown = computed(() => !!props.p.counts && !canVote.value)
const most = computed(() => Math.max(0, ...props.p.options.map(o => o.count)))
const pct = (n: number) => props.p.voters ? Math.round(100 * n / props.p.voters) : 0
const mine = (i: number) => (props.p.voted ?? []).includes(i)
const pic = (o: OwnPollOption) => o.card?.pic || o.card?.logo || ''

function choose(i: number) {
  if (!canVote.value || props.busy) return
  if (!props.p.multi) { vote([i]); return }
  picks.value = picks.value.includes(i) ? picks.value.filter(x => x !== i) : [...picks.value, i]
}
function sendVotes() { if (picks.value.length && !props.busy) vote([...picks.value].sort((a, b) => a - b)) }
function change() { changing.value = true; picks.value = [...(props.p.voted ?? [])] }
function stay() { changing.value = false; picks.value = [] }
// the vote on its way. Kept as it was before counts as changed all the same:
// the votes are then the ones already there, nothing on the card moves, and
// it stayed in "改投" without the results (review d70f746 F21-4)
let sent = ''
function vote(choices: number[]) { sent = choices.join(','); emit('vote', choices) }
watch(() => props.busy, on => {
  if (on || !sent) return
  if (sent === (props.p.voted ?? []).join(',')) stay()
  sent = ''
})
watch(() => (props.p.voted ?? []).join(','), stay)
watch(open, on => { if (!on) changing.value = false })

// who chose an answer: the first few, the rest on a tap
const wide = ref<number[]>([])
const names = (o: OwnPollOption, i: number) => (o.who ?? []).slice(0, wide.value.includes(i) ? undefined : POLL_NAMES).map(w => w.name).join('、')
const rest = (o: OwnPollOption, i: number) => o.count - (wide.value.includes(i) ? (o.who ?? []).length : Math.min((o.who ?? []).length, POLL_NAMES))
function widen(i: number) { wide.value = wide.value.includes(i) ? wide.value.filter(x => x !== i) : [...wide.value, i] }

const when = (at: string) => new Date(at).toLocaleString(intlTag(), { month: 'numeric', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' })
function end() { if (!props.busy && window.confirm(t('ug.pl.end_ask'))) emit('end') }

// its time comes while the page is open
let timer = 0
watch(open, on => {
  clearInterval(timer)
  if (on) timer = window.setInterval(() => { if (Date.parse(props.p.ends_at) <= Date.now()) { clearInterval(timer); emit('due') } }, 15000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <div class="pk pk-poll opl" :class="{ ended: !open }" data-testid="own-poll" :data-id="p.id" :data-state="p.state" :data-voted="voted || null">
    <div class="pk-q"><i class="pk-tag">{{ t('grp.pk.poll') }}</i><i v-if="p.named" class="pk-tag opl-named" data-testid="own-poll-named">{{ t('ug.pl.named') }}</i><b data-testid="own-poll-q">{{ p.question }}</b></div>
    <div class="pk-opts">
      <div v-for="(o, i) in p.options" :key="i" class="opl-opt">
        <div class="opl-row">
          <button type="button" class="pk-opt" :class="{ on: canVote ? picks.includes(i) : mine(i), lead: shown && most > 0 && o.count === most }"
            :disabled="!canVote || busy" data-testid="own-poll-option" :data-on="(canVote ? picks.includes(i) : mine(i)) || null" @click.stop="choose(i)">
            <span v-if="shown" class="bar" :style="{ width: pct(o.count) + '%' }"></span>
            <img v-if="pic(o)" :src="pic(o)" alt="" loading="lazy" />
            <span class="tx">{{ o.text }}<b v-if="mine(i) && !canVote" class="ck">✓</b></span>
            <span v-if="shown" class="n" data-testid="own-poll-count">{{ o.count }}</span>
          </button>
          <button v-if="o.card" type="button" class="opl-go" :aria-label="t('ug.pl.open_card') + ' ' + o.text" data-testid="own-poll-go" @click.stop="emit('go', o.card)">{{ t('ug.pl.open_card') }} ›</button>
        </div>
        <button v-if="shown && p.named && o.who?.length" type="button" class="opl-who" data-testid="own-poll-who" @click.stop="widen(i)">
          {{ names(o, i) }}<template v-if="rest(o, i) > 0"> {{ t('ug.pl.more_who', { n: rest(o, i) }) }}</template></button>
      </div>
    </div>
    <button v-if="canVote && p.multi" type="button" class="btn small primary pk-go" :disabled="!picks.length || busy" data-testid="own-poll-vote" @click.stop="sendVotes">{{ t('grp.pk.vote') }}</button>
    <div class="pk-foot" data-testid="own-poll-foot">
      <span>{{ t('grp.pk.voters', { n: p.voters }) }} · {{ t(p.multi ? 'grp.pk.multi' : 'grp.pk.single') }}<template v-if="!p.named"> · {{ t('grp.pk.anon') }}</template></span>
      <span>{{ open ? t('grp.pk.until', { t: when(p.ends_at) }) : t('grp.pk.poll_ended') }}</span>
    </div>
    <small v-if="!open && p.ended_by" class="pk-hint" data-testid="own-poll-ended-by">{{ t(p.ended_by === 'starter' ? 'ug.pl.ended_starter' : 'ug.pl.ended_keeper') }}</small>
    <small v-else-if="open && !voted" class="pk-hint">{{ t(p.named ? 'ug.pl.see_after_named' : 'ug.pl.see_after') }}</small>
    <div v-if="open && (voted || p.can_end)" class="opl-links">
      <button v-if="voted && !changing" type="button" class="pk-link" data-testid="own-poll-change" @click.stop="change">{{ t('ug.pl.change') }}</button>
      <button v-else-if="voted" type="button" class="pk-link" :disabled="busy" data-testid="own-poll-stay" @click.stop="stay">{{ t('cancel') }}</button>
      <button v-if="p.can_end" type="button" class="pk-link" data-testid="own-poll-end" @click.stop="end">{{ t('grp.pk.end_poll') }}</button>
    </div>
  </div>
</template>

<style>
.opl-named { background: var(--gold-soft, #fbe7b3); color: #8a5a00; }
.opl-opt { display: flex; flex-direction: column; gap: 2px; }
.opl-row { display: flex; align-items: center; gap: 6px; }
.opl-row .pk-opt { flex: 1; min-width: 0; }
.opl-go { flex: none; border: 0; background: none; padding: 4px 0; font: inherit; font-size: 12.5px; color: var(--red, #a02c20); cursor: pointer; white-space: nowrap; }
.opl-who { border: 0; background: none; padding: 0 4px; font: inherit; font-size: 11.5px; line-height: 1.4; color: #8a6a55; text-align: start; cursor: pointer; overflow-wrap: anywhere; }
.opl-links { display: flex; gap: 16px; flex-wrap: wrap; }
</style>
