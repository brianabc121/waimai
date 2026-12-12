<script setup lang="ts">
// "用料" of a head office good at a store (docs/CHAIN_DESIGN.md §7.7): what
// the head office wrote, locked; the store sets how many it has of a good
// sold by the piece (and 每天补到 N 份), or its own 仅剩 N 份 where it may.
import { ref } from 'vue'
import { t } from '../i18n'
import type { Item } from '../types'
import ItemStock from './stock/ItemStock.vue'

defineProps<{ item: Item; base: string; cur: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const sref = ref<InstanceType<typeof ItemStock> | null>(null)
const busy = ref(false)
async function save() {
  busy.value = true
  const ok = await sref.value?.save()
  busy.value = false
  if (ok) emit('saved')
}
</script>

<template>
  <div class="ckdesk-mask" data-testid="hq-item-stock" @click.self="emit('close')">
    <aside class="ckdesk hs">
      <div class="row between ckdesk-h"><b>{{ item.name }}</b><button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="hs-body">
        <ItemStock ref="sref" :base="base" :item-id="item.id" :cur="cur" />
        <div class="row hs-foot">
          <button type="button" class="btn" @click="emit('close')">{{ t(sref?.settable ? 'cancel' : 'close') }}</button>
          <button v-if="sref?.settable" type="button" class="btn primary" :disabled="busy" data-testid="hq-item-stock-save" @click="save">{{ t('save') }}</button>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.hs { width: min(560px, 100vw); }
.hs-body { padding: 4px 16px 16px; display: grid; gap: 10px; overflow: auto; }
.hs-foot { gap: 8px; justify-content: flex-end; }
</style>
