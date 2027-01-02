<script setup lang="ts">
// 群聊 (docs/CONTACTS_DESIGN.md §5, mockup 01): every group the customer is
// in, the archived, the quiet and the long silent ones too: those they run,
// those they joined, the stores' fan groups. An event's group and a store's
// can be looked at alone.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { groupList, contactError, type GroupListed } from '../../people'
import { when } from '../../inbox'
import { cached, keep } from '../../im/local'
import { inPane } from '../../im/pane'
import GroupAva from '../groups/GroupAva.vue'
import './people.css'

// beat: the inbox read something: the numbers here may have changed
const props = defineProps<{ q: string; beat: unknown }>()
const route = useRoute()
const pane = inPane()
const list = ref<GroupListed[] | null>(null), error = ref('')
let read = 0, timer = 0
async function load() {
  read = Date.now()
  try { list.value = await groupList(); error.value = ''; void keep('inbox:groups', JSON.parse(JSON.stringify(list.value))) } catch (e) { error.value = contactError(e) }
}
onMounted(async () => {
  const kept = cached<GroupListed[]>('inbox:groups')
  void load()
  const k = await kept
  if (k && !list.value) list.value = k
})
// a group that talks moves the inbox all the time: this list reads at most every five seconds
watch(() => props.beat, () => {
  if (timer) return
  timer = window.setTimeout(() => { timer = 0; void load() }, Math.max(300, read + 5000 - Date.now()))
})

type Kind = 'all' | 'own' | 'fan' | 'meetup'
const kind = ref<Kind>('all')
const inKind = (g: GroupListed, k: Kind) => k === 'all' || (k === 'meetup' ? !!g.meetup : k === 'fan' ? g.kind !== 'own' && !g.meetup : g.kind === 'own' && !g.meetup)
const count = (k: Kind) => (list.value ?? []).filter(g => inKind(g, k)).length
const kinds = computed(() => (['all', 'own', 'fan', 'meetup'] as const).filter(k => k === 'all' || count(k) > 0))
const needle = computed(() => props.q.trim().toLowerCase())
const shown = computed(() => (list.value ?? []).filter(g => inKind(g, kind.value) && (!needle.value || [g.name, g.brand?.name ?? ''].some(s => s.toLowerCase().includes(needle.value)))))
const parts = computed(() => [
  { key: 'g_manage', list: shown.value.filter(g => g.role) },
  { key: 'g_joined', list: shown.value.filter(g => !g.role && g.kind === 'own') },
  { key: 'g_fans', list: shown.value.filter(g => !g.role && g.kind !== 'own') },
].filter(p => p.list.length))
const num = (n: number) => n > 99 ? '99+' : String(n)
const line = (g: GroupListed) => g.last_kind && g.last_at ? t('ct.g_line', { n: g.members, when: when(g.last_at) }) : t('ct.g_quiet', { n: g.members })
const quiet = (g: GroupListed) => !!g.muted || g.notify_mode === 'off' || !g.notify
</script>

<template>
  <div class="pl" data-testid="group-list">
    <div v-if="kinds.length > 2" class="pl-chips" role="tablist">
      <button v-for="k in kinds" :key="k" type="button" role="tab" :class="{ on: kind === k }" :aria-selected="kind === k" :data-kind="k" data-testid="group-kind" @click="kind = k">{{ t('ct.g_' + k) }}<small>{{ count(k) }}</small></button>
    </div>
    <div v-if="error" class="banner bad pl-err">{{ error }}</div>
    <div v-if="list && !list.length" class="pl-empty" data-testid="groups-none">
      <svg viewBox="0 0 24 24" width="64" height="64" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round"><circle cx="9" cy="8" r="3.5" /><path d="M2.500 20c.8-3.400 3.200-5.200 6.500-5.200s5.700 1.800 6.500 5.200M16 4.800a3.500 3.500 0 0 1 0 6.400M18.200 15.200c1.700.8 2.800 2.400 3.300 4.800" /></svg>
      <b>{{ t('ct.g_none') }}</b><p>{{ t('ct.g_none_s') }}</p>
      <div class="pl-go"><router-link class="main" to="/groups/new" data-testid="groups-new">{{ t('ug.new_title') }}</router-link></div>
    </div>
    <template v-else-if="list">
      <section v-for="p in parts" :key="p.key" :data-part="p.key" data-testid="group-part">
        <h2 class="pl-sec">{{ t('ct.' + p.key) }} {{ p.list.length }}</h2>
        <router-link v-for="g in p.list" :key="g.id" :to="`/groups/${g.id}`" class="pl-row" :class="{ on: pane && route.path === `/groups/${g.id}` }" data-testid="group-item" :data-id="g.id" :data-role="g.role || null">
          <GroupAva v-if="g.kind === 'own'" :name="g.name" :avatar="g.avatar" :faces="g.faces" :size="48" />
          <span v-else class="pl-ava fan"><img v-small="60" v-if="g.brand?.logo" :src="g.brand.logo" alt="" loading="lazy" /><template v-else>{{ [...(g.brand?.name || g.name)][0] }}</template><i class="q">{{ t('grp.mark') }}</i></span>
          <span class="pl-mid">
            <span class="pl-nm"><b>{{ g.name }}</b><em v-if="g.role" class="pl-tag" :class="{ r: g.role === 'owner' }">{{ t('ct.' + g.role) }}</em><em v-if="g.meetup" class="pl-tag n">{{ t('ct.meetup') }}</em><em v-if="g.archived" class="pl-tag n">{{ t('ct.archived') }}</em></span>
            <span class="pl-last">{{ line(g) }}</span>
          </span>
          <span class="pl-side" style="grid-auto-flow:column">
            <em v-if="g.requests" class="pl-tag r" data-testid="group-item-asks">{{ t('ct.g_asks', { n: g.requests }) }}</em>
            <svg v-if="quiet(g)" :aria-label="t('ix.muted')" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 16V11a6 6 0 0 1 9.500-4.900M18 11v5l2 2H8" /><path d="M10 20a2 2 0 0 0 4 0M3 3l18 18" /></svg>
            <span v-if="g.unread" class="pl-num">{{ num(g.unread) }}</span>
          </span>
        </router-link>
      </section>
      <p v-if="!shown.length" class="pl-empty">{{ t('ct.no_match') }}</p>
    </template>
    <p v-else-if="!error" class="pl-foot">{{ t('loading') }}</p>
  </div>
</template>
