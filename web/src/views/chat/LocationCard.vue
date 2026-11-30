<script setup lang="ts">
// A location in a conversation (docs/CARD_MESSAGE_DESIGN.md §9.3): a small
// map that does not move, the place's name, its address, the note, and
// "13:42 的位置". Once cleared (30 days on) it only says one was sent.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { mapsKey } from '../../maps'
import { inexactM, locTitle, staticMap, type ChatLoc } from '../../locations'

const props = defineProps<{ loc: ChatLoc | null | undefined; who: string; when: string }>()
const emit = defineEmits<{ open: [] }>()
const key = ref(''), broken = ref(false)
onMounted(async () => { key.value = await mapsKey() })
const pic = () => props.loc && !broken.value ? staticMap(key.value, props.loc) : ''
</script>

<template>
  <button v-if="loc" type="button" class="lcard" data-testid="loc-card" @click="emit('open')">
    <span class="lcard-map">
      <img v-if="pic()" :src="pic()" alt="" loading="lazy" @error="broken = true" />
      <svg v-else class="lcard-fake" viewBox="0 0 240 120" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
        <rect width="240" height="120" fill="#f6efe2" />
        <path d="M0 78h240M0 30h240M70 0v120M168 0v120" stroke="#fff" stroke-width="9" />
        <path d="M0 102 240 52" stroke="#ead9bb" stroke-width="5" />
      </svg>
      <svg class="lcard-pin" width="28" height="36" viewBox="-17 -40 34 44" aria-hidden="true">
        <path d="M0 0C-4 -12 -15 -17 -15 -26A15 15 0 1 1 15 -26C15 -17 4 -12 0 0Z" fill="#d9480f" stroke="#fff" stroke-width="2" /><circle cy="-26" r="5" fill="#fff" />
      </svg>
    </span>
    <span class="lcard-txt">
      <b>{{ locTitle(loc, who) }}</b>
      <small v-if="loc.addr && loc.addr !== loc.name">{{ loc.addr }}</small>
      <span v-if="loc.note" class="lcard-note">{{ loc.note }}</span>
      <small v-if="(loc.acc ?? 0) > inexactM" class="lcard-warn">{{ t('lc.inexact', { n: loc.acc ?? 0 }) }}</small>
      <i>{{ t('lc.at', { t: when }) }}</i>
    </span>
  </button>
  <span v-else class="lcard-gone" data-testid="loc-card-gone">📍 {{ t('lc.gone') }} · {{ when }}</span>
</template>

<style>
.lcard { display: flex; flex-direction: column; width: min(240px, 64vw); padding: 0; border: 0; border-radius: 10px; overflow: hidden; background: #fff; color: var(--ink); font: inherit; text-align: start; cursor: pointer; }
.lcard-map { position: relative; display: block; height: 110px; background: #f6efe2; }
.lcard-map img, .lcard-fake { display: block; width: 100%; height: 100%; object-fit: cover; }
.lcard-pin { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -88%); }
.lcard-txt { display: flex; flex-direction: column; gap: 2px; padding: 8px 10px 9px; }
.lcard-txt b { font-size: 14.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lcard-txt small { font-size: 12.5px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lcard-note { font-size: 13.5px; }
.lcard-txt .lcard-warn { color: #b54708; white-space: normal; }
.lcard-txt i { font-style: normal; font-size: 11.5px; color: var(--muted); text-align: end; }
.lcard-gone { font-size: 13.5px; color: var(--muted); }
.cp-bub:has(> .lcard) { padding: 0; background: #fff !important; border: 1px solid #ececec; overflow: hidden; }
</style>
