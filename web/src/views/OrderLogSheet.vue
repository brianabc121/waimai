<script setup lang="ts">
// 订单记录: everything that was done to an order, newest first, and its amounts (docs/ORDER_ACTIONS_DESIGN.md §10),
// in a dialog of its own over the order details.
import { nextTick, onMounted, ref } from 'vue'
import { t } from '../i18n'
import '../orderEdit'
import type { Order } from '../types'
import OrderChangeLog from './OrderChangeLog.vue'

defineProps<{ order: Order }>()
const emit = defineEmits<{ close: [] }>()
const box = ref<HTMLElement | null>(null)
onMounted(() => { void nextTick(() => requestAnimationFrame(() => box.value?.focus({ preventScroll: true }))) })
</script>

<template>
  <div class="ols-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')">
    <section ref="box" class="ols" role="dialog" aria-modal="true" aria-labelledby="ols-title" tabindex="-1" data-testid="order-log">
      <header class="ols-head">
        <div><h2 id="ols-title">{{ t('oe.l.order') }}</h2><p>{{ order.public_no }}</p></div>
        <button type="button" class="ols-x" :aria-label="t('close')" data-testid="order-log-close" @click="emit('close')">×</button>
      </header>
      <div class="ols-body">
        <OrderChangeLog :order-id="order.id" :version="order.version" :timezone="order.timezone" :currency="order.currency" amounts />
      </div>
    </section>
  </div>
</template>

<style scoped>
/* the order details' colours, as RiderPickSheet */
.ols-mask { position: fixed; inset: 0; z-index: 60; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.ols { width: min(560px, 100%); height: min(640px, calc(100vh - 32px)); display: flex; flex-direction: column; box-sizing: border-box; overflow: hidden;
  background: #fffdf9; border: 1px solid #ebe2d7; border-radius: 16px; box-shadow: 0 24px 60px rgba(40, 20, 10, .28), 0 2px 8px rgba(40, 20, 10, .08); }
.ols:focus { outline: none; }
.ols-head { flex: none; display: flex; align-items: flex-start; gap: 12px; padding: 18px 20px 12px; }
.ols-head > div { flex: 1; min-width: 0; }
.ols-head h2 { margin: 0; font-size: 18px; font-weight: 800; line-height: 1.3; }
.ols-head p { margin: 3px 0 0; color: #7a6c62; font-size: 13px; }
.ols-x { flex: none; width: 36px; height: 36px; border: 1px solid #ebe2d7; border-radius: 9px; background: #fff; color: var(--ink); font: inherit; font-size: 20px; line-height: 1; cursor: pointer; }
.ols-x:focus-visible { outline: 2px solid #963c25; outline-offset: 2px; }
.ols-body { flex: 1; min-height: 0; padding: 4px 20px 20px; overflow-y: auto; overscroll-behavior: contain; }
@media (max-width: 575px) {
  .ols-mask { place-items: end stretch; padding: 0; }
  .ols { width: 100%; height: 88dvh; border-radius: 16px 16px 0 0; border-inline: 0; border-block-end: 0; }
  .ols-body { padding-block-end: calc(20px + env(safe-area-inset-bottom)); }
}
</style>
