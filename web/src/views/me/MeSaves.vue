<script setup lang="ts">
// "收藏的动态" (docs/PLAZA_RECO_DESIGN.md Q14): the posts the customer kept,
// the last kept first. Only they see the list. A post that is gone since
// (deleted, taken down, its writer blocked) stays as a line they can let go.
import { onMounted, ref } from 'vue'
import { intlTag, pick, t } from '../../i18n'
import { coverOf } from '../../plaza'
import { communityError, mySaves, savePost, type PostFace, type PostSave } from '../../posts'
import MeIntro from './MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import './saves' // its texts (sv.*)

const list = ref<PostSave[] | null>(null)
const more = ref(false), total = ref(0), busy = ref(false), error = ref('')

async function load(reset: boolean) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = await mySaves(reset ? 0 : list.value?.length ?? 0)
    list.value = reset ? r.items : [...(list.value ?? []), ...r.items.filter(i => !list.value?.some(x => x.id === i.id))]
    more.value = r.more; total.value = r.total
  } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
onMounted(() => load(true))

async function remove(s: PostSave) {
  try {
    await savePost(s.id, false)
    list.value = (list.value ?? []).filter(x => x.id !== s.id)
    total.value = Math.max(0, total.value - 1)
    // the last of those shown: the ones further down come up
    if (!list.value.length && more.value) void load(false)
  } catch (e) { error.value = communityError(e) }
}
const day = (s: string) => new Date(s).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
</script>

<template>
  <PlazaPage channel="feed" :title="t('me.saves')" back="/me" :open="false" narrow tab="me">
    <MeIntro :title="t('sv.title')" :sub="t('sv.sub')" icon="M6.5 4.5h11V20l-5.5-3.6L6.5 20z" />
    <div v-if="error" class="banner bad" data-testid="saves-error">{{ error }}</div>
    <p v-if="list && !list.length && !more" class="muted none" data-testid="saves-none">{{ t('sv.none') }}</p>
    <template v-else-if="list">
      <p class="small muted total" data-testid="saves-total">{{ t('sv.total', { n: total }) }}</p>
      <div class="card rows">
        <div v-for="s in list" :key="s.id" class="sv" data-testid="save-row" :data-id="s.id" :data-gone="!s.post || undefined">
          <router-link v-if="s.post" :to="'/p/' + s.id" class="lnk" data-testid="save-open">
            <img v-small="80" v-if="coverOf(s.post)" :src="coverOf(s.post)!.url" alt="" />
            <span class="tx"><span class="bd">{{ s.post.body || t('sv.no_words') }}</span>
              <small class="muted">{{ t('sv.by', { name: nameOf(s.post.author), day: day(s.at) }) }}</small></span>
          </router-link>
          <span v-else class="lnk"><span class="tx"><span class="bd muted">{{ t('sv.gone') }}</span><small class="muted">{{ t('sv.at', { day: day(s.at) }) }}</small></span></span>
          <button type="button" class="pill" data-testid="save-remove" @click="remove(s)">{{ t('sv.remove') }}</button>
        </div>
      </div>
      <button v-if="more" type="button" class="btn more" :disabled="busy" data-testid="saves-more" @click="load(false)">{{ t('fd.more') }}</button>
    </template>
  </PlazaPage>
</template>

<style scoped>
.none { text-align: center; padding: 30px 0; }
.total { margin: 0 2px 6px; }
.rows { display: grid; padding-top: 2px; padding-bottom: 2px; }
.sv { display: flex; gap: 10px; align-items: center; padding: 10px 0; border-top: 1px solid var(--line); min-width: 0; }
.sv:first-child { border-top: 0; }
.lnk { flex: 1; min-width: 0; display: flex; gap: 10px; align-items: center; color: inherit; text-decoration: none; }
.lnk img { width: 48px; height: 48px; border-radius: 8px; object-fit: cover; flex: none; }
.tx { flex: 1; min-width: 0; display: grid; gap: 3px; }
.bd { overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; font-size: 14px; line-height: 1.4; overflow-wrap: anywhere; }
.pill { flex: none; border: 1px solid var(--line); background: none; border-radius: 999px; padding: 4px 10px; font-size: 12px; color: var(--muted); cursor: pointer; }
.more { display: block; margin: 12px auto 0; }
</style>
