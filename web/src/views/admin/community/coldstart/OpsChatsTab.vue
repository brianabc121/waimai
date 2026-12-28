<script setup lang="ts">
// 冷启动 › 私聊 (docs/OPS_API_DESIGN.md YY55, YY57, mockup 06): the accounts'
// conversations with customers. The scripts write through /ops/v1; one the
// customer asked a person for (转人工), or the script handed over, waits
// here for the platform's people. An administrator answering takes the
// conversation (the script only reads it then); "交回给程序" gives it back.
import '../../opsAdmin'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, post } from '../../../../api'
import { t } from '../../../../i18n'
import type { OpsChatItem, OpsChatMessage } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

const chats = ref<OpsChatItem[]>([]), more = ref(false), error = ref('')
const f = reactive({ human: 'yes', unread: false })
let asked = 0
async function load(next = false) {
  const n = ++asked
  try {
    const qs = new URLSearchParams({ human: f.human, offset: String(next ? chats.value.length : 0) })
    if (f.unread) qs.set('unread', '1')
    const r = await get<{ chats: OpsChatItem[]; more: boolean }>('/admin/ops/chats?' + qs)
    if (n !== asked) return
    chats.value = next ? [...chats.value, ...r.chats] : r.chats; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
watch(() => [f.human, f.unread], () => { void load() })
onMounted(load)

const sel = ref<{ chat: OpsChatItem; messages: OpsChatMessage[]; can_write: boolean } | null>(null)
const busy = ref(false), dErr = ref('')
// what is being written is of its conversation: opening another, it stays there
const drafts = reactive<Record<number, string>>({})
const body = computed({
  get: () => sel.value ? drafts[sel.value.chat.id] ?? '' : '',
  set: v => { if (sel.value) drafts[sel.value.chat.id] = v },
})
let opening = 0
async function open(c: OpsChatItem) {
  const n = ++opening
  dErr.value = ''
  try {
    const r = await get<NonNullable<typeof sel.value>>(`/admin/ops/chats/${c.id}`)
    if (n !== opening) return // another was opened meanwhile
    sel.value = r
    const i = chats.value.findIndex(x => x.id === c.id)
    if (i >= 0) chats.value[i] = { ...r.chat, unread: 0 }
  } catch (e) { if (n === opening) dErr.value = (e as Error).message }
}
// again reads the conversation again after something was done in it, when it
// is still the one open
const again = (c: OpsChatItem, was: number) => was === opening ? open(c) : undefined
async function send() {
  const s = sel.value, text = body.value.trim()
  if (!s || !text || busy.value) return
  if (!s.chat.human && !confirm(t('ad.ops.m.take_q'))) return
  busy.value = true; dErr.value = ''
  const was = opening
  try { await post(`/admin/ops/chats/${s.chat.id}/messages`, { body: text }); drafts[s.chat.id] = ''; await again(s.chat, was) } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
async function handback() {
  const s = sel.value
  if (!s || busy.value) return
  busy.value = true; dErr.value = ''
  const was = opening
  try { await post(`/admin/ops/chats/${s.chat.id}/handback`); await again(s.chat, was); void load() } catch (e) { dErr.value = (e as Error).message }
  busy.value = false
}
const lastLine = (c: OpsChatItem) => c.last_text === '[recalled]' ? t('ad.ops.m.recalled') : c.last_text
const evText = (m: OpsChatMessage) => { const k = 'ad.ops.m.ev.' + (m.data?.event ?? ''); const s = t(k); return s === k ? String(m.data?.event ?? '') : s }
const who = computed(() => sel.value ? sel.value.chat.person.name || '@' + sel.value.chat.person.handle : '')
</script>

<template>
  <div class="occ" data-testid="ocs-chats">
    <p class="small muted">{{ t('ad.ops.m.hint') }}</p>
    <div class="row">
      <div class="tabs">
        <button v-for="h in ['yes', 'no', '']" :key="h" type="button" :class="{ on: f.human === h }" :data-human="h" data-testid="occ-human" @click="f.human = h">{{ t('ad.ops.m.h.' + (h || 'all')) }}</button></div>
      <label class="check"><input v-model="f.unread" type="checkbox" data-testid="occ-unread" />{{ t('ad.ops.m.unread') }}</label>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="occ-two">
      <div class="card flush">
        <table class="data" data-testid="occ-list">
          <thead><tr><th>{{ t('ad.ops.a.account') }}</th><th>{{ t('ad.ops.m.person') }}</th><th>{{ t('ad.ops.m.last') }}</th><th>{{ t('ad.ops.m.state') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in chats" :key="c.id" class="click" :class="{ on: sel?.chat.id === c.id }" :data-chat="c.id" @click="open(c)">
              <td class="small"><b>{{ c.account }}</b><div class="muted">{{ t(c.first_by === 'ops' ? 'ad.ops.m.by_ops' : 'ad.ops.m.by_person') }}</div></td>
              <td class="small">{{ c.person.name }}<div class="muted">@{{ c.person.handle }}</div></td>
              <td class="small last">{{ lastLine(c) }}<div class="muted">{{ fmtDateTime(c.last_at) }}</div></td>
              <td><span v-if="c.human" class="tag warn" data-testid="occ-human-tag">{{ t('ad.ops.m.why.' + (c.human_why || 'admin')) }}</span>
                <span v-else class="tag">{{ t('ad.ops.m.script') }}</span>
                <span v-if="c.unread" class="tag bad" data-testid="occ-unread-n">{{ c.unread }}</span>
                <span v-if="c.blocked" class="tag">{{ t('ad.ops.m.blocked') }}</span></td>
            </tr>
            <tr v-if="!chats.length"><td colspan="4" class="muted">{{ t('ad.ops.m.none') }}</td></tr>
          </tbody>
        </table>
        <div v-if="more" class="row center"><button class="btn small" @click="load(true)">{{ t('ad.ops.a.more') }}</button></div>
      </div>
      <div v-if="sel" class="card occ-chat" data-testid="occ-chat" :data-human="sel.chat.human ? '1' : ''">
        <div class="head"><h2>{{ sel.chat.account }} ↔ {{ who }}</h2>
          <span v-if="sel.chat.human" class="tag warn">{{ t('ad.ops.m.why.' + (sel.chat.human_why || 'admin')) }}</span></div>
        <div class="msgs">
          <template v-for="m in sel.messages" :key="m.id">
            <div v-if="m.kind === 'event'" class="ev">{{ evText(m) }}</div>
            <div v-else class="msg" :class="{ mine: m.mine }" :data-mid="m.id">
              <div class="bub"><template v-if="m.recalled">{{ t('ad.ops.m.recalled') }}</template><template v-else-if="m.kind === 'photo'">[{{ t('ad.ops.m.photo') }}]</template>
                <template v-else>{{ m.body }}</template></div>
              <small class="muted">{{ fmtDateTime(m.at) }}<template v-if="m.data?.ai"> · <b class="ai">AI</b></template><template v-if="m.by"> · {{ m.by }}</template></small>
            </div>
          </template>
        </div>
        <div v-if="dErr" class="banner bad small" data-testid="occ-error">{{ dErr }}</div>
        <form class="box" @submit.prevent="send">
          <textarea v-model="body" rows="2" maxlength="2000" :placeholder="t(sel.chat.human ? 'ad.ops.m.reply_ph' : 'ad.ops.m.take_ph')" data-testid="occ-body"></textarea>
          <div class="row">
            <button v-if="sel.chat.human" type="button" class="btn small" :disabled="busy" data-testid="occ-handback" @click="handback">{{ t('ad.ops.m.handback') }}</button>
            <span class="grow"></span>
            <button class="btn primary small" :disabled="busy || !body.trim()" data-testid="occ-send">{{ t('ad.ops.m.send') }}</button></div>
        </form>
      </div>
    </div>
  </div>
</template>

<style scoped>
.occ { display: grid; gap: 10px; }
.occ p { margin: 0; }
.row { display: flex; gap: 8px; align-items: center; }
.row.center { justify-content: center; padding: 8px; }
.grow { flex: 1; }
.check { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; }
.occ-two { display: grid; grid-template-columns: minmax(0, 1fr) 420px; gap: 12px; align-items: start; }
@media (max-width: 1100px) { .occ-two { grid-template-columns: 1fr; } }
.last { max-width: 280px; overflow-wrap: anywhere; }
.occ-chat { display: grid; gap: 10px; }
.occ-chat .head { display: flex; gap: 8px; align-items: center; }
.occ-chat h2 { margin: 0; font-size: 15px; }
.msgs { display: grid; gap: 8px; max-height: 460px; overflow-y: auto; padding: 4px; background: #faf7f2; border-radius: 8px; }
.msg { display: grid; gap: 2px; justify-items: start; }
.msg.mine { justify-items: end; }
.bub { max-width: 85%; padding: 6px 10px; border-radius: 10px; background: #fff; border: 1px solid var(--line); white-space: pre-line; overflow-wrap: anywhere; font-size: 13px; }
.msg.mine .bub { background: #efe8fb; border-color: #d9c9f3; }
.ev { justify-self: center; font-size: 12px; color: #6b5a4c; background: #ece3d6; border-radius: 10px; padding: 2px 10px; }
.ai { color: #5b2fa6; }
.box { display: grid; gap: 6px; }
.box textarea { width: 100%; }
</style>
