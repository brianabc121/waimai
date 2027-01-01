<script setup lang="ts">
// The shift filter of the work-summary pages (docs/SHIFT_DESIGN.md §7):
// shown once the store uses work shifts (班次 on, docs/MERCHANT_FEATURES_DESIGN.md
// F14), picks a shift by its name.
import { computed } from 'vue'
import { featureOn } from '../../features'
import { t } from '../../i18n'
import { workShifts } from '../../workShifts'

const shift = defineModel<string>({ required: true })
const names = computed(() => featureOn('work_shifts') ? (workShifts.value?.current?.shifts ?? []).map(x => x.name) : [])
</script>

<template>
  <label v-if="names.length" class="wsfilter"><span class="muted small">{{ t('wc.filter') }}</span>
    <select v-model="shift" data-testid="ws-filter"><option value="">{{ t('ws.all') }}</option><option v-for="n in names" :key="n" :value="n">{{ n }}</option></select></label>
</template>
