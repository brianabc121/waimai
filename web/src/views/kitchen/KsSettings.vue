<script setup lang="ts">
// This screen's settings (docs/KITCHEN_SCREEN_DESIGN.md §11): kept on the
// device, each change at once. The cooking target is the store's, shown here.
import { ref } from 'vue'
import { t } from '../../i18n'
import type { KsSettings } from '../../kitchenScreen'
import './ksStrings'

const props = defineProps<{ set: KsSettings; target: number }>()
const emit = defineEmits<{ close: []; back: [] }>()
const full = ref(!!document.fullscreenElement)
async function toggleFull() {
  try {
    if (document.fullscreenElement) await document.exitFullscreen(); else await document.documentElement.requestFullscreen()
  } catch { /* the browser said no */ }
  full.value = !!document.fullscreenElement
}
const s = props.set
</script>

<template>
  <div class="ks-mask" data-testid="ks-settings" @click.self="emit('close')">
    <div class="ks-sheet">
      <div class="ks-sh"><b>{{ t('ks.set') }}</b><button class="ks-x" :aria-label="t('close')" data-act="close" @click="emit('close')">×</button></div>
      <p class="ks-hint">{{ t('ks.s.hint') }}</p>
      <div class="ks-row"><span>{{ t('ks.s.font') }}</span>
        <div class="ks-seg" data-set="font"><button v-for="f in (['m', 'l', 'xl'] as const)" :key="f" :class="{ on: s.font === f }" :data-v="f" @click="s.font = f">{{ t('ks.s.font_' + f) }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.cols') }}</span>
        <div class="ks-seg" data-set="cols"><button v-for="c in [0, 3, 4, 5, 6]" :key="c" :class="{ on: s.cols === c }" :data-v="c" @click="s.cols = c">{{ c ? c : t('ks.s.auto') }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.theme') }}</span>
        <div class="ks-seg" data-set="theme"><button :class="{ on: s.theme !== 'dark' }" data-v="light" @click="s.theme = 'light'">{{ t('ks.s.light') }}</button><button :class="{ on: s.theme === 'dark' }" data-v="dark" @click="s.theme = 'dark'">{{ t('ks.s.dark') }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.names') }}</span>
        <div class="ks-seg" data-set="names"><button :class="{ on: s.names === 'one' }" data-v="one" @click="s.names = 'one'">{{ t('ks.s.names_one') }}</button><button :class="{ on: s.names === 'two' }" data-v="two" @click="s.names = 'two'">{{ t('ks.s.names_two') }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.taps') }}</span>
        <div class="ks-seg" data-set="taps"><button :class="{ on: s.taps === 1 }" data-v="1" @click="s.taps = 1">{{ t('ks.s.taps_1') }}</button><button :class="{ on: s.taps === 2 }" data-v="2" @click="s.taps = 2">{{ t('ks.s.taps_2') }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.sound') }}</span>
        <div class="ks-checks">
          <label><input v-model="s.fresh" type="checkbox" data-set="fresh" /> {{ t('ks.s.fresh') }}</label>
          <label><input v-model="s.rush" type="checkbox" data-set="rush" /> {{ t('ks.s.rush') }}</label>
          <label><input v-model="s.void" type="checkbox" data-set="void" /> {{ t('ks.s.void') }}</label>
        </div></div>
      <p class="ks-hint">{{ t('ks.s.target', { n: target }) }}</p>
      <div class="ks-foot">
        <button class="ks-btn" data-act="full" @click="toggleFull">⛶ {{ t('ks.s.full') }}</button>
        <button class="ks-btn" data-act="back" data-testid="ks-back" @click="emit('back')">← {{ t('ks.s.back') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ks-mask { position: fixed; inset: 0; z-index: 40; background: rgba(0, 0, 0, .35); display: flex; justify-content: flex-end; }
.ks-sheet { width: min(460px, 100vw); height: 100%; overflow-y: auto; background: #fff; color: #2b2017; padding: 16px 18px; display: grid; align-content: start; gap: 14px; font-size: 16px; }
.ks-sh { display: flex; align-items: center; justify-content: space-between; font-size: 19px; }
.ks-x { border: 0; background: none; font-size: 26px; line-height: 1; cursor: pointer; color: inherit; }
.ks-hint { margin: 0; color: #7a6d60; font-size: 14px; line-height: 1.5; }
.ks-row { display: grid; gap: 6px; }
.ks-row > span { font-weight: 700; }
.ks-seg { display: flex; flex-wrap: wrap; gap: 6px; }
.ks-seg button { border: 1px solid #d8ccbd; background: #fff; color: inherit; border-radius: 999px; padding: 7px 14px; font: inherit; font-weight: 600; cursor: pointer; }
.ks-seg button.on { background: #1d232b; border-color: #1d232b; color: #fff; }
.ks-checks { display: flex; flex-wrap: wrap; gap: 8px 18px; }
.ks-checks label { display: inline-flex; align-items: center; gap: 6px; }
.ks-foot { display: flex; flex-wrap: wrap; gap: 8px; }
.ks-btn { border: 1px solid #cdbfae; background: #fff; color: #2b2017; border-radius: 10px; padding: 9px 14px; font: inherit; font-weight: 700; cursor: pointer; }
</style>
