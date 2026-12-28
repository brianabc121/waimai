<script setup lang="ts">
// Closing the account (docs/FEED_PLAZA_DESIGN.md §9.4): what goes, what the
// stores keep, and a word typed to be sure. An account with a balance or an
// order under way is told so and stays.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { customerGone } from '../../customer'
import { t } from '../../i18n'
import { closeAccount, plazaError } from '../../plaza'
import MePage from './MePage.vue'
import { me } from './me'

const router = useRouter()
const typed = ref(''), busy = ref(false), error = ref('')
const word = computed(() => t('pz.close_word'))
const ok = computed(() => typed.value.trim().toLowerCase() === word.value.toLowerCase())
async function go() {
  if (!ok.value || busy.value) return
  busy.value = true; error.value = ''
  try {
    await closeAccount(typed.value.trim())
    customerGone() // as after a sign-out: nothing of theirs stays on this device
    me.profile = null
    alert(t('pz.closed'))
    await router.replace('/')
  } catch (e) { error.value = plazaError(e) } finally { busy.value = false }
}
</script>

<template>
  <MePage :title="t('pz.close_title')" back="/me/privacy" layout="narrow">
    <div class="card">
      <h2>{{ t('pz.close_what') }}</h2>
      <ul class="list"><li v-for="n in 6" :key="n">{{ t('pz.close_' + n) }}</li></ul>
      <p class="note">{{ t('pz.close_need') }}</p>
    </div>
    <div class="card">
      <label class="field"><span>{{ t('pz.close_type', { word }) }}</span>
        <input v-model="typed" autocomplete="off" data-testid="close-word" /></label>
      <div v-if="error" class="banner bad" data-testid="close-error">{{ error }}</div>
      <button type="button" class="btn big block danger" :disabled="!ok || busy" data-testid="close-go" @click="go">{{ t('pz.close_go') }}</button>
    </div>
  </MePage>
</template>

<style scoped>
.list { margin: 8px 0; padding-inline-start: 20px; line-height: 1.7; }
.field { display: grid; gap: 6px; margin-bottom: 12px; }
.field input { font: inherit; padding: 9px 12px; border: 1px solid var(--line); border-radius: 10px; }
.danger { background: var(--red) !important; border-color: var(--red) !important; color: #fff !important; margin-top: 8px; }
.danger:disabled { opacity: .45; }
.banner { margin-bottom: 8px; }
</style>
