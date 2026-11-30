<script setup lang="ts">
// "二手交易见面点" (docs/SECONDHAND_JOBS_DESIGN.md §6.5, third part): a store
// offers its door as a public, bright, busy place for neighbours to meet and
// hand over what they sold. The store takes no part in the sale; it only
// shows up as a choice when two people set a time to meet nearby.
import { ref, watch } from 'vue'
import { put } from '../api'
import { t } from '../i18n'
import { marketError } from '../market'
import type { Branch } from '../types'

const props = defineProps<{ branch: Branch }>()
const emit = defineEmits<{ saved: [on: boolean] }>()
const on = ref(false), busy = ref(false), error = ref('')
watch(() => props.branch, b => { on.value = !!b.meet_spot }, { immediate: true })

async function flip() {
  busy.value = true; error.value = ''
  try {
    const r = await put<{ meet_spot: boolean }>(`/merchant/branches/${props.branch.id}/meet-spot`, { on: !on.value })
    on.value = r.meet_spot; emit('saved', r.meet_spot)
  } catch (e) { error.value = marketError(e) }
  busy.value = false
}
</script>

<template>
  <div class="ox-panel stack" data-testid="meet-spot-card">
    <div class="ox-panel-h" style="margin:0"><h2>🤝 {{ t('xz.ms.title') }}</h2><span class="grow"></span>
      <label class="sw"><input type="checkbox" :checked="on" :disabled="busy" data-testid="meet-spot-toggle" @change="flip" /><span>{{ on ? t('xz.ms.on') : t('xz.ms.off') }}</span></label></div>
    <p class="muted small" style="margin:0">{{ t('xz.ms.hint') }}</p>
    <ul class="small muted">
      <li>{{ t('xz.ms.p1') }}</li><li>{{ t('xz.ms.p2') }}</li><li>{{ t('xz.ms.p3') }}</li>
    </ul>
    <div v-if="error" class="banner bad" data-testid="meet-spot-error">{{ error }}</div>
  </div>
</template>

<style scoped>
.sw { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; font-weight: 600; }
.sw input { width: 18px; height: 18px; }
ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 2px; line-height: 1.6; }
</style>
