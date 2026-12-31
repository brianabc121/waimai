<script setup lang="ts">
// The back office's 看房, /merchant/homes/viewings (docs/HOMES_DESIGN.md FY35,
// FY38, FY40): the visits of the store's homes, the coming first, one
// agent's or all. Each is answered on its card in the conversation; here the
// store says whether the visitor came, and answers once what a visitor said.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { pinPrice } from '../../../homesNav'
import { moreError, replySaid, saidText, storeViewings, viewingCame, whenText, type HouseViewing } from '../../../homesMore'
import { latest } from '../../../retry'
import { session } from '../../../session'
import { storeHomeLicenses, type HouseAgentRow } from '../../../storeHomes'
import StoreFrame from './StoreFrame.vue'

const bid = session.branchId!
const list = ref<HouseViewing[] | null>(null), agents = ref<HouseAgentRow[]>([]), agent = ref(0)
const error = ref(''), note = ref(''), busy = ref(0)
const turn = latest()
async function load() {
  const mine = turn.next()
  try { const l = await storeViewings(bid, agent.value); if (mine()) { list.value = l; error.value = '' } } catch (e) { if (mine()) error.value = moreError(e) }
}
onMounted(() => {
  void load()
  storeHomeLicenses(bid).then(l => { agents.value = l.agents }).catch(() => null)
})
watch(agent, () => void load())
const past = (v: HouseViewing) => new Date(v.at).getTime() < Date.now()
const coming = computed(() => (list.value ?? []).filter(v => !past(v) && ['asked', 'offered', 'confirmed'].includes(v.state)))
const rest = computed(() => (list.value ?? []).filter(v => !coming.value.includes(v)))
const canCame = (v: HouseViewing) => v.state === 'confirmed' && past(v) && !v.came
async function came(v: HouseViewing, yes: boolean) {
  busy.value = v.id
  try { await viewingCame(v.id, yes, bid); note.value = t('fy.c.done'); await load() } catch (e) { error.value = moreError(e) } finally { busy.value = 0 }
}
const replies = reactive<Record<number, string>>({})
// (only one that says the home is not as listed is answered)
const canReply = (v: HouseViewing) => v.feedback?.answer === 'differs' && !v.feedback.reply
async function reply(v: HouseViewing) {
  const r = (replies[v.id] ?? '').trim()
  if (!r) return
  busy.value = v.id
  try { await replySaid(v.id, r, bid); await load() } catch (e) { error.value = moreError(e) } finally { busy.value = 0 }
}
const stateText = (v: HouseViewing) => v.state === 'cancelled' && v.cancel_by
  ? t('fy.mv.cancel_by', { who: v.cancel_by === 'other' ? t('fy.sm.v.us') : t('fy.mv.they') }) : t('fy.mv.st.' + v.state)
</script>

<template>
  <StoreFrame :title="t('fy.sm.v.title')" back="/merchant/homes" narrow>
    <template #right>
      <select v-if="agents.length > 1" v-model.number="agent" data-testid="store-viewings-agent"><option :value="0">{{ t('fy.sm.all_agents') }}</option>
        <option v-for="a in agents" :key="a.id" :value="a.id">{{ a.name }}</option></select>
    </template>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" @click="note = ''">{{ note }}</div>
    <p class="ox-sub">{{ t('fy.sm.v.intro') }}</p>
    <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
    <div v-else-if="list && !list.length" class="ox-empty" data-testid="store-viewings-none">{{ t('fy.mv.none') }}</div>
    <template v-for="[h, rows] in ([['fy.sm.v.coming', coming], ['fy.sm.v.past', rest]] as const)" :key="h">
      <section v-if="rows.length" class="ox-panel sv">
        <div class="ox-panel-h"><b class="ox-strong">{{ t(h) }}</b><small class="muted">{{ rows.length }}</small></div>
        <div v-for="v in rows" :key="v.id" class="vr" data-testid="store-viewing" :data-id="v.id" :data-state="v.state">
          <span class="cv"><img v-if="v.house.cover" v-small="60" loading="lazy" :src="v.house.cover.url" alt="" /></span>
          <div class="tx">
            <b>{{ v.house.title }}</b><small class="muted">{{ pinPrice(v.house) }}<template v-if="v.agent"> · {{ t('fy.mv.agent', { n: v.agent }) }}</template></small>
            <p><b>{{ whenText(v.at) }}</b> · {{ t('fy.vc.n', { n: v.people }) }} · {{ v.who.name || '—' }} · <span class="st" :class="v.state">{{ stateText(v) }}</span></p>
            <p v-if="v.came" class="small">{{ t('fy.mv.came.' + v.came) }}</p>
            <p v-if="v.feedback" class="small fb" data-testid="store-viewing-feedback">{{ saidText(v.feedback) }}<template v-if="v.feedback.note"> · “{{ v.feedback.note }}”</template>
              <template v-if="v.feedback.reply"><br /><span class="muted">{{ t('fy.seen.reply', { r: v.feedback.reply }) }}</span></template></p>
            <div v-if="canCame(v)" class="acts" data-testid="store-viewing-came">
              <span>{{ t('fy.c.h') }}</span>
              <button type="button" class="btn small" :disabled="busy === v.id" data-testid="store-viewing-came-no" @click="came(v, false)">{{ t('fy.c.no') }}</button>
              <button type="button" class="btn small primary" :disabled="busy === v.id" data-testid="store-viewing-came-yes" @click="came(v, true)">{{ t('fy.c.yes') }}</button>
            </div>
            <div v-if="canReply(v)" class="rep">
              <input v-model="replies[v.id]" maxlength="100" :placeholder="t('fy.r.ph')" :aria-label="t('fy.r.h')" data-testid="store-viewing-reply-text" />
              <button type="button" class="btn small" :disabled="!(replies[v.id] ?? '').trim() || busy === v.id" data-testid="store-viewing-reply-send" @click="reply(v)">{{ t('fy.r.send') }}</button>
            </div>
          </div>
          <router-link :to="`/merchant/homes/talks?t=${v.thread_id}`" class="btn small" data-testid="store-viewing-talk">{{ t('fy.v.go_chat') }}</router-link>
        </div>
      </section>
    </template>
  </StoreFrame>
</template>

<style scoped>
.sv { display: grid; gap: 0; padding: 0; margin-top: 12px; }
.sv .ox-panel-h { padding: 10px 14px; }
.vr { display: flex; gap: 12px; align-items: flex-start; padding: 12px 14px; border-top: 1px solid var(--line); }
.cv { flex: none; width: 60px; height: 46px; border-radius: 6px; overflow: hidden; background: #efe6d8; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.tx { flex: 1; min-width: 0; display: grid; gap: 4px; }
.tx p { margin: 0; font-size: 13.5px; }
.st { font-weight: 600; color: #8a5a12; }
.st.confirmed { color: #23784b; }
.st.declined, .st.cancelled { color: var(--muted); }
.fb { background: #f1f8f3; border-radius: 8px; padding: 6px 10px; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: 13.5px; }
.acts span { flex: 1; }
.rep { display: flex; gap: 8px; }
.rep input { flex: 1; min-width: 0; font: inherit; font-size: 13.5px; border: 1px solid var(--line); border-radius: 8px; padding: 5px 10px; }
select { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; background: #fff; }
</style>
