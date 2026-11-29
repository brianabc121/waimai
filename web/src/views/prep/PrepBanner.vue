<script setup lang="ts">
// The bar on top of every page of the back office while the store gets ready
// (docs/MERCHANT_SIGNUP_DESIGN.md §6.1). The owner is led to the opening
// guide, where trying an order and opening the store happen; everyone else
// is only told.
import '../signup/signupStrings'
import '../start/startStrings'
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { guide } from '../../onboarding'
import { loadPrep, prep } from '../../prep'

const props = defineProps<{ branch: number; owner: boolean }>()

watch(() => props.branch, b => { if (b) void loadPrep(b) }, { immediate: true })
const info = computed(() => prep.branch === props.branch ? prep.info : null)
const progress = computed(() => props.owner && guide.branch === props.branch && guide.info ? `${guide.info.done}/${guide.info.total}` : '')

// opened from the guide: the bar says so for a moment
const opened = ref(false)
window.addEventListener('store-opened', () => {
  void loadPrep(props.branch)
  opened.value = true
  setTimeout(() => { opened.value = false }, 6000)
})
</script>

<template>
  <div v-if="info?.preparing" class="prepbar no-print" data-testid="prep-banner">
    <span class="grow">{{ owner ? t('og.banner') : t('op.banner_staff') }}</span>
    <router-link v-if="owner" class="btn small primary" to="/merchant/start" data-testid="prep-guide">{{ t('og.nav') }}<template v-if="progress"> {{ progress }}</template></router-link>
  </div>
  <div v-else-if="opened" class="banner ok no-print" style="border-radius:0" data-testid="prep-opened">{{ t('op.opened') }}</div>
</template>

<style scoped>
.prepbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; background: var(--warn-soft); color: var(--warn); padding: 8px 16px; font-size: 14px; border-bottom: 1px solid #f3dfa8; }
.prepbar .grow { min-width: 200px; }
</style>
