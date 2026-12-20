<script setup lang="ts">
// A rider's card (docs/PROFILE_MOMENTS_DESIGN.md §5.4): the name, the order
// they carry and the way to it. No posts: riders are not in the community.
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import ProfileSheet from './ProfileSheet.vue'

defineProps<{ name: string; store: string; no: string; delivering: boolean; token?: string }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
function go(to: string) { emit('close'); void router.push(to) }
</script>

<template>
  <ProfileSheet testid="rider-card" :label="name" @close="emit('close')">
    <div class="pf-who">
      <span class="pf-ava rider"><svg viewBox="0 0 24 24" width="30" height="30" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="5.5" cy="17" r="3" /><circle cx="18.5" cy="17" r="3" /><path d="M8.5 17h5l3-6h-4l-2-3H8M16.5 11l2 6" /></svg></span>
      <span class="pf-nm"><b><span data-testid="pf-name">{{ name }}</span></b><small>{{ t('pf.rider') }}</small></span>
    </div>
    <p class="pf-bio" data-testid="pf-rider-order">{{ t(delivering ? 'pf.rider_on' : 'pf.rider_done', { store, no }) }}</p>
    <button v-if="token" type="button" class="pf-btn line" data-testid="pf-order" @click="go(`/o/${token}`)">{{ t('pf.view_order') }}</button>
    <p class="pf-foot">{{ t('pf.rider_note') }}</p>
  </ProfileSheet>
</template>
