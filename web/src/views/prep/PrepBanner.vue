<script setup lang="ts">
// The bar on top of every page of the back office while the store gets ready
// (docs/MERCHANT_SIGNUP_DESIGN.md §6.1). The owner is led to the opening
// guide, where trying an order and opening the store happen; everyone else
// is only told.
import '../signup/signupStrings'
import '../start/startStrings'
import '../start/newStoreStrings'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { t } from '../../i18n'
import { guide } from '../../onboarding'
import { loadPrep, prep, restoreStore } from '../../prep'

const props = defineProps<{ branch: number; owner: boolean }>()

watch(() => props.branch, b => { if (b) void loadPrep(b) }, { immediate: true })
const info = computed(() => prep.branch === props.branch ? prep.info : null)
const progress = computed(() => props.owner && guide.branch === props.branch && guide.info ? `${guide.info.done}/${guide.info.total}` : '')

// a store archived because it never opened: the owner brings it back (§8.7)
const error = ref(''), busy = ref(false)
async function restore() {
  busy.value = true; error.value = ''
  try { await restoreStore(props.branch) } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// opened from the guide: the bar says so for a moment
const opened = ref(false)
let openedTimer = 0
function onOpened() {
  void loadPrep(props.branch)
  opened.value = true
  clearTimeout(openedTimer)
  openedTimer = window.setTimeout(() => { opened.value = false }, 6000)
}
// listened to while the bar is there, not after (review 5b80f72 F02-35)
window.addEventListener('store-opened', onOpened)
onBeforeUnmount(() => { window.removeEventListener('store-opened', onOpened); clearTimeout(openedTimer) })
</script>

<template>
  <div v-if="info?.archived" class="prepbar bad no-print" data-testid="prep-archived">
    <span class="grow">{{ owner ? t('ns.archived') : t('ns.archived_staff') }}<template v-if="error"> {{ error }}</template></span>
    <button v-if="owner" class="btn small primary" :disabled="busy" data-testid="prep-restore" @click="restore">{{ t('ns.restore') }}</button>
  </div>
  <div v-else-if="info?.preparing" class="prepbar no-print" data-testid="prep-banner">
    <span class="grow">{{ owner ? (info.open_requested_at ? t('ns.asked') : t('og.banner')) : t('op.banner_staff') }}</span>
    <router-link v-if="owner" class="btn small primary" to="/merchant/start" data-testid="prep-guide">{{ t('og.nav') }}<template v-if="progress"> {{ progress }}</template></router-link>
  </div>
  <div v-else-if="opened" class="banner ok no-print" style="border-radius:0" data-testid="prep-opened">{{ t('op.opened') }}</div>
</template>

<style scoped>
.prepbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; background: var(--warn-soft); color: var(--warn); padding: 8px 16px; font-size: 14px; border-bottom: 1px solid #f3dfa8; }
.prepbar .grow { min-width: 200px; }
.prepbar.bad { background: var(--bad-soft, #fdecea); color: var(--bad); border-bottom-color: #f2c4bd; }
</style>
