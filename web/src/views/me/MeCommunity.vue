<script setup lang="ts">
// "社区记录" (docs/FEED_PLAZA_DESIGN.md §11.4, §11.5): what the platform did
// about what this customer wrote, and one appeal for each, in time.
import { nextTick, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { intlTag, t } from '../../i18n'
import { appealMine, communityError, myActions, type ModAction } from '../../posts'
import MeIntro from './MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'

const route = useRoute()
const lit = Number(route.query.action) || 0
const list = ref<ModAction[]>([])
const busy = ref(true), error = ref('')
const draft = reactive<Record<number, string>>({})
const open = ref(0)

async function load() {
  busy.value = true
  try { list.value = (await myActions()).actions } catch (e) { error.value = communityError(e) }
  busy.value = false
}
onMounted(async () => {
  await load()
  if (lit) { await nextTick(); document.querySelector(`[data-action="${lit}"]`)?.scrollIntoView({ block: 'center' }) }
})

const day = (s?: string) => s ? new Date(s).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const canAppeal = (a: ModAction) => !a.appeal && !!a.appeal_until && new Date(a.appeal_until).getTime() > Date.now()
async function send(a: ModAction) {
  const text = (draft[a.id] ?? '').trim()
  if (!text) return
  try {
    await appealMine(a.id, text)
    open.value = 0
    await load()
  } catch (e) { error.value = communityError(e) }
}
</script>

<template>
  <PlazaPage channel="feed" :title="t('fd.me_title')" back="/me" :open="false" narrow tab="me">
    <MeIntro :title="t('mi.community')" :sub="t('mi.community_sub')" icon="M8.5 4h7v3h-7zM8.5 5.5H5.5v15h13v-15h-3M8.5 11.5h7M8.5 15h4.5" />
    <div v-if="error" class="banner bad" data-testid="community-error">{{ error }}</div>
    <p v-if="!busy && !list.length" class="muted none" data-testid="community-none">{{ t('fd.me_none') }}</p>
    <div v-for="a in list" :key="a.id" class="card act" :class="{ lit: lit === a.id }" data-testid="community-action" :data-action="a.id">
      <div class="row between">
        <b>{{ t('fd.a.' + a.kind) }}<template v-if="a.kind === 'mute' || a.kind === 'hire_off_customer'"> · {{ a.forever ? t('fd.a_forever') : t('fd.a_until', { day: day(a.until) }) }}</template>
          <template v-if="a.kind === 'cleanup'"> · {{ t('fd.a_removed', { n: a.removed }) }}</template></b>
        <time class="small muted">{{ day(a.at) }}</time>
      </div>
      <p v-if="a.excerpt" class="ex">“{{ a.excerpt }}”</p>
      <div class="small muted">{{ t('fd.a_rule', { rule: a.rule }) }}<template v-if="a.auto"> · {{ t('fd.a_auto') }}</template><template v-if="a.lifted"> · {{ t('fd.lifted') }}</template></div>
      <div v-if="a.appeal" class="ap" :data-appeal="a.appeal">
        <span class="tag" :class="a.appeal === 'overturned' ? 'ok' : a.appeal === 'open' ? 'info' : ''">{{ t('fd.ap.' + a.appeal) }}</span>
        <span v-if="a.appeal_note" class="small">{{ a.appeal_note }}</span>
      </div>
      <template v-else-if="canAppeal(a)">
        <div v-if="open === a.id" class="form">
          <textarea v-model="draft[a.id]" rows="3" maxlength="500" :placeholder="t('fd.appeal_ph')" data-testid="appeal-text"></textarea>
          <button class="btn primary small" :disabled="!(draft[a.id] ?? '').trim()" data-testid="appeal-send" @click="send(a)">{{ t('fd.appeal_send') }}</button>
        </div>
        <div v-else class="row between">
          <span class="small muted">{{ t('fd.appeal_by', { day: day(a.appeal_until) }) }}</span>
          <button class="btn small" data-testid="appeal-open" @click="open = a.id">{{ t('fd.appeal') }}</button>
        </div>
      </template>
    </div>
  </PlazaPage>
</template>

<style scoped>
.none { text-align: center; padding: 30px 0; }
.act { display: grid; gap: 6px; }
.act.lit { outline: 2px solid var(--gold, #d4a24c); }
.ex { margin: 0; font-size: 14px; white-space: pre-wrap; overflow-wrap: anywhere; }
.ap { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.form { display: grid; gap: 8px; }
.form textarea { font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: vertical; }
.form .btn { justify-self: end; }
</style>
