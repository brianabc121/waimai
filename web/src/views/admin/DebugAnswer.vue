<script setup lang="ts">
// One configuration's answer on the debug page (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.4):
// what was understood, the reply, the code's checks, the tokens and the cost, and a rating.
// Blind: the model names stay hidden until it is rated.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { intentName } from '../../assist'
import { label as textOf, usd, tokens } from './aiUsage'
import { ms } from './util'
import { modelName, modelTone, tierText, type DebugResult } from './assistModels'
import AssistCards from '../chat/AssistCards.vue'

const props = defineProps<{ r: DebugResult; letter: string; label: string; base?: boolean; hidden?: boolean; support?: boolean; showCalls?: boolean }>()
const emit = defineEmits<{ (e: 'rate', rating: string, note: string): void }>()

const note = ref(props.r.rating_note || '')
watch(() => props.r.rating_note, v => { note.value = v || '' })
const routeModel = computed(() => props.r.calls.find(c => c.step === 'route')?.model ?? '')
const replyModel = computed(() => [...props.r.calls].reverse().find(c => c.step === 'reply')?.model ?? '')
const route = computed(() => props.r.route)
const understood = computed(() => {
  const x = route.value
  if (!x) return ''
  const parts = [x.intent ? intentName(x.intent) : '']
  const look = [...(x.products.length ? [t('dbg.lk.products', { n: x.products.length })] : []), ...(x.orders.length ? [t('dbg.lk.orders')] : []),
    ...(x.faq.length ? [t('dbg.lk.faq')] : []), ...(x.offers ? [t('dbg.lk.offers', { n: props.r.lookup?.offers?.length ?? 0 })] : [])]
  if (look.length) parts.push(look.join(t('dbg.and')))
  if (x.difficulty) parts.push(t('dbg.difficulty', { d: textOf('dbg.diff.', x.difficulty) }))
  return parts.filter(Boolean).join(' · ')
})
type Line = { ok: boolean; text: string }
const checks = computed<Line[]>(() => {
  const c = props.r.checks, out: Line[] = []
  if (props.r.stage === 'gate' || (!props.r.reply && !props.r.handed)) return out
  out.push(c.money ? { ok: false, text: t('dbg.bad.money') } : { ok: true, text: t('dbg.ok.money') })
  out.push(c.promise ? { ok: false, text: t('dbg.bad.promise') } : { ok: true, text: t('dbg.ok.promise') })
  for (const k of ['missed', 'kept', 'src_bad', 'route', 'must_not', 'intent'] as const) if (c[k]) out.push({ ok: false, text: t('dbg.bad.' + k) })
  return out
})
const rates = ['good', 'ok', 'bad'] as const
function rate(v: string) { emit('rate', props.r.rating === v ? '' : v, note.value) }
</script>

