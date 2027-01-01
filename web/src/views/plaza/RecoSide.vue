<script setup lang="ts">
// "你的兴趣" beside the list on a computer (docs/PLAZA_RECO_DESIGN.md §10.8):
// the five strongest of what "推荐" goes by for this reader, and "调整",
// which opens 推荐设置. Not there for one who switched it off. The page
// beside it is kept: back from 推荐设置 it is read again (review bea0966 F30a-21).
import { onActivated, onDeactivated, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { recoMine, type RecoMineTag } from '../../recoMine'

const tags = ref<RecoMineTag[] | null>(null)
const read = () => void recoMine().then(m => { tags.value = m.on ? m.tags.slice(0, 5) : null }).catch(() => null)
// only back from elsewhere: this may be put on the page after it was come to,
// and then the first time back was taken for the coming (review 1184f67 F26a-16)
let left = false
onMounted(read)
onDeactivated(() => { left = true })
onActivated(() => { if (left) read(); left = false })
</script>

<template>
  <div v-if="tags" class="card rside" data-testid="reco-side">
    <h3>{{ t('rcm.side') }}<router-link to="/me/reco" data-testid="reco-side-edit">{{ t('rcm.side_edit') }} ›</router-link></h3>
    <p v-if="!tags.length">{{ t('rcm.side_none') }}</p>
    <div v-else class="tg"><span v-for="x in tags" :key="x.id" :data-id="x.id">{{ x.name }}</span></div>
  </div>
</template>

<style scoped>
.rside { display: grid; gap: 10px; }
.rside h3 { margin: 0; display: flex; align-items: center; justify-content: space-between; font-size: 15px; }
.rside h3 a { font-size: 12.5px; font-weight: 400; color: var(--muted); }
.rside p { margin: 0; font-size: 12.5px; line-height: 1.6; color: var(--muted); }
.tg { display: flex; flex-wrap: wrap; gap: 6px; }
.tg span { border: 1px solid #ecc9a0; background: #fdf1e0; color: #a4561d; border-radius: 999px; padding: 2px 10px; font-size: 12.5px; }
</style>
