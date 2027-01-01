<script setup lang="ts">
// This screen's settings (docs/KITCHEN_SCREEN_DESIGN.md §11): what the
// screen does and which stations it shows, then how it looks; kept on the
// device, each change at once. The cooking target is the store's, shown here.
// How to set up the screens and which to buy (§12) at the foot.
import { computed, ref } from 'vue'
import { locale, pick as pickName, t } from '../../i18n'
import type { Station } from '../../types'
import { darkOn, type KsSettings, type StationPick } from '../../kitchenScreen'
import './ksStrings'
import { canSpeak, say, unlockVoice } from './ksVoice'

const props = defineProps<{ set: KsSettings; target: number; stations: Station[]; pick: StationPick }>()
const emit = defineEmits<{ close: []; back: []; pick: [v: StationPick] }>()
// a station in or out of what the screen shows; none left is all of them
function toggle(v: number | null) {
  const now = props.pick === 'all' ? [] : props.pick
  const next = now.includes(v) ? now.filter(x => x !== v) : [...now, v]
  emit('pick', next.length ? next : 'all')
}
const on = (v: number | null) => props.pick !== 'all' && props.pick.includes(v)
// the open ones, and a closed one this screen still shows, to take it out (review 1184f67 F32-27)
const offered = computed(() => props.stations.filter(x => x.active || on(x.id)))
const full = ref(!!document.fullscreenElement)
async function toggleFull() {
  try {
    if (document.fullscreenElement) await document.exitFullscreen(); else await document.documentElement.requestFullscreen()
  } catch { /* the browser said no */ }
  full.value = !!document.fullscreenElement
}
const s = props.set
// 试听: what a new delivery sounds like on this device (KS22)
const voiceOk = canSpeak()
const mute = ref(false)
const tryVoice = () => { mute.value = !say(t('ks.v.new', { kind: t('delivery'), no: t('ks.v.no', { n: 12 }) }), locale.value) }
</script>