<template>
  <div class="dbg-ans" :class="{ base }" :data-testid="'dbg-ans-' + letter" :data-cfg="hidden ? undefined : r.cfg">
    <div class="dbg-ans-h">
      <b>{{ letter }}</b>
      <template v-if="!hidden"><span class="dbg-label">{{ label }}</span><span v-if="base" class="tag info">{{ t('dbg.base') }}</span></template>
    </div>

    <template v-if="r.stage === 'gate'"><p class="dbg-gate" data-testid="dbg-gate">{{ t('dbg.gate') }}</p></template>
    <template v-else>
      <div v-if="r.route || !r.route_ok" class="dbg-sec">
        <small>{{ t('dbg.understood') }}<template v-if="!hidden && routeModel"> · <span class="mp-chip" :class="'t-' + modelTone(routeModel)">{{ modelName(routeModel) }}</span></template></small>
        <p v-if="!r.route_ok" class="dbg-warn">⚠ {{ t('dbg.route_bad') }}</p>
        <p v-else>{{ understood || '—' }}</p>
      </div>
      <div class="dbg-sec">
        <small>{{ t('dbg.reply') }}<template v-if="!support || r.tier"> · {{ tierText(r.tier, r.tier_why) }}</template>
          <template v-if="!hidden && replyModel"> · <span class="mp-chip" :class="'t-' + modelTone(replyModel)">{{ modelName(replyModel) }}</span></template></small>
        <div v-if="r.reply" class="dbg-bub" data-testid="dbg-reply">{{ r.reply }}</div>
        <p v-if="r.handed" class="dbg-handed" data-testid="dbg-handed">{{ t('dbg.handed', { r: t('ast.r.' + r.handed) }) }}</p>
        <AssistCards v-if="r.cards?.length" :cards="r.cards" />
        <p v-if="r.mentioned" class="small" data-testid="dbg-mentioned">{{ t('dbg.mentioned', { t: r.mentioned }) }}</p>
        <p v-if="r.rewritten" class="dbg-warn">{{ t('dbg.rewritten', { r: textOf('dbg.bad.', r.checks.held ?? '') }) }}</p>
        <p v-if="r.error" class="dbg-warn mono small">{{ r.error }}</p>
      </div>
      <div v-if="r.fields.length" class="dbg-sec">
        <small>{{ t('dbg.fields') }}</small>
        <div v-for="f in r.fields" :key="f.key" class="small"><span class="muted">{{ f.label || f.key }}：</span>{{ f.value }}
          <em v-if="!f.verified" class="bad-text"> · {{ t('dbg.bad.src_bad') }}</em></div>
      </div>
      <div v-if="checks.length" class="dbg-sec" data-testid="dbg-checks">
        <small>{{ t('dbg.checks') }}</small>
        <div v-for="(c, i) in checks" :key="i" class="dbg-check" :class="c.ok ? 'ok' : 'bad'">{{ c.ok ? '✓' : '×' }} {{ c.text }}</div>
      </div>
    </template>

    <div class="dbg-nums">
      <span>{{ t('dbg.in') }} <b>{{ tokens(r.in) }}</b></span><span>{{ t('dbg.out') }} <b>{{ tokens(r.out) }}</b></span>
      <span>{{ t('dbg.cache') }} <b>{{ r.cache_read ? tokens(r.cache_read) : '—' }}</b></span><span>{{ t('dbg.took') }} <b>{{ ms(r.ms) }}</b></span>
      <span>{{ t('dbg.cost') }} <b>{{ r.priced ? usd(r.cost_usd ?? 0) : t('dbg.unpriced') }}</b></span>
      <span v-if="r.judge != null">{{ t('dbg.t.judge') }} <b>{{ r.judge }}</b></span>
    </div>
    <p v-if="r.judge_note" class="small muted">{{ r.judge_note }}</p>
    <table v-if="showCalls && r.calls.length" class="data dbg-calls">
      <tbody><tr v-for="(c, i) in r.calls" :key="i"><td>{{ textOf('ai.step.', c.step) }}<template v-if="c.tier"> · {{ t('dbg.tier.' + c.tier) }}</template></td>
        <td class="mono">{{ hidden ? '•••' : c.model }}</td><td class="right num">{{ tokens(c.in) }} / {{ tokens(c.out) }}</td><td class="right num">{{ ms(c.ms) }}</td>
        <td class="right num">{{ c.cost_usd == null ? t('dbg.unpriced') : usd(c.cost_usd) }}</td></tr></tbody>
    </table>

    <div class="dbg-sec">
      <small>{{ t('dbg.rate') }}</small>
      <div class="dbg-rates">
        <button v-for="v in rates" :key="v" type="button" :class="{ on: r.rating === v, [v]: true }" :data-testid="'dbg-rate-' + v" @click="rate(v)">{{ t('dbg.r.' + v) }}</button>
      </div>
      <input v-if="r.rating" v-model="note" class="dbg-note" maxlength="300" :placeholder="t('dbg.rate_note')" @change="emit('rate', r.rating!, note)" />
    </div>
  </div>
</template>
