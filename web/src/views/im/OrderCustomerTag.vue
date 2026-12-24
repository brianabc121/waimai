<script setup lang="ts">
// Beside "联系顾客" in the order popup (docs/IM_UX_DESIGN.md §6.18): whether
// the order's customer has an account ("未注册": nobody to write to, call
// them), and online or how long ago. Asked again every 30 seconds while shown.
import { onBeforeUnmount, ref, watch } from 'vue'
import { get } from '../../api'
import { extend, t } from '../../i18n'
import { now, presenceText, type Presence } from '../../presence'
import ShopLevel from '../../level/ShopLevel.vue'

extend({
  'onl.registered': ['已注册', 'Has an account'],
  'onl.unregistered': ['未注册', 'No account'],
})

const props = defineProps<{ bid: number; order: number }>()
// got: whether the order was placed with an account (the order popup lets
// the store open the customer's card then)
const emit = defineEmits<{ got: [registered: boolean] }>()
// lv: their level on the platform as stores see it (docs/USER_LEVEL_DESIGN.md §10)
const got = ref<{ registered: boolean; presence?: Presence; lv?: number } | null>(null)
// numbered: the answer for an order shown before is dropped
let seq = 0
async function load() {
  const n = ++seq
  const r = await get<{ registered: boolean; presence?: Presence; lv?: number }>(`/merchant/branches/${props.bid}/orders/${props.order}/presence`).catch(() => null)
  if (n === seq && r) {
    if (!got.value || got.value.registered !== r.registered) emit('got', r.registered)
    got.value = r
  }
}
watch(() => props.order, () => { got.value = null; void load() }, { immediate: true })
const timer = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, 30000)
onBeforeUnmount(() => clearInterval(timer))

const state = () => !got.value?.registered ? 'none' : got.value.presence?.online ? 'online' : got.value.presence ? 'seen' : 'account'
</script>

<template>
  <template v-if="got">
    <span class="oct" :class="state()" data-testid="order-cust-tag" :data-state="state()">
      <template v-if="!got.registered">{{ t('onl.unregistered') }}</template>
      <template v-else-if="got.presence">{{ presenceText(got.presence, '', now) }}</template>
      <template v-else>{{ t('onl.registered') }}</template>
    </span>
    <ShopLevel :lv="got.lv" />
  </template>
</template>

<style scoped>
.oct { display: inline-flex; align-items: center; gap: 4px; padding: 1px 8px; border-radius: 999px; font-size: 12px; line-height: 18px; white-space: nowrap;
  background: #f3efe9; color: #7a6a5c; border: 1px solid #e6ddd2; }
.oct.online { background: #e8f6ec; color: #18794e; border-color: #bfe5cb; }
.oct.online::before { content: ''; width: 7px; height: 7px; border-radius: 50%; background: #2fb344; }
.oct.none { background: #fff; color: #9a8b7e; border-style: dashed; }
</style>
