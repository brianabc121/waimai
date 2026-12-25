<script setup lang="ts">
// 发到群聊 (docs/USER_GROUP_DESIGN.md §7.3, §15): a product, a listing or a
// job passed on as a card to one of the groups customers made that the
// customer is in, with a line of their own. Only those groups: a store's
// fan group keeps its own rule on what of other stores may be shown in it,
// and a card goes there as before (copied, then pasted in the group). The
// group checks the card like any message; what it refuses is said here.
import '../../sendGroupStrings'
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import type { CardRef } from '../../cardRefs'
import { myGroups, sendToGroup, type MyGroup } from '../../groups'
import { t } from '../../i18n'
import { ownError } from '../../ownGroups'
import { stableKey } from '../../retry'
import { signedIn } from '../feed/feed'
import GroupAva from './GroupAva.vue'

const props = defineProps<{ card: CardRef }>()
const emit = defineEmits<{ close: [] }>()
const groups = ref<MyGroup[] | null>(null), group = ref<MyGroup | null>(null)
const words = ref(''), sending = ref(false), error = ref('')
// sent: the sheet says so itself (the pages it opens over have no toast of their own) and leads to the group
const sent = ref<MyGroup | null>(null)

const router = useRouter()
onMounted(async () => {
  if (!(await signedIn(router))) { emit('close'); return }
  try { groups.value = (await myGroups()).groups.filter(g => g.kind === 'own' && g.status === 'active') } catch (e) { error.value = ownError(e); groups.value = [] }
})
// one id per group and what is sent: pressed again after an answer that was
// lost, the group finds the first try and says the card once (review d70f746 F21-8)
const cardId = stableKey(), lineId = stableKey()
async function send() {
  const g = group.value
  if (!g || sending.value) return
  sending.value = true; error.value = ''
  try {
    await sendToGroup(g.id, { kind: 'cards', cards: [props.card], client_id: cardId.for([g.id, props.card]) })
    sent.value = g
    // their line is a message of its own after the card, as in the chat; a
    // group that refuses it (a slow one) has the card, and the sheet says so
    const line = words.value.trim()
    if (line) await sendToGroup(g.id, { kind: 'text', body: line, client_id: lineId.for([g.id, line]) })
  } catch (e) { error.value = ownError(e) } finally { sending.value = false }
}
</script>

<template>
  <div class="sheet-mask ugsend" @click.self="emit('close')">
    <div class="sheet" role="dialog" :aria-label="t('ug.send.title')" data-testid="send-to-group">
      <div class="sheet-head"><b>{{ t('ug.send.title') }}</b></div>
      <div v-if="sent" class="sheet-body ugsend-body" data-testid="stg-done">
        <p class="ugsend-ok">✓ {{ t('ug.send.done', { name: sent.name }) }}</p>
        <div v-if="error" class="banner bad small" data-testid="stg-error">{{ error }}</div>
        <router-link :to="`/groups/${sent.id}`" class="btn primary block" data-testid="stg-open">{{ t('ug.send.see') }}</router-link>
      </div>
      <div v-else class="sheet-body ugsend-body">
        <div v-if="groups === null" class="muted small">{{ t('loading') }}</div>
        <template v-else-if="!groups.length">
          <p v-if="!error" class="muted small" data-testid="stg-none">{{ t('ug.send.none') }}</p>
          <router-link v-if="!error" to="/groups/new" class="btn small" data-testid="stg-new">{{ t('ug.new_title') }}</router-link>
        </template>
        <template v-else>
          <button v-for="g in groups" :key="g.id" type="button" class="ugsend-g" :class="{ on: group?.id === g.id }" data-testid="stg-group" :data-id="g.id" @click="group = g">
            <GroupAva :name="g.name" :avatar="g.avatar" :faces="g.faces" :size="38" />
            <span><b>{{ g.name }}</b><small>{{ t('ug.people', { n: g.members }) }}</small></span></button>
          <textarea v-model="words" rows="2" maxlength="200" :placeholder="t('ug.send.ph')" data-testid="stg-words"></textarea>
        </template>
        <div v-if="error" class="banner bad small" data-testid="stg-error">{{ error }}</div>
        <button v-if="groups?.length" type="button" class="btn primary block" :disabled="!group || sending" data-testid="stg-send" @click="send">{{ t('ug.send.go') }}</button>
      </div>
      <div class="sheet-foot"><button type="button" class="btn block" data-testid="stg-close" @click="emit('close')">{{ t(sent ? 'close' : 'cancel') }}</button></div>
    </div>
  </div>
</template>

<style>
.ugsend { z-index: 70; }
.ugsend-body { display: grid; gap: 8px; max-height: 60vh; overflow-y: auto; }
.ugsend-g { display: flex; align-items: center; gap: 10px; text-align: start; border: 1px solid var(--line); border-radius: 10px; background: #fff; padding: 8px 12px; cursor: pointer; color: var(--ink); }
.ugsend-ok { margin: 6px 0; font-weight: 600; overflow-wrap: anywhere; }
.ugsend-g.on { border-color: var(--red); background: #fbf1ec; }
.ugsend-g > span { display: grid; gap: 2px; min-width: 0; }
.ugsend-g b { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ugsend-g small { color: var(--muted); font-size: 12px; }
</style>
