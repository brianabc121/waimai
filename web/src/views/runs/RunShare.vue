<script setup lang="ts">
// Sharing a group order (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ14): its
// poster, drawn here (runPoster.ts), saved to print for a lobby or sent
// through the phone's own share sheet, its link to copy, and its card for the
// brand's fan groups (SJ10, SJ13: sent from the groups' perks page), and a
// post of the brand with its card, to the plaza (GC1, GC2).
import { computed, onMounted, ref } from 'vue'
import { newKey } from '../../api'
import { money, t } from '../../i18n'
import { runLink, runTitle, runWhen, type GroupRun } from '../../groupRuns'
import { goPlazaError, goPostedId, postPath, runToPlaza, type RunPlazaOut } from '../../plazaRuns'
import { session } from '../../session'
import { drawRunPoster } from './runPoster'

const props = defineProps<{ run: GroupRun }>()
const emit = defineEmits<{ close: [] }>()

const link = computed(() => runLink(props.run))
const title = computed(() => runTitle(props.run))
const closes = computed(() => t('gr.closes', { t: runWhen(props.run.closes_at, props.run.timezone) }))
const line = computed(() => props.run.mode === 'drop' ? `${closes.value} · ${t('gr.fee_each', { s: money(props.run.fee, props.run.currency) })}` : closes.value)
const img = ref(''), error = ref(''), note = ref('')

onMounted(async () => {
  try {
    img.value = await drawRunPoster({ brand: props.run.brand_name, logo: props.run.logo, title: title.value, line: line.value,
      note: props.run.note, link: link.value, code: props.run.code })
  } catch { error.value = t('gr.sh.failed') }
})

// ---- to the plaza (GC1): the words written for it, changed as the store likes ----
const words = ref(props.run.mode === 'drop'
  ? t('gc.d.default_fee', { title: title.value, closes: closes.value, fee: money(props.run.fee, props.run.currency) })
  : t('gc.d.default', { title: title.value, closes: closes.value }))
const posted = ref<RunPlazaOut | null>(null), plazaErr = ref(''), sending = ref(false), had = ref(false)
const plazaKey = newKey()
const postedWords = computed(() => had.value ? t('gc.e.GO_POSTED') : posted.value?.plaza === 'in' ? t('gc.d.in')
  : posted.value?.plaza === 'held' ? t('gc.d.held') : t('gc.d.out'))
async function toPlaza() {
  if (sending.value || !words.value.trim()) return
  sending.value = true; plazaErr.value = ''
  try {
    posted.value = await runToPlaza(session.branchId!, props.run.id, words.value.trim(), plazaKey)
  } catch (e) {
    const id = goPostedId(e)
    if (id) { had.value = true; posted.value = { post_id: id, plaza: '' } } else plazaErr.value = goPlazaError(e)
  } finally { sending.value = false }
}

const fileName = computed(() => `group-order-${props.run.code}.png`)
function save() {
  if (!img.value) return
  const a = document.createElement('a')
  a.href = img.value; a.download = fileName.value; a.click()
  note.value = t('gr.sh.saved')
}
const canShare = typeof navigator !== 'undefined' && typeof navigator.share === 'function'
async function share() {
  const words = t('gr.sh.text', { brand: props.run.brand_name, title: title.value, closes: closes.value })
  try {
    const blob = img.value ? await (await fetch(img.value)).blob() : null
    const f = blob ? new File([blob], fileName.value, { type: 'image/png' }) : null
    if (f && navigator.canShare?.({ files: [f] })) await navigator.share({ files: [f], text: `${words} ${link.value}` })
    else await navigator.share({ text: words, url: link.value })
  } catch (e) {
    if ((e as DOMException)?.name !== 'AbortError') await copy()
  }
}
async function copy() {
  try { await navigator.clipboard.writeText(link.value); note.value = t('gr.sh.copied') } catch { note.value = link.value }
}
</script>

