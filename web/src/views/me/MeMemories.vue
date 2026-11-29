<script setup lang="ts">
// "我的 > 隐私 > 店铺记得的信息" (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.4, §9):
// what each store's message assistant remembers the customer said of
// themselves, store by store, with the day they said it. One item or all a
// store remembers can be deleted; allergies are marked as the staff's only.
import { ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { forgetMyMemory, forgetMyStore, isFact, myMemories, type AssistMemory, type MyMemoryStore } from '../../assist'
import MePage from './MePage.vue'
import { describe, me } from './me'

const stores = ref<MyMemoryStore[] | null>(null), error = ref(''), busy = ref(false), note = ref('')
async function load() {
  try { stores.value = (await myMemories()).stores ?? [] } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, id => { if (id) void load() }, { immediate: true })

const day = (at: string) => new Date(at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' })
const storeName = (s: MyMemoryStore) => s.branch_id ? s.store : t('memo.support')
async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''; note.value = ''
  try { await fn(); note.value = t('memo.deleted'); await load() } catch (e) { error.value = describe(e) }
  busy.value = false
}
const drop = (m: AssistMemory) => run(() => forgetMyMemory(m.id))
function dropStore(s: MyMemoryStore) {
  if (confirm(t('memo.del_store_confirm', { store: storeName(s) }))) void run(() => forgetMyStore(s.branch_id))
}
</script>

<template>
  <MePage :title="t('memo.title')" back="/me/profile" layout="narrow">
    <p class="note memo-exp">{{ t('memo.explain') }}</p>
    <div v-if="error" class="banner bad" data-testid="memo-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="memo-note">{{ note }}</div>
    <div v-if="stores && !stores.length" class="card empty" data-testid="memo-empty">{{ t('memo.empty') }}</div>
    <div v-for="s in stores ?? []" :key="s.branch_id" class="card memo-store" data-testid="memo-store" :data-branch="s.branch_id">
      <div class="memo-h">
        <span class="me-logo memo-logo">{{ storeName(s).slice(0, 1) }}</span><b class="grow">{{ storeName(s) }}</b>
        <button type="button" class="pill" :disabled="busy" data-testid="memo-del-store" @click="dropStore(s)">{{ t('memo.del_store') }}</button>
      </div>
      <div v-for="m in s.items" :key="m.id" class="memo-row" :class="{ old: m.status === 'replaced' }" data-testid="memo-item" :data-kind="m.kind">
        <span class="grow">
          <span class="txt">{{ m.text }}</span><i v-if="m.kind === 'allergy'" class="tag warn" data-testid="memo-staff-only">{{ t('memo.staff_only') }}</i>
          <small>{{ isFact(m) ? t('memo.said', { day: day(m.said_at) }) : t('memo.asked') + ' · ' + day(m.said_at) }}<template v-if="m.kind === 'allergy'"> · {{ t('memo.allergy_note') }}</template><template v-if="m.status === 'replaced'"> · {{ t('memo.replaced') }}</template></small>
        </span>
        <button type="button" class="pill" :disabled="busy" data-testid="memo-del" @click="drop(m)">{{ t('delete') }}</button>
      </div>
    </div>
    <p class="note memo-exp">{{ t('memo.not') }}</p>
  </MePage>
</template>

<style scoped>
.memo-exp { margin: 0; padding: 0 6px; }
.memo-store { padding: 4px 14px 6px; }
.memo-h { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); }
.memo-h b { font-size: 14px; font-weight: 600; min-width: 0; overflow-wrap: anywhere; }
.memo-logo { width: 28px; height: 28px; border-radius: 8px; font-size: 13px; }
.grow { flex: 1; min-width: 0; }
.memo-row { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.memo-row:last-child { border-bottom: 0; }
.memo-row .txt { overflow-wrap: anywhere; } .memo-row .tag { margin-inline-start: 6px; vertical-align: 1px; }
.memo-row small { display: block; color: var(--muted); font-size: 12px; margin-top: 2px; }
.memo-row.old .txt { color: var(--muted); }
</style>
