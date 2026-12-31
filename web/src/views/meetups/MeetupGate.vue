<script setup lang="ts">
// The first time one hosts or signs up (docs/MEETUP_DESIGN.md HZ1, HZ15):
// the community's name, being old enough and its rules, the same profile as
// the plaza's. Taken once; the page asks again after.
import { onMounted, reactive } from 'vue'
import { t } from '../../i18n'
import { meetupError } from '../../meetupError'
import { joinCommunity, myCommunity } from '../../posts'
import '../../market' // the gate's words (xz.g.*)

const props = withDefaults(defineProps<{ ageMin?: number }>(), { ageMin: 16 })
const emit = defineEmits<{ done: [] }>()
const g = reactive({ nickname: '', age: false, rules: false, busy: false, error: '' })
onMounted(async () => {
  const me = await myCommunity().catch(() => null)
  // a name typed while it was read stays
  if (!g.nickname) g.nickname = me?.nickname ?? ''
})
async function go() {
  if (!g.age || !g.rules || !g.nickname.trim() || g.busy) return
  g.busy = true; g.error = ''
  try { await joinCommunity(g.nickname.trim(), props.ageMin); emit('done') } catch (e) { g.error = meetupError(e) }
  g.busy = false
}
</script>

<template>
  <form class="mg" data-testid="meetup-gate" @submit.prevent="go">
    <h3>{{ t('xz.gate') }}</h3>
    <label class="gi"><span>{{ g.nickname.trim() ? '✓' : '○' }}</span><b>{{ t('xz.g.name') }}</b>
      <input v-model="g.nickname" maxlength="20" class="nick" data-testid="gate-nickname" /></label>
    <label class="gi"><span>{{ g.age ? '✓' : '○' }}</span><b>{{ t('xz.g.age', { n: ageMin }) }}<small>{{ t('xz.g.age_sub') }}</small></b>
      <input v-model="g.age" type="checkbox" data-testid="gate-age" /></label>
    <label class="gi"><span>{{ g.rules ? '✓' : '○' }}</span><b>{{ t('xz.g.rules') }}<small><a href="/me/rules" target="_blank" rel="noopener">{{ t('xz.f_banned') }}</a></small></b>
      <input v-model="g.rules" type="checkbox" data-testid="gate-rules" /></label>
    <div v-if="g.error" class="banner bad small">{{ g.error }}</div>
    <button class="btn primary block" :disabled="!g.age || !g.rules || !g.nickname.trim() || g.busy" data-testid="gate-go">{{ t('xz.g.go') }}</button>
  </form>
</template>

<style scoped>
.mg { display: grid; gap: 4px; }
.mg h3 { margin: 0 0 4px; font-size: 16px; }
.gi { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.gi > span { flex: none; width: 20px; color: #23784b; font-weight: 700; }
.gi b { flex: 1; display: grid; font-weight: 500; }
.gi b small { font-weight: 400; color: var(--muted); font-size: 12px; }
.gi input[type=checkbox] { width: 20px; height: 20px; accent-color: var(--red, #9b1c1c); }
.gi .nick { width: 40%; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.mg .btn { margin-top: 10px; }
</style>
