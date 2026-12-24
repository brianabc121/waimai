<script setup lang="ts">
// The notices: order updates, answers from the platform, wallet changes. They
// are one row of the messages (docs/IM_UX_DESIGN.md §5.8); this is that row
// opened, the same list as before.
import { watch, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import MePage from '../me/MePage.vue'
import { dateTime, describe, me, messageText, myMessages, readMessages, type Message } from '../me/me'
import '../../inbox'

const router = useRouter()
const list = ref<Message[] | null>(null)
const more = ref(false), error = ref('')
async function load(reset = false) {
  try {
    const r = await myMessages(reset ? 0 : list.value?.length ?? 0)
    // a notice that came meanwhile moves the rest down one: the one read
    // again is not shown twice (review 5b80f72 F10a-20)
    const had = new Set((list.value ?? []).map(m => m.id))
    list.value = reset ? r.messages : [...(list.value ?? []), ...r.messages.filter(m => !had.has(m.id))]
    more.value = r.more
  } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, id => { if (id) void load(true) }, { immediate: true })

// what is read here comes off the numbers at once; the server says the rest next time
function less(n: number) {
  if (!me.profile) return
  me.profile.unread = Math.max(0, me.profile.unread - n)
  me.profile.inbox_unread = Math.max(0, (me.profile.inbox_unread ?? 0) - n)
}
async function open(m: Message) {
  if (!m.read) {
    m.read = true
    less(1)
    await readMessages(m.id).catch(() => null)
  }
  if (m.link.startsWith('/') && !m.link.startsWith('//')) void router.push(m.link)
}
async function readAll() {
  await readMessages().catch(() => null)
  list.value?.forEach(m => { m.read = true })
  less(me.profile?.unread ?? 0)
}
</script>

<template>
  <MePage :title="t('ix.notices')" back="/messages" active="messages">
    <template #right><button v-if="me.profile?.unread" class="btn link small" data-testid="msg-read-all" @click="readAll">{{ t('mm.read_all') }}</button></template>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="list && !list.length" class="card empty" data-testid="msg-empty">{{ t('mm.none') }}</div>
    <button v-for="m in list ?? []" :key="m.id" class="card msg" :class="{ unread: !m.read }" data-testid="msg" :data-kind="m.kind" @click="open(m)">
      <div class="row between"><span class="tag" :class="m.kind === 'order' ? 'brand' : m.kind === 'wallet' ? 'ok' : 'info'">{{ t(m.key?.startsWith('level.') ? 'mm.kind_level' : 'mm.kind_' + m.kind) }}</span>
        <span class="small muted">{{ dateTime(m.created_at) }}</span></div>
      <b><i v-if="!m.read" class="dot"></i>{{ messageText(m).title }}</b>
      <p v-if="messageText(m).body" class="small muted" style="white-space:pre-wrap">{{ messageText(m).body }}</p>
    </button>
    <button v-if="more" class="btn block" @click="load()">{{ t('mm.load_more') }}</button>
  </MePage>
</template>

<style scoped>
.msg { display: grid; gap: 6px; text-align: start; width: 100%; cursor: pointer; }
.msg b { font-size: 14px; font-weight: 600; } .msg:not(.unread) b { font-weight: 500; color: var(--muted); }
.dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: #e5352b; margin-inline-end: 6px; vertical-align: 1px; }
</style>
