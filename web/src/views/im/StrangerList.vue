<script setup lang="ts">
// 陌生消息 (docs/CONTACTS_DESIGN.md §6, mockup 02): who wrote in private and
// is no contact, apart from the chats, until each is taken or let be
// (groups/MemberChatPage.vue). Nobody who wrote sees that this was looked at.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { avatarOf } from '../../face'
import { contactError, strangers, type StrangerRow } from '../../people'
import { when } from '../../inbox'
import { dmPath, talkLast } from '../../im/rowTalk'
import { inPane } from '../../im/pane'
import './people.css'

// beat: what the inbox says of the strangers: it changed, so did the list
const props = defineProps<{ beat: unknown }>()
const emit = defineEmits<{ n: [n: number] }>()
const route = useRoute()
const pane = inPane()
const list = ref<StrangerRow[] | null>(null), error = ref('')
let seq = 0
async function load() {
  const mine = ++seq
  try { const r = await strangers(); if (mine === seq) { list.value = r; error.value = ''; emit('n', r.length) } } catch (e) { if (mine === seq) error.value = contactError(e) }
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
    <router-link v-for="r in list ?? []" :key="r.id" :to="dmPath(r.id)" class="pl-row" :class="{ on: pane && route.path === dmPath(r.id) }" data-testid="stranger-row" :data-id="r.id">
      <span class="pl-ava" :class="tone(r.other.name)"><img v-if="avatarOf(r.other)" :src="avatarOf(r.other)" alt="" loading="lazy" /><template v-else>{{ [...r.other.name][0] }}</template></span>
      <span class="pl-mid">
        <span class="pl-nm"><b>{{ r.other.name }}</b><em v-if="r.new" class="pl-tag n" data-testid="stranger-new">{{ t('ct.s_new') }}</em></span>
        <span class="pl-last">{{ talkLast(r) }}</span>
        <span v-if="r.group" class="pl-sub">{{ t('ct.s_group', { name: r.group }) }}</span>
      </span>
      <span class="pl-side"><span class="tm">{{ when(r.last_at) }}</span><span v-if="r.unread" class="pl-num">{{ r.unread > 99 ? '99+' : r.unread }}</span></span>
    </router-link>
    <p v-if="empty" class="pl-empty" data-testid="strangers-none">{{ t('ct.s_none') }}</p>
    <p v-else-if="list" class="pl-foot">{{ t('ct.s_foot') }}</p>
    <p v-else-if="!error" class="pl-foot">{{ t('loading') }}</p>
  </div>
</template>
