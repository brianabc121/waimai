<script setup lang="ts">
// Who someone on Telegram is, as far as Telegram tells a bot (mockup 04):
// the name, the username, the language of their app, how they came; one's
// own note for them, the contacts, muting, reporting and blocking. A column
// beside the conversation, or a page of its own on a phone. A store's shows
// the customer once they said that the account is theirs.
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { touched } from '../../im/local'
import { contactsChanged } from '../../people'
import { langName, saveTeleChat, teleCame, teleChat, teleError, TELE_REMARK_MAX, type TeleView } from '../../telegram'
import { latest } from '../../retry'
import ChatReport from '../chat/ChatReport.vue'
import TgBadge from './TgBadge.vue'
import '../im/im.css'

// given: the page has read it already; n: read again when it changes
const props = defineProps<{ base: string; id: number; side: 'customer' | 'store'; column?: boolean; given?: TeleView | null; n?: number }>()
const emit = defineEmits<{ close: []; changed: []; customer: [id: number]; card: [] }>() // card: send them the store's link
const router = useRouter()
const own = ref<TeleView | null>(null), error = ref(''), note = ref(''), busy = ref(false), reporting = ref(false)
const v = computed(() => props.given ?? own.value)
const turn = latest()
async function load() {
  if (props.given) return
  const mine = turn.next()
  try { const w = await teleChat(props.base, props.id); if (mine()) { own.value = w; error.value = '' } } catch (e) { if (mine()) error.value = teleError(e) }
}
watch(() => [props.base, props.id, props.n], () => void load(), { immediate: true })

async function save(p: { remark?: string; contact?: boolean; blocked?: boolean; linked?: false }) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await saveTeleChat(props.base, props.id, p); touched(); if (props.side === 'customer') contactsChanged(); emit('changed'); await load() } catch (e) { error.value = teleError(e) }
  busy.value = false
}
function remark() {
  const w = window.prompt(t(props.side === 'store' ? 'tele.remark_q_store' : 'tele.remark_q'), v.value?.remark ?? '')
  if (w !== null) void save({ remark: [...w.trim()].slice(0, TELE_REMARK_MAX).join('') })
}
function block() { if (v.value && (v.value.blocked || confirm(t('tele.block_q', { name: v.value.name })))) void save({ blocked: !v.value.blocked }) }
function unlink() { if (v.value && confirm(t('tele.a_wrong_q', { name: v.value.name }))) void save({ linked: false }) }
const day = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const rows = computed(() => !v.value ? [] : [
  [t('tele.a_user'), v.value.username ? '\u200e@' + v.value.username : ''], [t('tele.a_lang'), langName(v.value.lang, intlTag())],
  [t('tele.a_came'), teleCame(v.value)], [t('tele.a_since'), day(v.value.since)],
].filter(r => r[1]))
const pics = computed(() => (v.value?.messages ?? []).filter(m => m.kind === 'image' && m.small && !m.sticker && !m.recalled).slice(-4).reverse())
</script>

<template>
  <div class="ix-about tele-about" :class="{ side: column }" data-testid="tele-about">
    <button v-if="column" type="button" class="ab-x" :aria-label="t('close')" :title="t('close')" data-testid="tele-about-close" @click="emit('close')">×</button>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="tele-about-note">{{ note }}</div>
    <p v-if="!v" class="muted ab-gone">{{ error ? '' : t('loading') }}</p>
    <template v-else>
      <section class="ab-head">
        <TgBadge :name="v.name" :size="84" />
        <h2 data-testid="tele-about-name">{{ v.name }}</h2><p class="muted">{{ v.remark ? `${v.tg_name} · Telegram` : 'Telegram' }}</p>
        <div class="ab-acts">
          <button v-if="side === 'customer'" type="button" class="btn" :class="{ on: v.contact }" :disabled="busy" data-testid="tele-contact" @click="save({ contact: !v.contact })">{{ t(v.contact ? 'tele.added' : 'tele.add') }}</button>
          <button type="button" class="btn" :disabled="busy" data-testid="tele-remark" @click="remark">{{ t('tele.remark_do') }}</button>
        </div>
      </section>
      <section class="ab-sec">
        <div v-for="r in rows" :key="r[0]" class="ab-row"><span class="muted">{{ r[0] }}</span><span class="ta-v"><bdi>{{ r[1] }}</bdi></span></div>
        <button v-if="side === 'store' && v.linked" type="button" class="ab-row" data-testid="tele-linked" @click="emit('customer', v.linked)"><span class="muted">{{ t('tele.a_cust') }}</span><span class="ta-v">{{ v.linked_name || t('ch.guest') }} ›</span></button>
        <button v-if="side === 'store' && v.linked" type="button" class="ab-row" :disabled="busy" data-testid="tele-unlink" @click="unlink"><span class="muted">{{ t('tele.a_wrong') }}</span><span class="muted">›</span></button>
      </section>
      <section v-if="side === 'store' && !v.linked" class="ab-sec ta-who" data-testid="tele-unlinked"><b>{{ t('tele.a_who') }}</b><p>{{ t('tele.a_who_p') }}</p>
        <button v-if="!v.blocked && !v.gone" type="button" class="btn small" data-testid="tele-send-link" @click="emit('card')">{{ t('tele.a_who_go') }}</button></section>
      <section v-if="pics.length" class="ab-sec"><div class="ab-row ab-title">{{ t('tele.pics') }}</div><span class="ab-thumbs"><img v-for="m in pics" :key="m.id" :src="m.small" alt="" loading="lazy" /></span></section>
      <slot />
      <section class="ab-sec">
        <a v-if="v.username" class="ab-row" :href="`https://t.me/${v.username}`" target="_blank" rel="noopener noreferrer" data-testid="tele-open-them"><span>{{ t('tele.open_them') }}</span><span class="muted">›</span></a>
        <button type="button" class="ab-row" data-testid="tele-report" @click="reporting = true"><span>{{ t('tele.report') }}</span><span class="muted">›</span></button>
        <button type="button" class="ab-row bad" :disabled="busy" data-testid="tele-about-block" @click="block"><span>{{ t(v.blocked ? 'tele.unblock' : 'tele.s_block') }}</span></button>
      </section>
    </template>
    <ChatReport v-if="reporting" :path="`${base}/chats/${id}/report`" :title="t('tele.report')" :note="t('tele.report_note')" @close="reporting = false" @done="reporting = false; note = t('tele.reported')" />
  </div>
</template>

<style>
.tele-about .ab-head .tgav { margin-bottom: 8px; }
.tele-about .ab-acts .btn { border-radius: 999px; min-height: 34px; padding: 5px 14px; font-size: 13px; } .tele-about .ab-acts .btn.on { color: #18794e; border-color: #bfe0cb; }
.tele-about .ta-who { display: grid; gap: 6px; justify-items: start; padding: 12px 14px; } .tele-about .ta-who p { margin: 0; font-size: 13px; line-height: 1.6; color: #41637a; }
.tele-about .ta-v { text-align: end; min-width: 0; overflow-wrap: anywhere; }
</style>
