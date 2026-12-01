<script setup lang="ts">
// Choosing the city of the plaza (docs/FEED_PLAZA_DESIGN.md §10.3): where the
// customer is on top, then every city by country with its stores; one not
// open yet says "即将开放". Choosing one only looks there: the marketplace's
// place stays as it is.
import { computed, ref } from 'vue'
import { intlTag, t } from '../../i18n'
import type { PlazaCity, PlazaCityList } from '../../plaza'

const props = defineProps<{ list: PlazaCityList; chosen: number }>()
const emit = defineEmits<{ pick: [c: PlazaCity]; close: [] }>()
const q = ref('')

const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc: string) => { try { return regions?.of(cc) ?? cc } catch { return cc } }
const groups = computed(() => {
  const s = q.value.trim().toLowerCase()
  return props.list.countries
    .map(c => ({ code: c.code, name: countryName(c.code), cities: c.cities.filter(x => !s || x.name.toLowerCase().includes(s) || countryName(c.code).toLowerCase().includes(s)
      || (x.places ?? []).some(n => n.toLowerCase().includes(s))) }))
    .filter(c => c.cities.length)
})
function pick(c: PlazaCity) { if (c.open) emit('pick', c) }
</script>

<template>
  <div class="pcs warm" data-testid="plaza-cities">
    <header class="bar">
      <button type="button" :aria-label="t('back')" @click="emit('close')">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <b>{{ t('pz.cities') }}</b>
      <button type="button" :aria-label="t('fd.close')" data-testid="cities-close" @click="emit('close')">✕</button>
    </header>
    <div class="body">
      <label class="find"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
        <input v-model="q" type="search" :placeholder="t('pz.city_search')" data-testid="cities-search" /></label>
      <button v-if="list.current" type="button" class="cur" data-testid="cities-current" @click="pick(list.current)">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
        <span><b>{{ t('pz.here') }}</b><small>{{ t('pz.here_in', { city: list.current.name }) }}</small></span>
        <i class="now">{{ t('pz.current') }}</i>
      </button>
      <p v-if="!groups.length" class="muted none">{{ t('pz.no_cities') }}</p>
      <section v-for="g in groups" :key="g.code">
        <h3>{{ g.name }}</h3>
        <div class="list">
          <button v-for="c in g.cities" :key="c.id" type="button" class="city" :class="{ soon: !c.open }" :disabled="!c.open" data-testid="city" :data-id="c.id" @click="pick(c)">
            <span class="nm"><b>{{ c.name }}</b>
              <i v-if="c.open && c.mode === 'stores'" class="chip">{{ t('pz.only_stores') }}</i>
              <i v-if="c.open && c.mode === 'open' && c.phone" class="chip">{{ t('pz.phone_only', { prefix: c.phone }) }}</i></span>
            <small>{{ t('pz.radius', { km: c.radius_km }) }} · {{ t('pz.stores_n', { n: c.stores }) }}<template v-if="!c.open"> · {{ t('pz.soon') }}</template></small>
            <small v-if="c.places && c.places.length > 1" class="places" data-testid="city-places">{{ t('pz.places', { list: c.places.slice(0, 3).join(t('pz.sep')), n: c.places.length }) }}</small>
            <svg v-if="c.id === chosen" class="ok" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg>
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.pcs { position: fixed; inset: 0; z-index: 70; overflow-y: auto; background: var(--bg); }
.bar { position: sticky; top: 0; z-index: 2; display: grid; grid-template-columns: 48px 1fr 48px; align-items: center; height: 52px; background: var(--red-bg); color: #fff; }
.bar button { border: 0; background: none; color: #fff; height: 52px; cursor: pointer; font-size: 18px; display: grid; place-items: center; }
.bar b { text-align: center; font-size: 17px; font-weight: 600; }
.body { max-width: 560px; margin: 0 auto; padding: 12px 12px 40px; display: grid; gap: 10px; }
.find { display: flex; align-items: center; gap: 8px; height: 42px; padding: 0 14px; background: #fff; border: 1px solid var(--line); border-radius: 999px; color: var(--muted); }
.find input { flex: 1; min-width: 0; border: 0; outline: none; background: none; font-size: 15px; color: var(--ink); padding: 0; }
.cur { display: flex; align-items: center; gap: 10px; border: 0; background: var(--paper); border-radius: 12px; padding: 12px 14px; text-align: start; cursor: pointer; color: var(--ink); box-shadow: 0 2px 10px rgba(90, 40, 15, .06); }
.cur span { flex: 1; display: grid; gap: 2px; min-width: 0; }
.cur small { color: var(--muted); }
.now { font-style: normal; background: var(--gold-soft); color: var(--red); font-size: 12px; padding: 2px 8px; border-radius: 6px; }
h3 { font-size: 13px; font-weight: 500; color: var(--muted); margin: 8px 4px 4px; }
.list { background: var(--paper); border-radius: 12px; padding: 0 14px; box-shadow: 0 2px 10px rgba(90, 40, 15, .06); }
.city { display: grid; grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: 'nm ok' 'sub ok' 'pl ok'; gap: 2px 10px; width: 100%; border: 0; border-bottom: 1px solid var(--line); background: none; padding: 12px 0; text-align: start; cursor: pointer; color: var(--ink); align-items: center; }
.city:last-child { border-bottom: 0; }
.city .nm { grid-area: nm; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 16px; }
.city .nm b { font-weight: 500; }
.city small { grid-area: sub; color: var(--muted); font-size: 12px; }
.city small.places { grid-area: pl; }
.city .ok { grid-area: ok; color: var(--red); }
.city.soon { cursor: default; }
.city.soon .nm b { color: var(--muted); }
.chip { font-style: normal; font-size: 11px; color: var(--muted); background: #efe5d6; border-radius: 4px; padding: 1px 6px; }
.none { text-align: center; padding: 30px 0; }
</style>