<template>
  <div class="sheet-mask rsh-mask" @click.self="emit('close')">
    <div class="sheet rsh" role="dialog" aria-modal="true" :aria-label="t('gr.sh.title')" data-testid="gr-share">
      <div class="sheet-head row between"><b>{{ t('gr.sh.title') }}</b>
        <button type="button" class="btn link" data-testid="gr-share-close" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="rsh-body">
        <div class="rsh-pic">
          <img v-if="img" :src="img" :alt="title" data-testid="gr-share-img" :data-link="link" />
          <span v-else-if="error" class="bad small">{{ error }}</span>
          <span v-else class="muted small">{{ t('gr.sh.drawing') }}</span>
        </div>
        <p class="rsh-tip">{{ t('gr.sh.tip') }}</p>
        <div class="rsh-acts">
          <button type="button" class="btn primary" :disabled="!img" data-testid="gr-share-save" @click="save">{{ t('gr.sh.save') }}</button>
          <button v-if="canShare" type="button" class="btn" data-testid="gr-share-share" @click="share">{{ t('gr.sh.share') }}</button>
          <button type="button" class="btn" data-testid="gr-share-copy" @click="copy">{{ t('gr.sh.copy') }}</button>
          <router-link v-if="run.status === 'open'" class="btn" :to="{ path: '/merchant/groups/perks', query: { tab: 'run', run: String(run.id), brand: String(run.brand_id) } }"
            data-testid="gr-share-groups">{{ t('gr.sh.groups') }}</router-link>
        </div>
        <div v-if="run.status === 'open'" class="rsh-plaza" data-testid="gr-plaza">
          <b>{{ t('gc.d.title') }}</b>
          <small>{{ t('gc.d.sub') }}</small>
          <template v-if="!posted">
            <textarea v-model="words" rows="3" maxlength="1000" data-testid="gr-plaza-body"></textarea>
            <button type="button" class="btn primary" :disabled="sending || !words.trim()" data-testid="gr-plaza-send" @click="toPlaza">{{ t('gc.d.send') }}</button>
          </template>
          <p v-else class="rsh-done" data-testid="gr-plaza-done" :data-plaza="posted.plaza" :data-post="posted.post_id">{{ postedWords }}
            <a :href="postPath(posted.post_id)" target="_blank" rel="noopener" data-testid="gr-plaza-see">{{ t('gc.d.see') }}</a></p>
          <p v-if="plazaErr" class="bad small" data-testid="gr-plaza-error">{{ plazaErr }}</p>
        </div>
        <div class="rsh-link" dir="ltr" data-testid="gr-share-link">{{ link }}</div>
        <div v-if="note" class="rsh-note" role="status" data-testid="gr-share-note">{{ note }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rsh-mask { z-index: 80; }
.rsh { max-width: 460px; }
.rsh .sheet-head b { font-size: 16px; }
.rsh-body { padding: 12px 16px calc(16px + env(safe-area-inset-bottom)); display: flex; flex-direction: column; gap: 10px; overflow-y: auto; }
.rsh-body > * { flex: none; }
.rsh-pic { display: grid; place-items: center; min-height: 240px; background: #f6efe4; border-radius: 14px; padding: 12px; }
.rsh-pic img { display: block; max-width: min(100%, 300px); max-height: 50vh; border-radius: 10px; box-shadow: 0 4px 16px rgba(90, 40, 15, .14); }
.rsh-tip { margin: 0; font-size: 12.5px; color: var(--muted, #7a6a5c); text-align: center; }
.rsh-acts { display: flex; gap: 8px; }
.rsh-acts .btn { flex: 1; }
.rsh-link { font-size: 12px; color: var(--muted, #7a6a5c); text-align: center; word-break: break-all; user-select: all; }
.rsh-note { font-size: 13px; text-align: center; color: #1d7a3e; }
.rsh-plaza { display: grid; gap: 6px; padding: 12px; border: 1px solid var(--line, #e8dccd); border-radius: 12px; background: #fffaf2; }
.rsh-plaza small { color: var(--muted, #7a6a5c); font-size: 12.5px; }
.rsh-plaza textarea { width: 100%; box-sizing: border-box; font: inherit; font-size: 14px; padding: 8px 10px; border: 1px solid var(--line, #e8dccd); border-radius: 8px; resize: vertical; }
.rsh-done { margin: 0; font-size: 13px; color: #1d7a3e; }
.rsh-done a { margin-inline-start: 6px; }
</style>
