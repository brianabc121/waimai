<script setup lang="ts">
// The editor's "区块" tab (docs/STORE_THEME_DESIGN.md §7.3, mockup 05): the
// page's blocks from top to bottom, dragged (or moved with ↑ ↓) into order,
// each turned on or off (the ones the template needs cannot be), opened to
// set it up; a kind the page may have more of can be put in again, and the
// extra ones taken out. locked: a head office's look, whose blocks stay as
// they are; only the store's picks in them (goods, category, picture) change.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import './editor.css'
import type { Channel, ThemeDef, ThemeSection } from '../../types'
import { blockName, sectionName, sectionOptionName, sectionSettingName } from './catalog'
import SettingField from './SettingField.vue'
import type { Stock } from './stock'
import { isPick, maxOf, newSection, sectionDef } from './themeLook'

const props = defineProps<{ def: ThemeDef; sections: ThemeSection[]; channel: Channel; selected: string; stock: Stock | null; locked?: boolean }>()
const emit = defineEmits<{ change: [sections: ThemeSection[]]; select: [id: string] }>()

const kindOf = (s: ThemeSection) => sectionDef(props.def, s.type)
const count = (type: string) => props.sections.filter(s => s.type === type).length
const nameOf = (s: ThemeSection) => blockName(props.def.key, s.type, s.id)
// kinds the page may have one more of
const addable = computed(() => props.locked ? [] : (props.def.sections ?? []).filter(k => count(k.type) < maxOf(k)))

const copy = (): ThemeSection[] => props.sections.map(s => ({ ...s, settings: { ...(s.settings ?? {}) } }))
function move(from: number, to: number) {
  if (to < 0 || to >= props.sections.length || from === to) return
  const l = copy()
  const [s] = l.splice(from, 1)
  l.splice(to, 0, s)
  emit('change', l)
}
function setOn(i: number, on: boolean) {
  const l = copy()
  l[i].off = !on
  emit('change', l)
  if (on) emit('select', l[i].id)
}
function setSetting(i: number, id: string, v: unknown) {
  const l = copy()
  l[i].settings = { ...l[i].settings, [id]: v }
  emit('change', l)
}
// one more of a kind, after the last one of it
function add(type: string) {
  const l = copy()
  const s = newSection(props.def, l, type, props.channel)
  const last = l.map(x => x.type).lastIndexOf(type)
  l.splice(last < 0 ? l.length : last + 1, 0, s)
  emit('change', l)
  emit('select', s.id)
}
function remove(i: number) {
  if (!confirm(t('tm.bk.remove_q', { name: nameOf(props.sections[i]) }))) return
  const l = copy()
  l.splice(i, 1)
  emit('change', l)
  emit('select', '')
}

// ---- dragging ----
const dragging = ref(-1)
const over = ref(-1)
function startDrag(i: number, e: DragEvent) {
  dragging.value = i
  // the whole block goes along under the pointer, not its head alone
  const li = (e.currentTarget as HTMLElement).closest('li')
  if (li && e.dataTransfer) { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setDragImage(li, 12, 12) }
}
function drop(i: number) {
  if (dragging.value >= 0 && !props.locked) move(dragging.value, i)
  dragging.value = over.value = -1
}
</script>

