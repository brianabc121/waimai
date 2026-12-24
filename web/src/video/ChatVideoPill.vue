<script setup lang="ts">
// A video on its way into a chat, at the bottom of every other page
// (docs/CHAT_VIDEO_DESIGN.md §6.3, 效果图 03): "给 一品湘 发视频 64%", one
// press back to that chat. Over the post's video's pill when both go.
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../i18n'
import { secsOf } from './plan'
import { drop, pillItem } from './chatSend'
import './chatStrings'

const router = useRouter()
const it = pillItem
const pct = computed(() => { const j = it.value?.job; return !j ? 0 : j.step === 'sent' ? 100 : Math.min(99, Math.floor(j.sent * 100 / (secsOf(j.cut) || 1))) })
const failed = computed(() => it.value?.job.step === 'failed')
const go = () => { if (it.value) void router.push(it.value.to.back) }
</script>

<template>
  <div v-if="it" class="cvl" role="status" :data-step="it.job.step" data-testid="cv-pill">
    <button type="button" class="in" data-testid="cv-pill-open" @click="go">
      <span class="th"><img v-if="it.job.cover" :src="it.job.cover.url" alt="" /><i v-else>▶</i></span>
      <span class="tx"><b>{{ t(failed ? 'cv.p.failed' : 'cv.p.to', { name: it.to.title }) }}</b>
        <span v-if="!failed" class="bar"><i :style="{ width: pct + '%' }"></i></span></span>
      <strong v-if="!failed" data-testid="cv-pill-pct">{{ pct }}%</strong>
    </button>
    <button v-if="failed" type="button" class="x" :aria-label="t('cv.put_away')" @click="drop(it)">✕</button>
  </div>
</template>

<style scoped>
.cvl { position: fixed; z-index: 45; inset-inline: 12px; bottom: calc(74px + var(--video-pill, 0px) + env(safe-area-inset-bottom)); display: flex; align-items: center; background: #fff; border: 1px solid #ecc98f; border-radius: 14px; box-shadow: 0 6px 22px rgba(60, 30, 15, .2); }
.in { flex: 1; min-width: 0; display: flex; gap: 12px; align-items: center; border: 0; background: none; padding: 8px 12px; cursor: pointer; font: inherit; text-align: start; color: #2f1810; }
.th { flex: none; width: 40px; height: 40px; border-radius: 9px; overflow: hidden; background: #3b2a20; color: #fff; display: grid; place-items: center; }
.th img { width: 100%; height: 100%; object-fit: cover; } .th i { font-style: normal; }
.tx { flex: 1; min-width: 0; display: grid; gap: 6px; font-size: 14px; }
.tx b { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar { position: relative; height: 5px; border-radius: 5px; background: #efe3d1; overflow: hidden; }
.bar i { position: absolute; inset-inline-start: 0; top: 0; bottom: 0; border-radius: 5px; background: #2f7d4f; transition: width .4s; }
.in > strong { color: #2f7d4f; font-size: 16px; font-variant-numeric: tabular-nums; }
.x { flex: none; border: 0; background: none; width: 40px; height: 44px; color: #8b7563; cursor: pointer; }
@media (min-width: 768px) { .cvl { inset-inline: auto 24px; width: 340px; bottom: calc(24px + var(--video-pill, 0px)); } }
</style>
