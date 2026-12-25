<script setup lang="ts">
// The cover of a video (docs/PLAZA_VIDEO_DESIGN.md §6.1, 效果图 02): eight
// clear frames picked by themselves, any other frame by a slider, or a
// picture of one's own.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { t } from '../i18n'
import { clean } from '../views/feed/postUpload'
import { clock, secsOf } from './plan'
import { coverAt, coverOf, job } from './send'

const emit = defineEmits<{ close: [] }>()
const at = ref(job.cover && job.cover.at >= 0 ? job.cover.at : job.cut.start)
const busy = ref(false), error = ref('')
const box = ref<HTMLElement | null>(null), input = ref<HTMLInputElement | null>(null)
onMounted(() => box.value?.focus())
let timer = 0
onBeforeUnmount(() => clearTimeout(timer))
let n = 0
async function use(v: number) {
  const mine = ++n
  at.value = v; busy.value = true
  await coverAt(v, true)
  if (mine === n) busy.value = false
}
function slid() { clearTimeout(timer); timer = window.setTimeout(() => void use(at.value), 180) }
async function own(e: Event) {
  const el = e.target as HTMLInputElement, f = el.files?.[0]
  el.value = ''
  if (!f) return
  error.value = ''; busy.value = true
  try { await coverOf((await clean(f)).blob, -1, true) } catch { error.value = t('vdo.e.OTHER') } finally { busy.value = false }
}
</script>

<template>
  <Teleport to="body">
    <div class="vk-mask warm" @click.self="emit('close')">
      <div ref="box" class="vk" role="dialog" aria-modal="true" :aria-label="t('vdo.k.title')" tabindex="-1" data-testid="video-covers" @keydown.esc="emit('close')">
        <header><b>{{ t('vdo.k.title') }}</b><button type="button" class="btn primary small" data-testid="cover-done" @click="emit('close')">{{ t('vdo.k.done') }}</button></header>
        <div class="big" :class="{ busy }"><img v-if="job.cover" :src="job.cover.url" alt="" data-testid="cover-now" /><b>{{ clock(secsOf(job.cut)) }}</b></div>
        <template v-if="job.info?.can">
          <small>{{ t('vdo.k.auto', { n: job.covers?.length ?? 0 }) }}</small>
          <div class="eight">
            <button v-for="x in job.covers ?? []" :key="x.at" type="button" :class="{ on: job.cover?.at === x.at }" :aria-label="clock(x.at)" data-testid="cover-pick" @click="use(x.at)"><img :src="x.url" alt="" /></button>
          </div>
          <label class="slide"><span>{{ t('vdo.k.slide') }} · {{ clock(at) }}</span>
            <input v-model.number="at" type="range" :min="job.cut.start" :max="Math.max(job.cut.start, job.cut.end - 0.1)" step="0.1" data-testid="cover-slide" @input="slid" /></label>
        </template>
        <small v-else>{{ t('vdo.k.none') }}</small>
        <button type="button" class="btn small" @click="input?.click()">{{ t('vdo.k.album') }}</button>
        <input ref="input" type="file" accept="image/*" hidden data-testid="cover-own" @change="own" />
        <small v-if="error" class="bad">{{ error }}</small>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.vk-mask { position: fixed; inset: 0; z-index: 90; background: rgba(20, 12, 8, .6); display: grid; place-items: center; }
.vk { width: min(100vw, 520px); max-height: 100dvh; overflow-y: auto; box-sizing: border-box; background: #fbf4e9; color: #2f1810; border-radius: 16px; padding: 14px 16px calc(16px + env(safe-area-inset-bottom)); display: grid; gap: 12px; align-content: start; outline: 0; }
header { display: flex; justify-content: space-between; align-items: center; font-size: 17px; }
.big { position: relative; border-radius: 12px; overflow: hidden; background: #2b1d16; aspect-ratio: 16 / 9; }
.big img { width: 100%; height: 100%; object-fit: contain; } .big.busy img { opacity: .6; }
.big b { position: absolute; inset-inline-end: 8px; bottom: 8px; color: #fff; font-size: 13px; background: rgba(0, 0, 0, .65); border-radius: 5px; padding: 1px 7px; }
small { color: #7b6454; } small.bad { color: var(--bad); }
.eight { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.eight button { border: 2px solid transparent; border-radius: 9px; padding: 0; overflow: hidden; background: #3b2a20; aspect-ratio: 16 / 11; cursor: pointer; }
.eight button.on { border-color: var(--brand, #a32a1f); }
.eight img { width: 100%; height: 100%; object-fit: cover; display: block; }
.slide { display: grid; gap: 6px; font-size: 14px; } .slide input { width: 100%; accent-color: var(--brand, #a32a1f); }
@media (max-width: 600px) { .vk { height: 100dvh; border-radius: 0; } }
</style>
