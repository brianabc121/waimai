<script setup lang="ts">
// The job card on its own page ("我的 → 我的求职 → 求职名片", §7.4).
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { emptyCard, jobError, mySeekerCard, saveSeekerCard, type SeekerCard } from '../../jobs'
import MePage from '../me/MePage.vue'
import SeekerCardEdit from './SeekerCardEdit.vue'

const route = useRoute(), router = useRouter()
const card = ref<SeekerCard | null>(null)
const busy = ref(false), error = ref(''), saved = ref(false)
onMounted(async () => {
  try { card.value = (await mySeekerCard()).card ?? emptyCard() } catch (e) { error.value = jobError(e) }
})
async function save() {
  if (!card.value) return
  busy.value = true; error.value = ''; saved.value = false
  try {
    card.value = (await saveSeekerCard(card.value)).card
    saved.value = true
    const back = route.query.back
    if (typeof back === 'string' && back.startsWith('/') && !back.startsWith('//')) void router.replace(back)
  } catch (e) { error.value = jobError(e) }
  busy.value = false
}
</script>

<template>
  <MePage :title="t('jb.card')" back="/me/jobs" layout="narrow">
    <p class="small muted">{{ t('jb.card_intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="seeker-error">{{ error }}</div>
    <form v-if="card" class="card" @submit.prevent="save">
      <SeekerCardEdit v-model="card" />
      <div v-if="saved" class="banner ok small" data-testid="seeker-saved">{{ t('jb.c.saved') }}</div>
      <button class="btn primary block big" :disabled="busy || !card.name.trim()" data-testid="seeker-save" style="margin-top:14px">{{ t('jb.c.save') }}</button>
    </form>
  </MePage>
</template>
