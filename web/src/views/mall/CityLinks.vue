<script setup lang="ts">
// "按城市看" (docs/SEO_DESIGN.md §8.2, §8.4): the cities that have their
// page, as links, at the foot of the mall, the jobs channel and second-hand
// (§8.6). Nothing shows until there is a city.
import { onMounted, ref, watch } from 'vue'
import { listedCities, type CityCountry } from '../../cities'
import { locale } from '../../i18n'

const props = defineProps<{ kind: 'mall' | 'jobs' | 'market' | 'plaza' }>()
const label = ref(''), countries = ref<CityCountry[]>([])
const load = () => listedCities(props.kind).then(r => { label.value = r.label; countries.value = r.countries }, () => {})
onMounted(load)
watch(locale, load)
</script>

<template>
  <section v-if="countries.length" class="bycity" data-testid="city-links" :data-kind="kind">
    <h2>{{ label }}</h2>
    <div v-for="c in countries" :key="c.code" class="country">
      <router-link v-if="kind === 'mall'" :to="`/mall/${c.code}`" class="cn">{{ c.name }}</router-link>
      <b v-else class="cn">{{ c.name }}</b>
      <router-link v-for="x in c.cities" :key="x.slug" :to="x.path">{{ x.name }}</router-link>
    </div>
  </section>
</template>

<style scoped>
.bycity { margin: 16px 0 4px; font-size: 13px; }
.bycity h2 { font-size: 14px; margin: 0 0 6px; color: #3b2416; }
.country { display: flex; flex-wrap: wrap; gap: 4px 12px; margin-bottom: 4px; }
.country a { color: #6b5a48; }
.cn { color: #3b2416 !important; font-weight: 700; }
</style>
