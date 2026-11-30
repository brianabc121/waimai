<script setup lang="ts">
// One line on the orders page (docs/FEED_PLAZA_DESIGN.md §5.1, §15): a
// store that never posted, or not for three days, is reminded once a day;
// no text message, no push. "今天不再提醒" puts it away until tomorrow.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { postNudge, type PostNudge } from '../../posts'

const props = defineProps<{ bid: number }>()
const nudge = ref<PostNudge | null>(null)
const today = () => new Date().toLocaleDateString('en-CA')
const offKey = () => 'post-nudge-off:' + props.bid
onMounted(async () => {
  try { if (localStorage.getItem(offKey()) === today()) return } catch { /* private window */ }
  try { nudge.value = await postNudge(props.bid) } catch { /* only a reminder */ }
})
function close() {
  nudge.value = null
  try { localStorage.setItem(offKey(), today()) } catch { /* private window */ }
}
const text = (n: PostNudge) => n.kind === 'quiet' ? t('ps.nudge_quiet', { n: n.days ?? 3 }) : n.new ? t('ps.nudge_new') : t('ps.nudge_first')
</script>

<template>
  <div v-if="nudge?.kind" class="pnudge" data-testid="post-nudge" :data-kind="nudge.kind">
    <span class="grow">{{ text(nudge) }}</span>
    <router-link to="/merchant/posts" class="go" data-testid="post-nudge-go">{{ t('ps.nudge_go') }} ›</router-link>
    <button type="button" class="x" data-testid="post-nudge-close" @click="close">{{ t('ps.nudge_close') }}</button>
  </div>
</template>

<style scoped>
.pnudge { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; background: #fdf3f1; border: 1px solid #efc7bf; color: #5c1a0f; border-radius: 12px; padding: 10px 14px; margin-bottom: 12px; font-size: 14px; }
.grow { flex: 1; min-width: 200px; }
.go { font-weight: 700; color: var(--brand, #9b1c1c); text-decoration: none; white-space: nowrap; }
.x { border: 0; background: none; color: #8b7563; cursor: pointer; font: inherit; font-size: 13px; padding: 0; }
</style>
