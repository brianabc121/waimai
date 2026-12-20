<script setup lang="ts">
// The editor's "文字" tab (docs/STORE_THEME_DESIGN.md §7.3): every line of
// words the owner may write on this page, the page's and each block's, in
// one place. Written in one language; empty is the template's own words.
// Once published they are translated like the store's other texts
// (docs/I18N_SIMPLE_DESIGN.md), and "多语言" shows and changes them.
import { computed } from 'vue'
import { t } from '../../i18n'
import type { Channel, ThemeDef, ThemeLook, ThemeSetting } from '../../types'
import LangsButton from '../LangsButton.vue'
import { blockName, sectionSettingName, settingName } from './catalog'
import SettingField from './SettingField.vue'
import { sectionDef } from './themeLook'

const props = defineProps<{ def: ThemeDef; look: ThemeLook; channel: Channel; base: string; scope: string; title: string }>()
// show: the block whose words are being written (shown in the preview)
const emit = defineEmits<{ page: [id: string, value: unknown]; block: [index: number, id: string, value: unknown]; show: [id: string] }>()

const wordy = (s: ThemeSetting) => s.type === 'text' || s.type === 'textarea'
interface Line { place: string; label: string; setting: ThemeSetting; value: unknown; block: number; off: boolean }
const lines = computed<Line[]>(() => {
  const out: Line[] = props.def.settings.filter(wordy).map(s => ({ place: s.id, label: settingName(props.def.key, s.id), setting: s,
    value: props.look.settings?.[s.id], block: -1, off: false }))
  props.look.sections.forEach((b, i) => {
    for (const s of sectionDef(props.def, b.type)?.settings.filter(wordy) ?? []) {
      out.push({ place: `${b.id}.${s.id}`, label: `${blockName(props.def.key, b.type, b.id)} · ${sectionSettingName(props.def.key, b.type, s.id)}`,
        setting: s, value: b.settings?.[s.id], block: i, off: !!b.off })
    }
  })
  return out
})
// what the languages window calls each line
const labels = computed(() => Object.fromEntries(lines.value.map(l => [l.place, l.label])))
function set(l: Line, v: unknown) {
  if (l.block < 0) emit('page', l.setting.id, v)
  else emit('block', l.block, l.setting.id, v)
}
</script>

<template>
  <div class="wp">
    <div class="row" style="gap:8px;align-items:flex-start">
      <p class="small muted grow" style="margin:0">{{ t('tm.wd.hint') }}</p>
      <LangsButton small :base="base" :scope="scope" :name="title" :labels="labels" />
    </div>
    <div v-for="l in lines" :key="l.place" class="wp-line" :class="{ off: l.off }" :data-place="l.place"
      @focusin="emit('show', l.block < 0 ? '' : look.sections[l.block].id)">
      <SettingField :setting="l.setting" :value="l.value" :name="l.off ? `${l.label} (${t('tm.wd.off')})` : l.label" :option="o => o" :stock="null" @set="v => set(l, v)" />
    </div>
    <p class="small muted note" style="margin:0">{{ t('tm.wd.later') }}</p>
  </div>
</template>

<style scoped>
.wp { display: flex; flex-direction: column; gap: 4px; }
.wp-line.off { opacity: .7; }
.note { background: #fdf6e3; border-radius: 8px; padding: 8px 10px; }
</style>
