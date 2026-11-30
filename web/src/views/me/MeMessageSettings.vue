<script setup lang="ts">
// "我的 > 消息设置" (docs/CARD_MESSAGE_DESIGN.md §8.3): one switch for every
// store's offers, and the stores said no to one by one, each with a way back.
// Messages about an order and staff replies never stop; only offers do.
import { ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { cardOptIn, messageSettings, setPromoOn, type MessageSettings } from '../../cardSends'
import MePage from './MePage.vue'
import { describe, me } from './me'

const set = ref<MessageSettings | null>(null), error = ref(''), busy = ref(false)
async function load() {
  try { set.value = await messageSettings() } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, id => { if (id) void load() }, { immediate: true })

async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); await load() } catch (e) { error.value = describe(e) }
  busy.value = false
}
const toggle = (on: boolean) => run(() => setPromoOn(on))
const restore = (brand: number) => run(() => cardOptIn(brand))
const day = (at: string) => new Date(at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' })
</script>

<template>
  <MePage :title="t('mst.title')" back="/me/messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="mst-error">{{ error }}</div>
    <template v-if="set">
      <div class="card me-rows">
        <label class="mst-on"><span>{{ t('mst.promo_on') }}</span>
          <input type="checkbox" class="switch" :checked="set.promo_on" :disabled="busy" data-testid="mst-promo-on"
            @change="toggle(($event.target as HTMLInputElement).checked)" /></label>
      </div>
      <p class="note mst-note">{{ t('mst.promo_hint') }}</p>

      <h3 class="mst-h">{{ t('mst.optouts') }}</h3>
      <div v-if="!set.optouts.length" class="card empty" data-testid="mst-optouts-none">{{ t('mst.optouts_none') }}</div>
      <div v-else class="card me-rows">
        <div v-for="o in set.optouts" :key="o.brand_id" class="mst-row" data-testid="mst-optout" :data-brand="o.brand_id">
          <span class="me-logo mst-logo">{{ o.store.slice(0, 1) }}</span>
          <span class="grow"><b>{{ o.store }}</b><small>{{ day(o.at) }}</small></span>
          <button type="button" class="pill" :disabled="busy" data-testid="mst-restore" @click="restore(o.brand_id)">{{ t('mst.restore') }}</button>
        </div>
      </div>
    </template>
  </MePage>
</template>

<style scoped>
.mst-on { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 13px 14px; cursor: pointer; }
.mst-note { margin: 0; padding: 0 6px; }
.mst-h { margin: 8px 6px 0; font-size: 14px; font-weight: 600; color: var(--muted); }
.mst-row { display: flex; align-items: center; gap: 10px; cursor: default; }
.mst-row b { display: block; font-size: 14px; font-weight: 600; overflow-wrap: anywhere; }
.mst-row small { display: block; color: var(--muted); font-size: 12px; margin-top: 2px; }
.mst-logo { width: 28px; height: 28px; border-radius: 8px; font-size: 13px; }
.grow { flex: 1; min-width: 0; }
.switch { appearance: none; -webkit-appearance: none; width: 46px; height: 26px; border-radius: 13px; background: #d9d2c8; position: relative; cursor: pointer; flex: none; border: 0; padding: 0; margin: 0; }
.switch::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; box-shadow: 0 1px 2px rgba(0,0,0,.2); }
.switch:checked { background: var(--brand); } .switch:checked::after { inset-inline-start: 23px; }
</style>
