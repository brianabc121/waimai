<script setup lang="ts">
// The recipe card (docs/TRAINING_DESIGN.md §7.3, 效果图 08, 09): a good's
// manuals as the task card and the kitchen screen open them, without leaving
// the order. The finished product, the ingredients with the order line's size
// marked and its choices beside, the steps as small pictures; a step opens
// large. On the kitchen screen (big) it is in large type and closes by itself
// after 30 seconds untouched, so that it never hides new orders.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { get } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { clock, errText, fileUrl, trText, type TRead, type TStep } from '../../training'
import StepTable from './StepTable.vue'
import StepPair from './StepPair.vue'
import './itemStrings'
import './reader.css'

const props = defineProps<{ itemId: number; name: string; mark?: string[]; extras?: string; big?: boolean; readTo: (id: number) => string }>()
const emit = defineEmits<{ close: [] }>()

interface Card { item_id: number; name: string; sizes: string[]; manuals: TRead[] }
const card = ref<Card | null>(null)
const error = ref('')
const which = ref(0)
const open = ref<TStep | null>(null)
onMounted(async () => {
  try { card.value = await get<Card>(`/work/training-items/${props.itemId}?lang=${encodeURIComponent(locale.value)}`) } catch (e) { error.value = errText(e) }
})
const r = computed(() => card.value?.manuals[which.value] ?? null)
const tx = (key: string, orig?: string) => r.value ? trText(r.value, key, orig, false) : orig ?? ''
const txOf = (s: TStep) => (k: string, o: string) => tx(s.id + '.' + k, o)
const file = (id?: number) => (id && r.value?.files[id]) || null
// the finished product: the first picture; the tables; the rest are steps
const cover = computed(() => r.value?.steps.find(s => s.media && (s.media.kind === 'image' || s.media.kind === 'gif') && file(s.media.file)?.state === 'ready') ?? null)
const tables = computed(() => r.value?.steps.filter(s => s.table) ?? [])
const steps = computed(() => r.value?.steps.filter(s => s !== cover.value && !(s.table && !s.media && !s.points?.length && !s.body)) ?? [])
const thumb = (s: TStep) => s.media && s.media.kind !== 'pdf' && file(s.media.file)?.state === 'ready' ? fileUrl(s.media.file, s.media.kind === 'video') : ''

