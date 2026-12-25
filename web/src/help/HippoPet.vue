<script setup lang="ts">
// The helper's little hippo (docs/HELPER_DESIGN.md §6.3, ZS36): one drawing;
// the eyes, the mouth and a few small things change with what it is doing:
// the flag of 带我去, the hat of a holiday, the placard of news (ZS30) and the
// z of a doze (ZS42). It is drawn, not loaded: no animation library and no
// picture files.
withDefaults(defineProps<{
  eyes?: 'open' | 'blink' | 'happy' | 'sleep'
  mouth?: 'smile' | 'talk' | 'flat' | 'o'
  flag?: boolean
  spark?: boolean
  q?: boolean
  hat?: '' | 'santa' | 'party'
  sign?: boolean
  z?: boolean
}>(), { eyes: 'open', mouth: 'smile' })
const C = '#b9add0', D = '#d9cfe6', P = '#ef9fb0', K = '#2e2236', N = '#6e5a86'
const sparks = [[8, 14, 4], [55, 8, 3.4], [58, 31, 2.8], [6, 36, 2.6]]
const star = ([a, b, r]: number[]) => `M${a} ${b - r}Q${a} ${b} ${a + r} ${b}Q${a} ${b} ${a} ${b + r}Q${a} ${b} ${a - r} ${b}Q${a} ${b} ${a} ${b - r}Z`
</script>

<template>
  <svg viewBox="0 0 64 64" class="hippo" aria-hidden="true" focusable="false">
    <g transform="translate(0 3)">
      <circle cx="19.5" cy="12.5" r="3.9" :fill="C" /><circle cx="19.5" cy="12.5" r="1.8" :fill="P" />
      <circle cx="44.5" cy="12.5" r="3.9" :fill="C" /><circle cx="44.5" cy="12.5" r="1.8" :fill="P" />
      <ellipse cx="32" cy="27" rx="16.5" ry="14.5" :fill="C" />
      <circle cx="24.5" cy="18.5" r="5.2" :fill="C" /><circle cx="39.5" cy="18.5" r="5.2" :fill="C" />
      <ellipse cx="32" cy="39.5" rx="20" ry="12" :fill="D" />
      <ellipse cx="15.5" cy="31" rx="2.8" ry="1.8" :fill="P" opacity=".7" /><ellipse cx="48.5" cy="31" rx="2.8" ry="1.8" :fill="P" opacity=".7" />
      <ellipse cx="24.5" cy="36" rx="2.6" ry="1.9" :fill="N" /><ellipse cx="39.5" cy="36" rx="2.6" ry="1.9" :fill="N" />
      <g v-if="eyes === 'open'" class="eyes">
        <circle cx="24.5" cy="18.8" r="2.7" :fill="K" /><circle cx="39.5" cy="18.8" r="2.7" :fill="K" />
        <circle cx="25.5" cy="17.8" r="1" fill="#fff" /><circle cx="40.5" cy="17.8" r="1" fill="#fff" />
      </g>
      <path v-else-if="eyes === 'blink'" d="M21.6 19.2h5.8M36.6 19.2h5.8" :stroke="K" stroke-width="2.1" stroke-linecap="round" />
      <path v-else-if="eyes === 'happy'" d="M21.4 20.4q3.1-4.2 6.2 0M36.4 20.4q3.1-4.2 6.2 0" :stroke="K" stroke-width="2.3" fill="none" stroke-linecap="round" />
      <path v-else d="M21.4 18.2q3.1 3.4 6.2 0M36.4 18.2q3.1 3.4 6.2 0" :stroke="K" stroke-width="2.1" fill="none" stroke-linecap="round" />
      <path v-if="q" d="M36.4 12.6q3.2-2.4 6.4-.3" :stroke="K" stroke-width="1.8" fill="none" stroke-linecap="round" />
      <template v-if="mouth === 'smile'">
        <path d="M25.5 43.5q6.5 4.2 13 0" :stroke="N" stroke-width="1.9" fill="none" stroke-linecap="round" />
        <rect x="28.2" y="44.6" width="2.6" height="2.4" rx=".6" fill="#fff" /><rect x="33.2" y="44.6" width="2.6" height="2.4" rx=".6" fill="#fff" />
      </template>
      <template v-else-if="mouth === 'talk'">
        <ellipse cx="32" cy="45" rx="6" ry="3.6" fill="#5b2a3a" /><ellipse cx="32" cy="46.8" rx="3.6" ry="1.5" fill="#ef8f9e" />
        <rect x="28" y="41.6" width="2.6" height="2.2" rx=".6" fill="#fff" /><rect x="33.4" y="41.6" width="2.6" height="2.2" rx=".6" fill="#fff" />
      </template>
      <path v-else-if="mouth === 'flat'" d="M26.5 44.8q2.75-2 5.5 0t5.5 0" :stroke="N" stroke-width="1.9" fill="none" stroke-linecap="round" />
      <ellipse v-else cx="32" cy="44.8" rx="2.2" ry="1.8" fill="#5b2a3a" />
      <g v-if="hat === 'santa'" data-hat="santa"><path d="M21.5 12.8Q30 -7 48 .6Q40.5 4 42.5 12.8Z" fill="#d6332a" /><rect x="19.6" y="10.2" width="24.8" height="5" rx="2.5" fill="#fff8ee" /><circle cx="48" cy="1" r="2.8" fill="#fff8ee" /></g>
      <g v-else-if="hat === 'party'" data-hat="party" transform="rotate(12 32 12)"><path d="M23.5 13.2L32 -6L40.5 13.2Z" fill="#f2b632" /><path d="M26.4 6.6L37.6 6.6M24.9 10L39.1 10" stroke="#d6332a" stroke-width="1.6" /><circle cx="32" cy="-6.2" r="2.6" fill="#d6332a" /></g>
    </g>
    <g v-if="flag"><path d="M56 50V15" stroke="#6b3a1e" stroke-width="2.2" stroke-linecap="round" /><path d="M56 15l12 4.6L56 24.6Z" fill="#f2b632" /></g>
    <g v-if="sign" data-sign><path d="M7 54V31" stroke="#6b3a1e" stroke-width="2.2" stroke-linecap="round" /><rect x="-5" y="17" width="24" height="16" rx="3.5" fill="#fff8ee" stroke="#f2b632" stroke-width="1.8" />
      <path :d="star([7, 25, 5])" fill="#e8a317" /></g>
    <text v-if="z" x="49" y="12" font-size="11" font-weight="700" fill="#fff3d6" font-family="sans-serif" data-z>z<tspan font-size="8" dx="1" dy="-5">z</tspan></text>
    <text v-if="q" x="49" y="13" font-size="14" font-weight="700" fill="#fff3d6" font-family="sans-serif">?</text>
    <g v-if="spark" class="spark"><path v-for="(s, i) in sparks" :key="i" :d="star(s)" fill="#ffe08a" /></g>
  </svg>
</template>

<style scoped>
.hippo { overflow: visible; display: block; }
.spark { animation: fh-spark 1s ease-out 1 forwards; }
@keyframes fh-spark { 0% { opacity: 0; transform: scale(.6); transform-origin: 32px 32px; } 40% { opacity: 1; } 100% { opacity: 0; transform: scale(1.1); transform-origin: 32px 32px; } }
@media (prefers-reduced-motion: reduce) { .spark { animation: none; opacity: 0; } }
</style>
