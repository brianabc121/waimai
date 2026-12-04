<script lang="ts">
// The scale, once for the whole app: a port can be opened only once, and the
// desk and the packing panel both weigh with it.
import { ref } from 'vue'
import { Scale } from '../../scale'

const live = ref<number | null>(null), on = ref(false)
const takers = new Set<(g: number) => void>()
let scale: Scale | null = null
function shared(): Scale {
  scale ??= new Scale(r => { live.value = r.g }, g => { for (const f of takers) f(g) }, () => { on.value = false; live.value = null })
  return scale
}
</script>

<script setup lang="ts">
// 电子秤 (快递集运第四批, docs/PARCEL_DESIGN.md §19): a button that connects
// the scale (Chrome or Edge on a computer), then shows what is on it; every
// steady weight goes out as `weight` (grams) to whoever shows this button.
// Phones and other browsers do not show it: the weight is typed as before.
import { onBeforeUnmount, onMounted } from 'vue'
import { t } from '../../i18n'
import { BAUDS, scaleBaud, scaleSupported, setScaleBaud } from '../../scale'
import './parcelTools'

const emit = defineEmits<{ weight: [g: number] }>()
const can = scaleSupported()
const baud = ref(scaleBaud()), error = ref('')
const take = (g: number) => emit('weight', g)
onMounted(() => takers.add(take))
onBeforeUnmount(() => takers.delete(take))

async function connect() {
  error.value = ''
  setScaleBaud(baud.value)
  try { await shared().connect(baud.value); on.value = true }
  catch (e) { if ((e as Error).name !== 'NotFoundError') error.value = t('jy.sc.fail') }
}
const kgText = (g: number) => `${(g / 1000).toFixed(3)} kg`
</script>

<template>
  <div v-if="can" class="scale" data-testid="scale">
    <template v-if="on">
      <span class="dot"></span><b data-testid="scale-live">{{ live == null ? '—' : kgText(live) }}</b>
      <span class="muted small">{{ t('jy.sc.on') }}</span>
    </template>
    <template v-else>
      <button type="button" class="btn small" data-testid="scale-connect" @click="connect">{{ t('jy.sc.connect') }}</button>
      <select v-model.number="baud" class="baud" :title="t('jy.sc.baud')"><option v-for="b in BAUDS" :key="b" :value="b">{{ b }}</option></select>
    </template>
    <span v-if="error" class="small bad-t">{{ error }}</span>
  </div>
</template>

<style scoped>
.scale { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.dot { width: 8px; height: 8px; border-radius: 50%; background: #16a34a; }
.baud { width: auto; padding: 4px 6px; font-size: 12px; }
.bad-t { color: var(--red, #c0392b); }
</style>
