<script setup lang="ts">
// A model for one step (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.2): the built-in Claude
// models with their list prices, the relay's own list as last read, or a typed name.
import { computed, onBeforeUnmount, ref } from 'vue'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import { modelName, modelTone, type ModelsView } from './assistModels'

const props = defineProps<{ modelValue: string; view: ModelsView; allowEmpty?: boolean; emptyLabel?: string; testid?: string }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void; (e: 'read'): void }>()

const open = ref(false), typed = ref(''), root = ref<HTMLElement | null>(null)
const builtin = computed(() => props.view.builtin.map(b => b.model))
const relay = computed(() => props.view.relay.filter(m => !builtin.value.includes(m)))
const priced = (m: string) => !!props.view.prices[m] || builtin.value.includes(m) || m.startsWith('stub')
const usd = (n: number) => '$' + (n < 1 ? n.toFixed(2) : String(+n.toFixed(2)))
const label = computed(() => (props.modelValue ? modelName(props.modelValue) : props.emptyLabel ?? '—'))

function pick(m: string) { emit('update:modelValue', m); open.value = false; typed.value = '' }
function useTyped() { const m = typed.value.trim(); if (m) pick(m) }
function toggle() {
  open.value = !open.value
  if (open.value) setTimeout(() => document.addEventListener('click', away), 0)
}
function away(e: MouseEvent) {
  if (root.value && !root.value.contains(e.target as Node)) { open.value = false; document.removeEventListener('click', away) }
}
onBeforeUnmount(() => document.removeEventListener('click', away))
</script>

<template>
  <div ref="root" class="mp">
    <button type="button" class="mp-btn" :class="{ on: open }" :data-testid="testid" :title="modelValue" @click="toggle">
      <span class="mp-chip" :class="'t-' + modelTone(modelValue)">{{ label }}</span><i>▾</i>
    </button>
    <div v-if="open" class="mp-pop" :data-testid="testid ? testid + '-pop' : undefined">
      <div class="mp-h">{{ t('am.pick.builtin') }}</div>
      <button v-if="allowEmpty" type="button" class="mp-opt" :class="{ on: !modelValue }" @click="pick('')"><span>{{ emptyLabel }}</span></button>
      <button v-for="b in view.builtin" :key="b.model" type="button" class="mp-opt" :class="{ on: b.model === modelValue }" :data-model="b.model" @click="pick(b.model)">
        <span class="mono">{{ b.model }}</span><small>{{ usd(b.price.in) }} / {{ usd(b.price.out) }}</small></button>
      <div class="mp-h row between">
        <span>{{ view.service.checked_at ? t('am.pick.relay', { d: fmtDateTime(view.service.checked_at) }) : t('am.pick.relay_never') }}</span>
        <button v-if="view.service.on" type="button" class="btn link small" @click="emit('read')">{{ t('am.pick.read') }}</button>
      </div>
      <button v-for="m in relay" :key="m" type="button" class="mp-opt" :class="{ on: m === modelValue }" :data-model="m" @click="pick(m)">
        <span class="mono">{{ m }}</span><small class="tag" :class="priced(m) ? 'ok' : ''">{{ t(priced(m) ? 'am.priced' : 'am.unpriced') }}</small></button>
      <div class="mp-h">{{ t('am.pick.typed') }}</div>
      <form class="mp-typed" @submit.prevent="useTyped">
        <input v-model="typed" spellcheck="false" maxlength="100" :placeholder="t('am.pick.typed_ph')" data-testid="mp-typed" />
        <button class="btn small" :disabled="!typed.trim()" data-testid="mp-use">{{ t('am.pick.use') }}</button>
      </form>
      <p v-if="view.service.protocol === 'openai'" class="mp-note">{{ t('am.pick.openai') }}</p>
    </div>
  </div>
</template>

<style>
.mp { position: relative; display: inline-block; }
.mp-btn { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 4px 8px; cursor: pointer; min-height: 32px; }
.mp-btn.on { border-color: var(--brand); box-shadow: 0 0 0 2px rgba(241, 90, 36, .15); }
.mp-btn i { font-style: normal; color: var(--muted); font-size: 11px; }
.mp-chip { padding: 2px 8px; border-radius: 6px; font-weight: 600; font-size: 13px; background: #eef1f4; color: #333; max-width: 190px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mp-chip.t-haiku { background: #e6f6ec; color: #17803d; } .mp-chip.t-sonnet { background: #e8f0fe; color: #1a56c4; }
.mp-chip.t-opus { background: #f1e9fe; color: #6d32c9; } .mp-chip.t-fable { background: #fff1e0; color: #a2570a; } .mp-chip.t-stub { background: #f3f3f3; color: #666; }
.mp-pop { position: absolute; z-index: 30; top: calc(100% + 4px); inset-inline-start: 0; width: 380px; max-width: calc(100vw - 32px); background: #fff; border: 1px solid var(--line);
  border-radius: 10px; box-shadow: 0 10px 30px rgba(0, 0, 0, .14); padding: 6px 0; max-height: 440px; overflow-y: auto; }
.mp-h { font-size: 12px; color: var(--muted); padding: 8px 12px 4px; border-top: 1px solid var(--line); } .mp-h:first-child { border-top: 0; }
.mp-opt { display: flex; justify-content: space-between; align-items: center; gap: 10px; width: 100%; padding: 7px 12px; border: 0; background: none; cursor: pointer; text-align: start; font-size: 14px; }
.mp-opt:hover, .mp-opt.on { background: #fff3ec; } .mp-opt.on .mono { color: var(--brand); font-weight: 600; }
.mp-opt small { color: var(--muted); white-space: nowrap; }
.mp-typed { display: flex; gap: 6px; padding: 4px 12px 6px; } .mp-typed input { flex: 1; min-width: 0; }
.mp-note { margin: 4px 12px 6px; font-size: 12.5px; color: #a2570a; }
</style>
