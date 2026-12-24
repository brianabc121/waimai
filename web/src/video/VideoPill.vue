<script setup lang="ts">
// The video on its way, at the bottom of every other page (docs/
// PLAZA_VIDEO_DESIGN.md §6.3, 效果图 03): how far it is, one press back to it.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../i18n'
import { clock, secsOf } from './plan'
import { clear, job, PERSON, toGo } from './send'
import { shownCards } from './shown'
import { timeText, videoError } from './strings'

const router = useRouter()
// what is only being looked at yet, or was left half sent some time ago, is
// said on its own page
const on = computed(() => shownCards.value === 0 && ['cut', 'ask', 'busy', 'try', 'run', 'sent', 'ready', 'failed'].includes(job.step))
const all = computed(() => secsOf(job.cut) || 1)
const pct = computed(() => job.step === 'run' ? Math.floor(job.sent * 100 / all.value) : 100)
const text = computed(() => {
  switch (job.step) {
    case 'ready': return t(job.used ? job.way?.held ? 'vdo.held' : 'vdo.p.out' : 'vdo.p.ready')
    case 'failed': return videoError(job.error, job.details)
    case 'run': return t(job.paused ? 'vdo.s.paused' : job.off ? 'vdo.s.off' : job.hold ? 'vdo.s.hold' : 'vdo.p.run')
    case 'sent': return t('vdo.s.' + (job.way?.state === 'checking' || job.way?.state === 'rendering' ? job.way.state : 'sent'))
    default: return t('vdo.s.' + job.step)
  }
})
const more = computed(() => job.step === 'run' && !job.paused && !job.off && !job.hold ? toGo(job) < 30 ? t('vdo.togo1') : t('vdo.togo', { time: timeText(toGo(job)) }) : '')
const go = () => {
  if (job.base === PERSON) void router.push(!job.used ? '/plaza/write' + (job.plaza ? '?city=' + job.plaza : '') : job.way?.post ? `/p/${job.way.post}` : '/plaza')
  else void router.push(job.used ? '/merchant/posts' : '/merchant/posts?video=1')
}
// out and done: it says so for a while
const timer = ref(0)
watch(() => job.step === 'ready' && job.used, v => { clearTimeout(timer.value); if (v) timer.value = window.setTimeout(clear, 12000) }, { immediate: true })
// what floats at the bottom of a page moves up by as much (PlazaFrame.vue)
watch(on, v => document.documentElement.style.setProperty('--video-pill', v ? '78px' : '0px'), { immediate: true })
onBeforeUnmount(() => { clearTimeout(timer.value); document.documentElement.style.removeProperty('--video-pill') })
</script>

<template>
  <div v-if="on" class="vp" role="status" :data-step="job.step" data-testid="video-pill">
    <button type="button" class="in" data-testid="video-pill-open" @click="go">
      <span class="th"><img v-if="job.cover" :src="job.cover.url" alt="" /><i v-else>▶</i></span>
      <span class="tx"><span class="l"><b>{{ text }}</b> <small>{{ more }}</small></span>
        <span v-if="job.step === 'run'" class="bar"><i class="made" :style="{ width: Math.min(100, job.made * 100 / all) + '%' }"></i><i class="sent" :style="{ width: pct + '%' }"></i></span>
        <small v-else>{{ job.name }} · {{ clock(secsOf(job.cut)) }}</small></span>
      <strong v-if="job.step === 'run'" data-testid="video-pill-pct">{{ pct }}%</strong>
    </button>
    <button v-if="job.step === 'ready' && job.used || job.step === 'failed'" type="button" class="x" :aria-label="t('vdo.p.close')" data-testid="video-pill-close" @click="clear()">✕</button>
  </div>
</template>

<style scoped>
.vp { position: fixed; z-index: 45; inset-inline: 12px; bottom: calc(74px + env(safe-area-inset-bottom)); display: flex; align-items: center; background: #fff; border: 1px solid #ecc98f; border-radius: 14px; box-shadow: 0 6px 22px rgba(60, 30, 15, .2); }
.in { flex: 1; min-width: 0; display: flex; gap: 12px; align-items: center; border: 0; background: none; padding: 9px 12px; cursor: pointer; font: inherit; text-align: start; color: #2f1810; }
.th { flex: none; width: 46px; height: 46px; border-radius: 9px; overflow: hidden; background: #3b2a20; color: #fff; display: grid; place-items: center; }
.th img { width: 100%; height: 100%; object-fit: cover; } .th i { font-style: normal; }
.tx { flex: 1; min-width: 0; display: grid; gap: 6px; }
.l { overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; font-size: 14px; }
.tx small { color: #6f5a4b; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar { position: relative; height: 6px; border-radius: 6px; background: #efe3d1; overflow: hidden; }
.bar i { position: absolute; inset-inline-start: 0; top: 0; bottom: 0; border-radius: 6px; } .bar .made { background: #f0c25e; } .bar .sent { background: #2f7d4f; }
.in > strong { color: #2f7d4f; font-size: 17px; font-variant-numeric: tabular-nums; }
.x { flex: none; border: 0; background: none; width: 40px; height: 44px; color: #8b7563; cursor: pointer; }
@media (min-width: 768px) { .vp { inset-inline: auto 24px; width: 360px; bottom: 24px; } }
</style>