<template>
  <div class="ks-mask" data-testid="ks-settings" @click.self="emit('close')">
    <div class="ks-sheet">
      <div class="ks-sh"><b>{{ t('ks.set') }}</b><button class="ks-x" :aria-label="t('close')" data-act="close" @click="emit('close')">×</button></div>
      <p class="ks-hint">{{ t('ks.s.hint') }}</p>
      <div class="ks-row"><span>{{ t('ks.s.kind') }}</span>
        <div class="ks-kinds" data-set="kind">
          <button v-for="k in (['all', 'cook', 'expo'] as const)" :key="k" :class="{ on: s.kind === k }" :data-v="k" @click="s.kind = k; s.theme = 'auto'">
            <b>{{ { all: '🍳', cook: '🔥', expo: '📦' }[k] }} {{ t('ks.k.' + k) }}</b><small>{{ t('ks.k.' + k + '_h') }}</small></button>
        </div></div>
      <div v-if="stations.length && s.kind !== 'expo'" class="ks-row"><span>{{ t('ks.s.sts') }}</span>
        <div class="ks-seg" data-set="stations">
          <button :class="{ on: pick === 'all' }" data-v="all" @click="emit('pick', 'all')">{{ t('ks.all_s') }}</button>
          <button v-for="st in offered" :key="st.id" :class="{ on: on(st.id) }" :data-v="st.id" @click="toggle(st.id)">{{ pickName(st.name, st.name_en) }}<template v-if="!st.active"> ({{ t('disabled') }})</template></button>
          <button :class="{ on: on(null) }" data-v="none" @click="toggle(null)">{{ t('ks.s.sts_none') }}</button>
        </div>
        <small class="ks-hint">{{ t('ks.s.sts_hint') }}</small></div>
      <div class="ks-row"><span>{{ t('ks.s.font') }}</span>
        <div class="ks-seg" data-set="font"><button v-for="f in (['m', 'l', 'xl'] as const)" :key="f" :class="{ on: s.font === f }" :data-v="f" @click="s.font = f">{{ t('ks.s.font_' + f) }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.cols') }}</span>
        <div class="ks-seg" data-set="cols"><button v-for="c in [0, 3, 4, 5, 6]" :key="c" :class="{ on: s.cols === c }" :data-v="c" @click="s.cols = c">{{ c ? c : t('ks.s.auto') }}</button></div></div>
      <div class="ks-row"><span>{{ t('ks.s.theme') }}</span>
        <div class="ks-seg" data-set="theme"><button :class="{ on: !darkOn(s) }" data-v="light" @click="s.theme = 'light'">{{ t('ks.s.light') }}</button><button :class="{ on: darkOn(s) }" data-v="dark" @click="s.theme = 'dark'">{{ t('ks.s.dark') }}</button></div></div>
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
      <div class="ks-row"><span>{{ t('ks.s.voice') }}</span>
        <div v-if="voiceOk" class="ks-seg" data-set="voice"><button :class="{ on: !s.voice }" data-v="0" @click="s.voice = false">{{ t('ks.s.voice_off') }}</button><button :class="{ on: s.voice }" data-v="1" @click="s.voice = true; unlockVoice()">{{ t('ks.s.voice_on') }}</button>
          <button class="ks-try" data-act="voice-try" @click="tryVoice">🔊 {{ t('ks.s.voice_try') }}</button></div>
        <span v-else class="ks-hint">{{ t('ks.s.voice_none') }}</span></div>
      <p v-if="mute" class="ks-hint bad" data-testid="ks-mute">{{ t('ks.s.voice_lack') }}</p>
      <p v-if="voiceOk" class="ks-hint">{{ t('ks.s.voice_h') }}</p>
      <p class="ks-hint">{{ t('ks.s.target', { n: target }) }}</p>
      <div class="ks-foot">
        <button class="ks-btn" data-act="full" @click="toggleFull">⛶ {{ t('ks.s.full') }}</button>
        <button class="ks-btn" data-act="back" data-testid="ks-back" @click="emit('back')">← {{ t('ks.s.back') }}</button>
      </div>
      <div class="ks-tips" data-testid="ks-hw">
        <b>{{ t('ks.hw.t') }}</b>
        <ul><li v-for="n in 4" :key="n">{{ t('ks.hw.' + n) }}</li></ul>
        <b>{{ t('ks.hw.h') }}</b>
        <p>{{ t('ks.hw.text') }}</p>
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
.ks-hint.bad { color: #b42318; font-weight: 600; }
.ks-row { display: grid; gap: 6px; }
.ks-row > span { font-weight: 700; }
.ks-seg { display: flex; flex-wrap: wrap; gap: 6px; }
.ks-seg button { border: 1px solid #d8ccbd; background: #fff; color: inherit; border-radius: 999px; padding: 7px 14px; font: inherit; font-weight: 600; cursor: pointer; }
.ks-seg button.on { background: #1d232b; border-color: #1d232b; color: #fff; }
.ks-seg .ks-try { margin-inline-start: 6px; }
.ks-checks { display: flex; flex-wrap: wrap; gap: 8px 18px; }
.ks-checks label { display: inline-flex; align-items: center; gap: 6px; }
.ks-kinds { display: grid; gap: 6px; }
.ks-kinds button { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; border: 1px solid #d8ccbd; background: #fff; color: inherit; border-radius: 10px; padding: 8px 12px; font: inherit; cursor: pointer; }
.ks-kinds button.on { border: 2px solid #a32a1e; background: #fdf1ee; color: #a32a1e; }
.ks-kinds small { color: #7a6d60; font-size: 13px; }
.ks-tips { border-top: 1px solid #eadfd2; padding-top: 12px; font-size: 14px; line-height: 1.55; color: #4a3d31; }
.ks-tips ul { margin: 6px 0 10px; padding-inline-start: 18px; }
.ks-tips p { margin: 6px 0 0; }
.ks-foot { display: flex; flex-wrap: wrap; gap: 8px; }
.ks-btn { border: 1px solid #cdbfae; background: #fff; color: #2b2017; border-radius: 10px; padding: 9px 14px; font: inherit; font-weight: 700; cursor: pointer; }
</style>
