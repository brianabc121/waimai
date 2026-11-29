<script setup lang="ts">
// The two to four sets of models a comparison runs (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.4 step 3):
// each is "understand with … + reply with …" (one tier or several); the first is the baseline.
import { t } from '../../i18n'
import ModelPick from './ModelPick.vue'
import { modelName, tiersOf, type DebugConfig, type ModelsView, type Tier } from './assistModels'

const props = defineProps<{ modelValue: DebugConfig[]; view: ModelsView; row?: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: DebugConfig[]): void; (e: 'read'): void }>()

const copy = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T
function add() {
  const list = props.modelValue, next = copy(list[list.length - 1].models)
  emit('update:modelValue', [...list, { label: String.fromCharCode(65 + list.length), models: next }])
}
function remove(i: number) { emit('update:modelValue', props.modelValue.filter((_, k) => k !== i)) }
function setTiers(c: DebugConfig, n: number) {
  // one tier: every reply with the normal tier's model
  if (n === 1) for (const tr of ['s', 'l'] as Tier[]) c.models.reply[tr] = copy(c.models.reply.m)
  c.models.tiers = n
}
function setReply(c: DebugConfig, tr: Tier, m: string) {
  c.models.reply[tr].model = m
  if (c.models.tiers <= 1) { c.models.reply.s.model = m; c.models.reply.l.model = m }
}
const tierName = (c: DebugConfig, tr: Tier) => (c.models.tiers <= 1 ? t('dbg.cfg_reply') : t('dbg.tier.' + tr))
// what a set is, in one line: "听懂 Haiku 5.5 · 回复 Haiku / Sonnet / Opus"
const summary = (c: DebugConfig) =>
  `${t('dbg.cfg_route')} ${modelName(c.models.route.model)} · ${t('dbg.cfg_reply')} ${tiersOf(c.models).map(tr => modelName(c.models.reply[tr].model)).join(' / ')}`
defineExpose({ summary })
</script>

<template>
  <div class="dbg-cfgs" :class="{ row }" data-testid="dbg-cfgs">
    <div v-for="(c, i) in modelValue" :key="i" class="dbg-cfg" :data-testid="'dbg-cfg-' + i">
      <div class="dbg-cfg-h">
        <b>{{ String.fromCharCode(65 + i) }}</b>
        <input v-model.trim="c.label" class="dbg-cfg-label" maxlength="40" :data-testid="'dbg-cfg-label-' + i" />
        <span v-if="i === 0" class="tag info">{{ t('dbg.base') }}</span>
        <button v-else-if="modelValue.length > 2" type="button" class="btn link small" @click="remove(i)">{{ t('dbg.remove') }}</button>
      </div>
      <div class="dbg-cfg-line"><span>{{ t('dbg.cfg_route') }}</span>
        <ModelPick v-model="c.models.route.model" :view="view" :testid="'dbg-cfg-route-' + i" @read="emit('read')" /></div>
      <div class="dbg-cfg-line"><span></span>
        <span class="am-seg small"><button v-for="n in [1, 2, 3]" :key="n" type="button" :class="{ on: c.models.tiers === n }" @click="setTiers(c, n)">{{ t('am.tiers.' + n) }}</button></span></div>
      <div v-for="tr in tiersOf(c.models)" :key="tr" class="dbg-cfg-line"><span>{{ tierName(c, tr) }}</span>
        <ModelPick :model-value="c.models.reply[tr].model" :view="view" :testid="'dbg-cfg-reply-' + i + '-' + tr" @update:model-value="m => setReply(c, tr, m)" @read="emit('read')" /></div>
    </div>
    <button v-if="modelValue.length < 4" type="button" class="btn link small dbg-cfg-add" data-testid="dbg-cfg-add" @click="add">{{ t('dbg.add_cfg') }}</button>
  </div>
</template>
