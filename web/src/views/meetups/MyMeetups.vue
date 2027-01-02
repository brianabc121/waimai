<script setup lang="ts">
// 我的活动, /me/events (docs/MEETUP_DESIGN.md HZ30, 效果图 04 ③): going (and
// waiting for the host or a place), interested, hosting (with those over or
// called off), been. The "+" starts one.
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { MY_MEETUP_TABS, myMeetups, type MeetupCard } from '../../meetups'
import { meetupError } from '../../meetupError'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupItem from './MeetupItem.vue'

type Tab = typeof MY_MEETUP_TABS[number]
const route = useRoute(), router = useRouter()
const tabOf = (q: unknown): Tab => (MY_MEETUP_TABS as readonly string[]).includes(String(q)) ? q as Tab : 'going'
const tab = ref<Tab>(tabOf(route.query.tab))
const list = ref<MeetupCard[] | null>(null), more = ref(false), error = ref(''), busy = ref(false)

let seq = 0
async function load(reset = true) {
  const n = ++seq, at = tab.value
  busy.value = true; error.value = ''
  try {
    const r = await myMeetups(at, reset ? 0 : list.value?.length ?? 0)
    if (n !== seq) return
    list.value = reset ? r.meetups : [...(list.value ?? []), ...r.meetups]
    more.value = r.more
  } catch (e) { if (n === seq) error.value = meetupError(e) }
  if (n === seq) busy.value = false
}
onMounted(load)
watch(tab, v => { list.value = null; void router.replace({ query: { tab: v } }); void load() })
</script>

<template>
  <PlazaPage channel="events" :title="t('hz.mine_nav')" back="/me" :open="false" list tab="me">
    <template #right><router-link to="/events/new" class="add" :aria-label="t('hz.new')" data-testid="my-meetups-new">＋</router-link></template>
    <MeIntro :title="t('hz.mine_nav')" :sub="t('hz.my.intro')" icon="M4 5.5h16V20H4zM4 10h16M8.5 3.5v4M15.5 3.5v4" />
    <div class="mtabs" data-testid="my-meetups-tabs">
      <button v-for="x in MY_MEETUP_TABS" :key="x" type="button" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('hz.my.' + x) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <div v-else-if="!list.length" class="card empty" data-testid="my-meetups-none">{{ t('hz.my.none') }}<br />
      <router-link to="/events" class="linkish">{{ t('hz.my.find') }} ›</router-link></div>
    <div v-else class="list own-list" data-testid="my-meetups-list"><MeetupItem v-for="m in list" :key="m.id" :m="m" /></div>
    <button v-if="more" type="button" class="btn block" :disabled="busy" @click="load(false)">{{ t('hz.more') }}</button>
  </PlazaPage>
</template>

<style scoped>
.add { display: grid; place-items: center; width: 40px; height: 40px; color: #fff; font-size: 24px; text-decoration: none; }
@media (min-width: 768px) { .add { color: var(--red); } }
.mtabs { display: flex; gap: 16px; overflow-x: auto; scrollbar-width: none; font-size: 15px; }
.mtabs::-webkit-scrollbar { display: none; }
.mtabs button { flex: none; border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.mtabs button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.list { display: grid; gap: 10px; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; line-height: 1.8; }
.linkish { color: var(--red, #9b1c1c); }
</style>
