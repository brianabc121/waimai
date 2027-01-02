<script setup lang="ts">
// "推荐关注" (docs/FOLLOW_DESIGN.md §11): five accounts with why each is
// suggested, "换一批" for others, and "不感兴趣" on each, which holds 90 days.
// One not signed in sees the city's popular accounts, with no "不感兴趣".
// With nobody to suggest it is not there. but: the one whose page it is on, not
// suggested there; got: how many it has to show.
import { onMounted, reactive, watch } from 'vue'
import { customer } from '../../customer'
import { followError, followSuggest, skipSuggest, type Suggestion } from '../../follows'
import { t } from '../../i18n'
import { reading } from '../../postStats'
import { latest } from '../../retry'
import { note } from '../feed/feed'
import FollowAccounts from './FollowAccounts.vue'

const props = defineProps<{ city?: number; explain?: boolean; compact?: boolean; but?: string }>()
const emit = defineEmits<{ got: [n: number] }>()
const state = reactive({ rows: [] as Suggestion[], more: false, round: 0, busy: false })
// the city or the sign-in may change while an answer is on its way: the last asked is the one shown
const reads = latest()
async function load(round: number) {
  const mine = reads.next()
  state.busy = true
  try {
    const got = await followSuggest(props.city || reading.city || 0, round)
    if (!mine()) return
    state.rows = got.rows.filter(r => !props.but || r.face.handle !== props.but); state.more = got.more; state.round = round
  } catch { if (mine()) state.rows = [] } finally { if (mine()) { state.busy = false; emit('got', state.rows.length) } }
}
onMounted(() => load(0))
watch(() => [customer.verified, props.city], () => load(0))
async function skip(r: Suggestion) {
  const id = (r.face.kind === 'brand' ? r.face.slug : r.face.handle) ?? ''
  try {
    await skipSuggest(r.face.kind === 'brand' ? 'store' : 'person', id)
    state.rows = state.rows.filter(x => x !== r)
    note(t('fo.sg.skipped'))
    if (!state.rows.length) void load(0)
  } catch (e) { note(followError(e)) }
}
</script>

<template>
  <section v-if="state.rows.length" class="fsg" data-testid="follow-suggest">
    <header><b>{{ t(customer.verified ? 'fo.sg.title' : 'fo.sg.title_guest') }}</b>
      <button v-if="state.more" type="button" class="link" :disabled="state.busy" data-testid="follow-suggest-next" @click="load(state.round + 1)">{{ t('fo.sg.next') }}</button></header>
    <FollowAccounts :rows="state.rows" source="suggest" :skippable="customer.verified" :compact="compact" @skip="r => skip(r as Suggestion)" />
    <p v-if="explain && customer.verified" class="why">{{ t('fo.sg.note') }}</p>
  </section>
</template>

<style scoped>
.fsg { background: var(--paper, #fffaf2); border: 1px solid var(--line, #efe6d8); border-radius: 14px; padding: 12px 14px 6px; text-align: start; }
header { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
header b { font-size: 15px; font-weight: 700; }
.link { border: 0; background: none; color: var(--red, #a02c20); font: inherit; font-size: 13px; cursor: pointer; padding: 4px 0; }
.link:disabled { opacity: .5; }
.why { margin: 6px 0 8px; color: var(--muted, #8a7a6a); font-size: 12px; line-height: 1.5; }
</style>
