<script setup lang="ts">
// The customer's conversation with someone on Telegram (/me/telegram/<id>,
// docs/TELEGRAM_DESIGN.md HT8, mockups 02 and 04): who it is over the
// messages, and their information behind the name, beside it on a wide screen.
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { aboutPath, showAbout } from '../../im/pane'
import { useLive } from '../../live'
import { TELE_HOME, teleBase, teleSub, type TeleView } from '../../telegram'
import TgBadge from './TgBadge.vue'
import TgChat from './TgChat.vue'
import '../chat/chatpage.css'
import '../im/im.css'

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const id = Number(props.id), base = teleBase()
const v = ref<TeleView | null>(null), pane = ref<InstanceType<typeof TgChat> | null>(null), ready = ref(false)
const find = typeof route.query.find === 'string' ? route.query.find : undefined
const live = useLive(() => ready.value ? '/customer/events' : null, async () => { await pane.value?.load() }, { quiet: true, told: () => !!v.value, whole: 2 * 60_000, about: c => c === `telegram:${id}` || c === 'telegram:0' })
onMounted(async () => {
  if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
  ready.value = true
  live.reconnect()
  document.title = t('tele.tag')
})
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/messages') }
</script>

<template>
  <div class="phone chatpage warm" data-testid="tele-page" :data-id="id">
    <header class="ch-bar">
      <button type="button" :aria-label="t('back')" data-testid="tele-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <a v-if="v" class="ch-who" :href="aboutPath('telegram', id)" data-testid="tele-who" @click.prevent="showAbout(router, 'telegram', id)">
        <TgBadge :name="v.name" :size="38" />
        <span class="ch-ttl"><span class="ch-name"><b data-testid="tele-name">{{ v.name }}</b></span><small>{{ teleSub(v) }}</small></span></a>
      <b v-else class="ch-who">{{ t('tele.tag') }}</b>
      <span class="right row"><button v-if="v" type="button" class="ch-call" :aria-label="t('ix.ab_title')" :title="t('ix.ab_title')" data-testid="tele-info" @click="showAbout(router, 'telegram', id)">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg></button></span>
    </header>
    <TgChat v-if="ready" ref="pane" :base="base" :id="id" side="customer" :draft-key="`telegram:${id}`" :find="find" :fix="TELE_HOME" @view="w => (v = w)" @left="goBack" />
  </div>
</template>
