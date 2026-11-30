<script setup lang="ts">
// "Sending GIFs needs the store membership" (docs/STICKER_DESIGN.md §7.2):
// shown when a store without it taps a locked GIF, or when the server
// refused one. The owner can ask the platform from here: the platform's
// conversation opens with the sentence filled in, sent only when they tap
// send. Others are told to ask the owner.
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { currentRole } from '../../session'

const props = defineProps<{ bid: number; owner: boolean; customer?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
const price = ref('')
onMounted(async () => {
  if (!props.owner || !props.bid) return
  const r = await get<{ settings: { price_note: string } }>(`/merchant/branches/${props.bid}/membership`).catch(() => null)
  price.value = r?.settings.price_note ?? ''
})
async function ask() {
  await post(`/merchant/branches/${props.bid}/membership/ask`).catch(() => null)
  emit('close')
  void router.push({ path: '/merchant/support', query: { say: t('mbr.ask_text', { store: currentRole()?.branch_name ?? '' }) } })
}
</script>

<template>
  <div class="stb-bg" data-testid="sticker-lock" @click.self="emit('close')">
    <div class="stb stl" role="dialog" :aria-label="t('stk.lock_title')">
      <b class="stl-h">🔒 {{ customer ? t('stk.lock_customer') : t('stk.lock_title') }}</b>
      <template v-if="!customer">
        <p>{{ t('stk.lock_can') }}</p>
        <div v-if="owner" class="stl-price"><small>{{ t('stk.lock_price') }}</small><span>{{ price || t('mbr.price_ask') }}</span></div>
        <p v-else data-testid="sticker-lock-staff">{{ t('stk.lock_staff') }}</p>
      </template>
      <div class="stb-acts">
        <template v-if="owner && !customer">
          <button type="button" class="btn" @click="emit('close')">{{ t('stk.lock_later') }}</button>
          <button type="button" class="btn primary" data-testid="sticker-lock-ask" @click="ask">{{ t('stk.lock_owner_go') }}</button>
        </template>
        <button v-else type="button" class="btn primary" data-testid="sticker-lock-ok" @click="emit('close')">{{ t('stk.lock_ok') }}</button>
      </div>
      <router-link v-if="owner && !customer" to="/merchant/membership" class="small" @click="emit('close')">{{ t('stk.lock_more') }} ›</router-link>
    </div>
  </div>
</template>

<style>
.stl { align-items: stretch; text-align: start; gap: 10px; }
.stl p { margin: 0; font-size: 14px; color: #4b4f56; line-height: 1.5; }
.stl-h { font-size: 16px; }
.stl-price { background: #faf6ee; border-radius: 10px; padding: 8px 10px; display: flex; flex-direction: column; gap: 2px; font-size: 14px; white-space: pre-wrap; }
.stl-price small { color: #8a6d3b; }
.stl .stb-acts { justify-content: flex-end; }
</style>
