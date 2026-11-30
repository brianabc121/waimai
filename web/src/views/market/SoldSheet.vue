<script setup lang="ts">
// "卖给了谁？" (docs/SECONDHAND_JOBS_DESIGN.md §6.4, screen 05): the seller
// picks the buyer among those who talked about it, or "not sold here".
import { onMounted, ref } from 'vue'
import { day } from '../../chat'
import { t } from '../../i18n'
import { listingDeals, marketError, setPhase, type DealRow } from '../../market'
import { avatarOf } from '../../posts'

const props = defineProps<{ id: number; title: string }>()
const emit = defineEmits<{ close: []; done: [] }>()
const rows = ref<DealRow[] | null>(null)
const pick = ref<number | null>(null), busy = ref(false), error = ref('')
onMounted(async () => {
  try { rows.value = (await listingDeals(props.id)).deals } catch (e) { error.value = marketError(e) }
})
async function go() {
  if (pick.value === null) return
  busy.value = true; error.value = ''
  try { await setPhase(props.id, 'sold', pick.value); emit('done') } catch (e) { error.value = marketError(e) }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask soldm" @click.self="emit('close')">
    <form class="sheet" data-testid="sold-sheet" @submit.prevent="go">
      <div class="sheet-head"><b>{{ t('xz.sold_to') }}</b></div>
      <div class="sheet-body">
        <p class="small muted sub">{{ title }} · {{ t('xz.sold_to_sub') }}</p>
        <div v-if="!rows && !error" class="muted">{{ t('loading') }}</div>
        <label v-for="r in rows ?? []" :key="r.id" class="who" :class="{ on: pick === r.id }" data-testid="sold-to" :data-thread="r.id">
          <input v-model="pick" type="radio" :value="r.id" />
          <img v-if="avatarOf(r.other)" :src="avatarOf(r.other)" alt="" class="ava" /><span v-else class="ava ph">{{ [...r.other.name][0] }}</span>
          <span class="grow"><b>{{ r.other.name }}</b><small class="muted">{{ day(r.last_at) }}</small></span>
        </label>
        <label class="who" :class="{ on: pick === 0 }" data-testid="sold-else"><input v-model="pick" type="radio" :value="0" /><span class="grow">{{ t('xz.sold_else') }}</span></label>
        <div v-if="error" class="banner bad small">{{ error }}</div>
      </div>
      <div class="sheet-foot"><button class="btn primary block" :disabled="pick === null || busy" data-testid="sold-go">{{ t('xz.sold') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.soldm { z-index: 85; }
.sub { margin: 0 0 6px; }
.who { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; cursor: pointer; }
.who input { width: 18px; height: 18px; accent-color: var(--red, #9b1c1c); }
.ava { flex: none; width: 34px; height: 34px; border-radius: 50%; object-fit: cover; }
.ava.ph { display: grid; place-items: center; background: #5f8a91; color: #fff; font-size: 14px; }
.grow { flex: 1; min-width: 0; display: grid; }
.grow b { font-weight: 500; }
.grow small { font-size: 12px; }
</style>
