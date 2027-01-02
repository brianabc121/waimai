<script setup lang="ts">
// 陌生消息 (docs/CONTACTS_DESIGN.md §6, mockup 02): who wrote in private and
// is no contact, apart from the chats, until each is taken or let be
// (groups/MemberChatPage.vue); among them who found the customer's Telegram
// bot by themselves (docs/TELEGRAM_DESIGN.md HT10, telegram/TgChat.vue). Nobody who wrote sees that this was looked at.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { avatarOf } from '../../face'
import { contactError, strangers, type StrangerRow } from '../../people'
import { when } from '../../inbox'
import { dmPath, talkLast } from '../../im/rowTalk'
import { inPane } from '../../im/pane'
import { teleLast, telePath } from '../../im/teleTalk'
import type { TeleChat } from '../../telegram'
import TgBadge from '../telegram/TgBadge.vue'
import './people.css'

// beat: what the inbox says of the strangers: it changed, so did the list
const props = defineProps<{ beat: unknown }>()
const emit = defineEmits<{ n: [n: number] }>()
const route = useRoute()
const pane = inPane()
// one line of the list: d a private chat, g someone on Telegram
interface Line { key: string; to: string; id: number; at: string; unread: number; d?: StrangerRow; g?: TeleChat }
const list = ref<Line[] | null>(null), error = ref('')
let seq = 0
async function load() {
  const mine = ++seq
  try {
    const r = await strangers()
    if (mine !== seq) return
    list.value = [
      ...r.strangers.map(d => ({ key: 'd' + d.id, to: dmPath(d.id), id: d.id, at: d.last_at, unread: d.unread, d })),
      ...(r.telegram ?? []).map(g => ({ key: 'g' + g.id, to: telePath(g.id), id: g.id, at: g.last_at ?? '', unread: g.unread, g })),
    ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
    error.value = ''
    emit('n', list.value.length)
  } catch (e) { if (mine === seq) error.value = contactError(e) }
}
onMounted(load)
watch(() => JSON.stringify(props.beat ?? null), () => { void load() })
defineExpose({ load })
const tone = (s: string) => 't' + [...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
const empty = computed(() => !!list.value && !list.value.length)
</script>

<template>
  <div class="pl" data-testid="strangers">
    <p class="pl-note">{{ t('ct.s_note') }}</p>
    <div v-if="error" class="banner bad pl-err">{{ error }}</div>
    <router-link v-for="r in list ?? []" :key="r.key" :to="r.to" class="pl-row" :class="{ on: pane && route.path === r.to }" :data-testid="r.g ? 'stranger-tele' : 'stranger-row'" :data-id="r.id">
      <template v-if="r.d">
        <span class="pl-ava" :class="tone(r.d.other.name)"><img v-if="avatarOf(r.d.other)" :src="avatarOf(r.d.other)" alt="" loading="lazy" /><template v-else>{{ [...r.d.other.name][0] }}</template></span>
        <span class="pl-mid">
          <span class="pl-nm"><b>{{ r.d.other.name }}</b><em v-if="r.d.new" class="pl-tag n" data-testid="stranger-new">{{ t('ct.s_new') }}</em></span>
          <span class="pl-last">{{ talkLast(r.d) }}</span>
          <span v-if="r.d.group" class="pl-sub">{{ t('ct.s_group', { name: r.d.group }) }}</span>
        </span>
      </template>
      <template v-else-if="r.g">
        <TgBadge :name="r.g.name" :size="48" />
        <span class="pl-mid">
          <span class="pl-nm"><b>{{ r.g.name }}</b></span>
          <span class="pl-last">{{ teleLast(r.g) }}</span>
          <span class="pl-sub"><em class="pl-tag g">Telegram</em> {{ r.g.username ? '@' + r.g.username : '' }}</span>
        </span>
      </template>
      <span class="pl-side"><span class="tm">{{ when(r.at) }}</span><span v-if="r.unread" class="pl-num">{{ r.unread > 99 ? '99+' : r.unread }}</span></span>
    </router-link>
    <p v-if="empty" class="pl-empty" data-testid="strangers-none">{{ t('ct.s_none') }}</p>
    <p v-else-if="list" class="pl-foot">{{ t('ct.s_foot') }}</p>
    <p v-else-if="!error" class="pl-foot">{{ t('loading') }}</p>
  </div>
</template>