// the watermark, as in the reader (§13)
const wm = computed(() => {
  if (!r.value?.watermark) return ''
  const text = `${r.value.watermark} · ${new Date().toLocaleDateString(intlTag())}`
    .replace(/[<&>"']/g, c => ({ '<': '&lt;', '&': '&amp;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="280" height="170"><text x="16" y="100" transform="rotate(-24 140 85)" fill="rgba(60,40,30,0.10)" font-size="15" font-family="sans-serif">${text}</text></svg>`
  return `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`
})

// the kitchen screen's card goes by itself after 30 seconds untouched
let idle: ReturnType<typeof setTimeout> | null = null
const playing = () => [...document.querySelectorAll<HTMLVideoElement>('.trc video')].some(v => !v.paused)
function touch() {
  if (!props.big) return
  if (idle) clearTimeout(idle)
  idle = setTimeout(() => { if (playing()) touch(); else emit('close') }, 30000)
}
onMounted(touch)
onBeforeUnmount(() => { if (idle) clearTimeout(idle) })
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') { if (open.value) open.value = null; else emit('close') } }
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
const clipText = (s: TStep) => s.media?.kind === 'video' && (s.media.from || s.media.to)
  ? `${clock((s.media.from ?? 0) / 1000)}–${clock(s.media.to ? s.media.to / 1000 : file(s.media.file)?.seconds ?? 0)}` : ''
function onMeta(e: Event, s: TStep) { if (s.media?.from) (e.target as HTMLVideoElement).currentTime = s.media.from / 1000 }
function onTime(e: Event, s: TStep) {
  const v = e.target as HTMLVideoElement, m = s.media
  if (m?.to && v.currentTime >= m.to / 1000) v.currentTime = (m.from ?? 0) / 1000
}
</script>

<template>
  <div class="sheet-mask trc-mask" :class="{ big }" @click.self="emit('close')" @pointerdown="touch" @keydown="touch">
    <div class="sheet trc" :class="{ big, center: big }" data-testid="recipe-card" :data-item="itemId" @contextmenu.prevent>
      <div class="sheet-head row between">
        <h2 class="grow">{{ name }}</h2>
        <span v-if="big" class="small muted">{{ t('trn.card.auto_close') }}</span>
        <button class="btn link" data-act="close-card" :aria-label="t('trn.r.back')" @click="emit('close')">✕</button>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <template v-else-if="card && r">
          <div v-if="card.manuals.length > 1" class="trc-tabs">
            <button v-for="(x, i) in card.manuals" :key="x.id" :class="{ on: i === which }" @click="which = i; open = null">{{ x.tr?.title || x.title }}</button>
          </div>
          <div v-if="extras" class="trc-extras" data-testid="card-extras"><b>{{ t('trn.card.order') }}</b> {{ extras }}</div>

          <template v-if="open">
            <button class="btn small trc-back" @click="open = null">‹ {{ t('trn.card.steps') }}</button>
            <div class="trc-big">
              <div v-if="open.media" class="trd-media" :class="open.media.kind">
                <video v-if="open.media.kind === 'video' && file(open.media.file)?.state === 'ready'" :key="open.id" :src="fileUrl(open.media.file)" controls playsinline
                  autoplay muted preload="metadata" controlslist="nodownload noplaybackrate" disablepictureinpicture
                  @loadedmetadata="onMeta($event, open)" @timeupdate="onTime($event, open)"></video>
                <StepPair v-else-if="open.media.kind === 'pair' && open.media.wrong" :right="open.media.file" :wrong="open.media.wrong" />
                <img v-else-if="open.media.kind !== 'pdf' && open.media.kind !== 'video'" :src="fileUrl(open.media.file)" alt="" draggable="false" />
              </div>
              <div class="trd-text">
                <h2>{{ tx(open.id + '.title', open.title) }}</h2>
                <p v-if="open.body" class="trd-p">{{ tx(open.id + '.body', open.body) }}</p>
                <StepTable v-if="open.table" :table="open.table" :tx="txOf(open)" :mark="mark" :big="big" />
                <ul v-if="open.points?.length" class="trd-points"><li v-for="(p, i) in open.points" :key="i">{{ tx(open.id + '.p' + i, p) }}</li></ul>
                <span v-if="open.timer" class="small muted">⏱ {{ clock(open.timer) }}</span>
              </div>
            </div>
          </template>
          <template v-else>
            <img v-if="cover" class="trc-cover" :src="fileUrl(cover.media!.file)" alt="" draggable="false" data-testid="card-cover" />
            <div v-for="s in tables" :key="s.id" class="trc-table">
              <b v-if="s.title">{{ tx(s.id + '.title', s.title) }}</b>
              <StepTable :table="s.table!" :tx="txOf(s)" :mark="mark" :big="big" />
            </div>
            <div v-if="steps.length" class="trc-steps" data-testid="card-steps">
              <button v-for="(s, i) in steps" :key="s.id" :data-step="i + 1" @click="open = s">
                <span class="pic"><img v-if="thumb(s)" :src="thumb(s)" alt="" draggable="false" loading="lazy" /><i v-if="s.media?.kind === 'video'">▶</i>
                  <b v-else-if="!thumb(s)" class="n">{{ i + 1 }}</b></span>
                <span class="nm">{{ tx(s.id + '.title', s.title) }}</span>
                <small v-if="clipText(s)" class="muted">{{ clipText(s) }}</small>
                <small v-else-if="s.points?.length" class="pt">{{ tx(s.id + '.p0', s.points[0]) }}</small>
              </button>
            </div>
          </template>
          <router-link class="btn block" :to="readTo(r.id)" data-act="open-manual">{{ t('trn.card.all') }} ›</router-link>
        </template>
        <div v-else class="muted">…</div>
      </div>
      <div v-if="wm" class="trd-wm" :style="{ backgroundImage: wm }"></div>
    </div>
  </div>
</template>

<style>
.trc { position: relative; -webkit-touch-callout: none; user-select: none; }
.trc-tabs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.trc-tabs button { flex: none; padding: 6px 12px; border-radius: 999px; border: 1px solid var(--line); background: #fff; font: inherit; font-size: 13px; cursor: pointer; }
.trc-tabs button.on { background: var(--brand); border-color: var(--brand); color: #fff; font-weight: 700; }
.trc-extras { background: #fff5d6; border-radius: 8px; padding: 8px 12px; color: #5a4300; }
.trc-cover { width: 100%; max-height: 240px; object-fit: cover; border-radius: 10px; background: #f1ebe3; }
.trc-table { display: grid; gap: 6px; }
.trc-steps { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 8px; }
.trc-steps button { display: grid; gap: 4px; text-align: start; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 6px; font: inherit; cursor: pointer; }
.trc-steps .pic { position: relative; aspect-ratio: 4 / 3; border-radius: 6px; overflow: hidden; background: #f1ebe3; display: grid; place-items: center; }
.trc-steps .pic img { width: 100%; height: 100%; object-fit: cover; position: absolute; inset: 0; }
.trc-steps .pic i { position: relative; color: #fff; font-style: normal; text-shadow: 0 1px 4px rgba(0,0,0,.6); }
.trc-steps .pic .n { font-size: 22px; color: #b9a58e; }
.trc-steps .nm { font-weight: 600; font-size: 13.5px; overflow: hidden; text-overflow: ellipsis; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
.trc-steps .pt { color: #6b4a12; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trc-back { justify-self: start; }
.trc-big { display: grid; gap: 12px; }
.trc-big .trd-text { padding: 0; }
.trc.big { width: min(1100px, 96vw); max-width: none; }
.trc.big .sheet-head h2 { font-size: 28px; }
.trc.big .trc-extras { font-size: 20px; }
.trc.big .trc-steps { grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); }
.trc.big .trc-steps .nm { font-size: 18px; }
.trc.big .trd-text h2 { font-size: 26px; } .trc.big .trd-p, .trc.big .trd-points li { font-size: 19px; }
</style>
