<script setup lang="ts">
// The link a store sends to someone on Telegram (/tg/link/<code>): signed in
// and confirmed once, and the staff can tell which of their customers it is
// (docs/TELEGRAM_DESIGN.md §7). Telegram gives no phone number, so this is
// the only way to know.
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { storePath } from '../../site'
import { teleError } from '../../telegram'
import MePage from '../me/MePage.vue'
import TgBadge from './TgBadge.vue'

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const info = ref<{ store: string; slug: string; tg_name: string; done: boolean } | null>(null)
const gone = ref(false), error = ref(''), busy = ref(false)
async function load() {
  try { info.value = await get(`/telegram-link/${props.code}`) } catch (e) { if (e instanceof ApiError && e.status === 404) gone.value = true; else error.value = teleError(e) }
}
onMounted(async () => { await loadCustomer(); await load() })
async function yes() {
  if (!(await loadCustomer())) { await router.push(loginRoute(route.fullPath, info.value?.slug)); return }
  busy.value = true; error.value = ''
  try { await post(`/telegram-link/${props.code}`); await load() } catch (e) { error.value = teleError(e) }
  busy.value = false
}
</script>

<template>
  <MePage :title="info?.store || t('tele.lk_h')" open back="/" layout="narrow">
    <div class="card tlk" data-testid="tele-link-page" :data-done="info?.done">
      <div v-if="error" class="banner bad">{{ error }}</div>
      <p v-if="gone" data-testid="tele-link-gone">{{ t('tele.lk_gone') }}</p>
      <template v-else-if="info">
        <TgBadge :name="info.tg_name || '?'" :size="64" /><h2>{{ info.tg_name }}</h2>
        <p>{{ info.done ? t('tele.lk_done') : t('tele.lk_p', { tg: info.tg_name, store: info.store }) }}</p>
        <div class="tlk-acts"><template v-if="!info.done"><button type="button" class="btn big" data-testid="tele-link-no" @click="router.replace(storePath(info.slug))">{{ t('tele.lk_no') }}</button>
          <button type="button" class="btn primary big" :disabled="busy" data-testid="tele-link-yes" @click="yes">{{ t('tele.lk_yes') }}</button></template>
          <router-link v-else class="btn primary big" :to="storePath(info.slug)" data-testid="tele-link-store">{{ t('tele.lk_store') }}</router-link></div>
      </template>
      <p v-else-if="!error" class="muted">{{ t('loading') }}</p>
    </div>
  </MePage>
</template>

<style scoped>
.tlk { display: grid; justify-items: center; text-align: center; gap: 10px; padding: 24px 18px !important; } .tlk h2 { margin: 0; } .tlk p { margin: 0; line-height: 1.65; max-width: 420px; }
.tlk-acts { display: flex; gap: 10px; margin-top: 8px; } .tlk-acts .btn { display: grid; place-items: center; text-decoration: none; }
</style>
