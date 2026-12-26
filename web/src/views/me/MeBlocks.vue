<script setup lang="ts">
// The block list (docs/FEED_PLAZA_DESIGN.md §8.5, §9.2): people blocked, who
// and the customer do not see each other, and stores hidden from the plaza.
import { onMounted, ref } from 'vue'
import { unblocked, unhidBrand } from '../feed/feed'
import { pick, t } from '../../i18n'
import { blockPerson, hideBrand, myBlocks, personPath, plazaError, type BlockList } from '../../plaza'
import { avatarOf } from '../../posts'
import MePage from './MePage.vue'

const list = ref<BlockList | null>(null)
const error = ref('')
async function load() {
  try { list.value = await myBlocks() } catch (e) { error.value = plazaError(e) }
}
onMounted(load)
async function unblock(handle: string) {
  try { await blockPerson(handle, false); unblocked(handle); await load() } catch (e) { error.value = plazaError(e) }
}
async function unhide(id: number) {
  try { await hideBrand(id, false); unhidBrand(id); await load() } catch (e) { error.value = plazaError(e) }
}
</script>

<template>
  <MePage :title="t('pz.blocklist')" back="/me/privacy" layout="narrow">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="list">
      <h2 class="me-sec">{{ t('pz.blocked_people') }}</h2>
      <div class="card me-rows" data-testid="blocks-people">
        <p v-if="!list.people.length" class="empty">{{ t('pz.blocks_none') }}</p>
        <div v-for="b in list.people" :key="b.handle" class="one" :data-handle="b.handle">
          <span class="av"><img v-if="avatarOf({ kind: 'customer', name: b.name, handle: b.handle, avatar: b.avatar })" :src="avatarOf({ kind: 'customer', name: b.name, handle: b.handle, avatar: b.avatar })" alt="" /><template v-else>{{ [...b.name][0] }}</template></span>
          <router-link :to="personPath(b.handle)" class="nm">{{ b.name }}</router-link>
          <button data-help="bk-unblock" type="button" class="btn small" data-testid="unblock" @click="unblock(b.handle)">{{ t('pz.unblock') }}</button>
        </div>
      </div>
      <h2 class="me-sec">{{ t('pz.hidden_stores') }}</h2>
      <div class="card me-rows" data-testid="blocks-stores">
        <p v-if="!list.brands.length" class="empty">{{ t('pz.hidden_none') }}</p>
        <div v-for="b in list.brands" :key="b.id" class="one">
          <span class="av sq" :style="b.store.color && !b.store.logo ? { background: b.store.color } : {}"><img v-small="60" v-if="b.store.logo" :src="b.store.logo" alt="" /><template v-else>{{ [...b.store.name][0] }}</template></span>
          <span class="nm">{{ pick(b.store.name, b.store.name_en || b.store.name) }}</span>
          <button type="button" class="btn small" data-testid="unhide" @click="unhide(b.id)">{{ t('pz.show_again') }}</button>
        </div>
      </div>
    </template>
  </MePage>
</template>

<style scoped>
.one { cursor: default !important; }
.av { width: 36px; height: 36px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; overflow: hidden; flex: none; font-weight: 600; }
.av.sq { border-radius: 9px; background: var(--red); }
.av img { width: 100%; height: 100%; object-fit: cover; }
.nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); }
.empty { padding: 20px 0 !important; margin: 0; }
</style>