<template>
  <div class="sp">
    <p v-if="!locked" class="small muted" style="margin:0 0 8px">{{ t('tm.bk.hint') }}</p>
    <ol class="sp-list">
      <li v-for="(s, i) in sections" :key="s.id" class="sp-block" :class="{ open: selected === s.id, off: s.off, over: over === i && dragging !== i }"
        :data-block="s.id" @dragover.prevent="over = i" @drop.prevent="drop(i)">
        <!-- only the head is dragged: with the whole block draggable, words in its
             settings could not be picked with the mouse (review 21f1e0c F16-17) -->
        <div class="sp-head row" role="button" tabindex="0" :aria-expanded="selected === s.id" data-test="block-head"
          :draggable="!locked" @dragstart="startDrag(i, $event)" @dragend="dragging = over = -1"
          @click="emit('select', selected === s.id ? '' : s.id)" @keydown.enter.prevent="emit('select', selected === s.id ? '' : s.id)">
          <span v-if="!locked" class="grip" aria-hidden="true">≡</span>
          <b class="grow">{{ nameOf(s) }}</b>
          <span v-if="kindOf(s)?.required" class="small muted lock" data-test="required">🔒 {{ t('tm.bk.required') }}</span>
          <span v-else-if="locked" class="small muted" data-test="block-state">{{ s.off ? t('tm.wd.off') : '' }}</span>
          <input v-else type="checkbox" role="switch" class="tm-switch" :checked="!s.off" :aria-label="t('tm.bk.show', { name: nameOf(s) })" data-test="block-on"
            @click.stop @change="setOn(i, ($event.target as HTMLInputElement).checked)" />
          <template v-if="!locked">
          <button type="button" class="tm-mv" :disabled="i === 0" :aria-label="t('tm.bk.up')" :title="t('tm.bk.up')" data-test="up" @click.stop="move(i, i - 1)"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3v10M3.5 7.5 8 3l4.5 4.5" /></svg></button>
          <button type="button" class="tm-mv" :disabled="i === sections.length - 1" :aria-label="t('tm.bk.down')" :title="t('tm.bk.down')" data-test="down" @click.stop="move(i, i + 1)"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13V3M3.5 8.5 8 13l4.5-4.5" /></svg></button>
          </template>
        </div>
        <div v-if="selected === s.id" class="sp-body">
          <SettingField v-for="st in kindOf(s)?.settings ?? []" :key="st.id" :setting="st" :value="s.settings?.[st.id]"
            :name="sectionSettingName(def.key, s.type, st.id)" :option="o => sectionOptionName(def.key, s.type, st.id, o)" :stock="stock"
            :disabled="locked && !isPick(st)" @set="v => setSetting(i, st.id, v)" />
          <p v-if="!kindOf(s)?.settings.length" class="small muted" style="margin:0">{{ t('tm.bk.no_settings') }}</p>
          <p v-if="s.off" class="small muted" style="margin:0">{{ t('tm.bk.is_off') }}</p>
          <button v-if="count(s.type) > 1 && !locked" type="button" class="btn link small bad-text" data-test="remove" @click="remove(i)">{{ t('tm.bk.remove') }}</button>
        </div>
      </li>
    </ol>
    <div v-if="addable.length" class="row wrap sp-add">
      <span class="small muted">{{ t('tm.bk.add') }}</span>
      <button v-for="k in addable" :key="k.type" type="button" class="btn small" :data-add="k.type" @click="add(k.type)">+ {{ sectionName(def.key, k.type) }}</button>
    </div>
    <p class="small muted note" style="margin:12px 0 0">{{ t('tm.bk.platform') }}</p>
  </div>
</template>

<style scoped>
.sp-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.sp-block { border: 1px solid var(--line); border-radius: 10px; background: #fff; }
.sp-block.open { border-color: #1d6fd8; box-shadow: 0 0 0 1px #1d6fd8; }
.sp-block.off .sp-head b { color: var(--muted); font-weight: 500; }
.sp-block.over { border-style: dashed; border-color: #1d6fd8; }
.sp-head { gap: 6px; padding: 10px 12px; cursor: pointer; }
.grip { color: var(--muted); cursor: grab; font-size: 16px; }
.lock { white-space: nowrap; }
.sp-body { padding: 4px 12px 12px; border-top: 1px solid var(--line); padding-top: 12px; }
.sp-add { gap: 6px; margin-top: 10px; }
.bad-text { color: var(--bad, #b42318); }
.note { background: #fdf6e3; border-radius: 8px; padding: 8px 10px; }
</style>
