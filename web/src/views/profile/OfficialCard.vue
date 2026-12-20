<script setup lang="ts">
// The platform's card (docs/PROFILE_MOMENTS_DESIGN.md §5.4, mockup 04): the
// "官方" mark, a line against scams, the notices and the news. No posts.
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import OfficialBadge from '../im/OfficialBadge.vue'
import ProfileSheet from './ProfileSheet.vue'

defineProps<{ hours?: string }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
function go(to: string) { emit('close'); void router.push(to) }
</script>

<template>
  <ProfileSheet testid="official-card" :label="t('sp.title')" @close="emit('close')">
    <div class="pf-who">
      <span class="pf-ava sq official">{{ t('sp.ava') }}</span>
      <span class="pf-nm"><b><span data-testid="pf-name">{{ t('sp.title') }}</span><OfficialBadge /></b>
        <small>{{ t('pf.official') }}<template v-if="hours"> · {{ t('sp.hours', { h: hours }) }}</template></small></span>
    </div>
    <div class="pf-tip" data-testid="pf-official-tip">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" style="flex:none"><path d="M12 3 5 6v5c0 4.5 3 8.3 7 10 4-1.7 7-5.5 7-10V6z" /><path d="m9 12 2 2 4-4" /></svg>
      <span>{{ t('pf.official_tip') }}</span>
    </div>
    <div class="pf-btns">
      <button type="button" class="pf-btn line" data-testid="pf-notices" @click="go('/messages/notices')">{{ t('pf.notices') }}</button>
      <button type="button" class="pf-btn line" data-testid="pf-news" @click="go('/news')">{{ t('pf.news') }}</button>
    </div>
    <p class="pf-foot">{{ t('pf.official_note') }}</p>
  </ProfileSheet>
</template>
