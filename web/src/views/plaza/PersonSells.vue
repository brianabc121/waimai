<script setup lang="ts">
// What a person has up in the second-hand channel, beside their posts on a
// computer (docs/PERSON_PAGE_DESIGN.md §3): the first few, each to its page,
// and "全部" to the tab with all of them when there are more.
import { t } from '../../i18n'
import { listingTo } from '../../listOrder'
import { priceText, type ListingCard } from '../../market'

defineProps<{ items: ListingCard[]; total: number; max: number; list: string }>()
const emit = defineEmits<{ all: [] }>()
</script>

<template>
  <section class="ps" data-testid="person-sells">
    <header><b>{{ t('xz.my.selling') }} {{ total }}</b>
      <button v-if="total > max" type="button" data-testid="person-sells-all" @click="emit('all')">{{ t('pz.topic.all') }} ›</button></header>
    <div class="its">
      <router-link v-for="it in items.slice(0, max)" :key="it.id" :to="listingTo(it.id, list)" class="it" :class="{ held: it.phase === 'reserved' }" data-testid="person-sell" :data-id="it.id">
        <span class="cv"><img v-if="it.cover" v-small="150" :src="it.cover.url" alt="" loading="lazy" decoding="async" /><em v-if="it.phase === 'reserved'">{{ t('xz.ph.reserved') }}</em></span>
        <b :class="{ free: it.free }">{{ priceText(it) }}</b>
        <small>{{ it.title }}</small></router-link>
    </div>
  </section>
</template>

<style scoped>
.ps { background: var(--paper); border-radius: 16px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); padding: 14px 16px; }
header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 10px; }
header b { font-size: 16px; }
header button { border: 0; background: none; padding: 2px 0; min-height: 0; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; }
.its { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 10px; }
.it { display: grid; gap: 2px; align-content: start; min-width: 0; color: var(--ink); text-decoration: none; }
.cv { position: relative; aspect-ratio: 4 / 3; border-radius: 10px; overflow: hidden; background: #efe6d8; }
.cv img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.cv em { position: absolute; inset: 0; margin: auto; width: max-content; height: max-content; max-width: 100%; font-style: normal; font-size: 12px; padding: 3px 10px; border-radius: 7px; background: rgba(40, 28, 20, .72); color: #fff; }
.held .cv img { opacity: .6; }
.it > b { margin-top: 4px; font-size: 15.5px; color: var(--red); overflow-wrap: anywhere; }
.it > b.free { color: #b07a12; }
.it > small { font-size: 13px; color: #5d4636; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.it:hover > small { color: var(--red); }
</style>
