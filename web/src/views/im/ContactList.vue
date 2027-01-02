<script setup lang="ts">
// 联系人 (docs/CONTACTS_DESIGN.md §4, mockup 01): on top whom the customer
// talked with lately, then everyone under the first letter of their name (a
// Chinese one by its pinyin, im/letters.ts), with the letters on the side to
// jump by. The bubble opens the private chat; the person, their card: over
// the list on a phone, on the right on a computer (ContactPage.vue). Those
// on Telegram (docs/TELEGRAM_DESIGN.md HT11) stand among them, and open their
// chat.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { locale, t } from '../../i18n'
import { lazyPart } from '../../lazyPart'
import { avatarOf } from '../../face'
import { dmError, dmPath, startDM } from '../../dm'
import { contactError, contacts, onContacts, type Contact } from '../../people'
import { telePath } from '../../im/teleTalk'
import type { TeleChat } from '../../telegram'
import TgBadge from '../telegram/TgBadge.vue'
import { byLetter } from '../../im/letters'
import '../../inbox' // its words: 联系人
import { cached, keep } from '../../im/local'
import { inPane } from '../../im/pane'
import './people.css'

const PersonCard = lazyPart(() => import('../profile/PersonCard.vue'), 'quiet')
const props = defineProps<{ q: string }>()
const emit = defineEmits<{ say: [text: string]; groups: [] }>()
const route = useRoute(), router = useRouter()
const pane = inPane()

const list = ref<Contact[] | null>(null), teles = ref<TeleChat[]>([]), error = ref('')
async function load() {
  try {
    const r = await contacts()
    list.value = r.contacts; teles.value = r.telegram ?? []; error.value = ''
    void keep('inbox:contacts', JSON.parse(JSON.stringify(list.value)))
    void keep('inbox:contacts-tele', JSON.parse(JSON.stringify(teles.value)))
  } catch (e) { error.value = contactError(e) }
}
onMounted(async () => {
  const kept = Promise.all([cached<Contact[]>('inbox:contacts'), cached<TeleChat[]>('inbox:contacts-tele')])
  void load()
  const [k, g] = await kept
  if (k && !list.value) { list.value = k; teles.value = g ?? [] }
})
onBeforeUnmount(onContacts(() => { void load() }))

const nameOf = (c: Contact) => c.remark || c.person.name
const needle = computed(() => props.q.trim().toLowerCase())
// one line of the list: c a person here, g someone on Telegram
interface Line { key: string; name: string; words: string[]; c?: Contact; g?: TeleChat }
const lines = computed<Line[]>(() => [
  ...(list.value ?? []).map(c => ({ key: 'c' + c.person.handle, name: nameOf(c), words: [c.remark ?? '', c.person.name], c })),
  ...teles.value.map(g => ({ key: 'g' + g.id, name: g.name, words: [g.remark ?? '', g.tg_name, g.username ?? ''], g })),
])
const shown = computed(() => lines.value.filter(l => !needle.value || l.words.some(s => s.toLowerCase().includes(needle.value))))
const groups = computed(() => byLetter(shown.value, l => l.name, locale.value))
const recent = computed(() => needle.value ? [] : (list.value ?? []).filter(c => c.talked_at && c.can).sort((a, b) => Date.parse(b.talked_at!) - Date.parse(a.talked_at!)).slice(0, 5))
const tone = (s: string) => 't' + [...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
// what stands under the name: why there is no writing to them, where they were met, or their own line
function line(c: Contact): string {
  if (!c.can) return t('ct.why.' + (c.why || 'off'))
  if (c.mutual && c.bio) return c.bio
  return c.group ? t(c.group_kind === 'fan' ? 'ct.fan' : 'ct.mate', { name: c.group }) : c.bio ?? ''
}

// ---- the letters on the side ----
const box = ref<HTMLElement | null>(null), at = ref('')
const letters = computed(() => needle.value ? [] : groups.value.map(g => g.letter))
function jump(l: string) {
  at.value = l
  box.value?.querySelector(`[data-letter="${CSS.escape(l)}"]`)?.scrollIntoView({ block: 'start' })
}
function slide(e: PointerEvent) {
  if (e.type === 'pointermove' && !e.buttons) return
  const l = (document.elementFromPoint(e.clientX, e.clientY) as HTMLElement | null)?.closest<HTMLElement>('[data-to]')?.dataset.to
  if (l && l !== at.value) jump(l)
}

// ---- opening ----
const card = ref<Contact | null>(null)
const pathOf = (c: Contact) => `/messages/contacts/${encodeURIComponent(c.person.handle ?? '')}`
function open(c: Contact) { if (pane.value) void router.push(pathOf(c)); else card.value = c }
let busy = false
async function talk(c: Contact) {
  if (!c.can) { emit('say', t('ct.why.' + (c.why || 'off'))); return }
  if (busy) return
  busy = true
  try { const r = await startDM(c.person.handle ?? ''); void router.push(dmPath(r.id)) } catch (e) { emit('say', dmError(e)) } finally { busy = false }
}
</script>

<template>
  <div ref="box" class="pl" :class="{ az: letters.length > 2 }" data-testid="contacts">
    <div v-if="error" class="banner bad pl-err" data-testid="contacts-error">{{ error }}</div>
    <div v-if="list && !lines.length" class="pl-empty" data-testid="contacts-none">
      <svg viewBox="0 0 24 24" width="64" height="64" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round"><rect x="5" y="3.5" width="14" height="17" rx="2" /><circle cx="12" cy="10" r="2.3" /><path d="M8.500 16.500c.5-1.800 1.800-2.700 3.500-2.700s3 .9 3.500 2.700M3 8h3M3 12h3M3 16h3" /></svg>
      <b>{{ t('ct.none') }}</b><p>{{ t('ct.none_s') }}</p>
      <div class="pl-go"><button type="button" data-testid="contacts-to-groups" @click="emit('groups')">{{ t('ct.to_groups') }}</button><router-link class="main" to="/plaza" data-testid="contacts-to-plaza">{{ t('ct.to_plaza') }}</router-link></div>
    </div>
    <template v-else-if="list">
      <div v-if="letters.length > 2" class="pl-az-at"><nav class="pl-az" :aria-label="t('ix.t_contacts')" data-testid="contacts-az" @pointerdown="slide" @pointermove="slide">
        <button v-for="l in letters" :key="l" type="button" :data-to="l" :class="{ on: at === l }" @click="jump(l)">{{ l }}</button></nav></div>
      <div v-if="recent.length" class="pl-recent" role="group" :aria-label="t('ct.recent')" data-testid="contacts-recent">
        <button v-for="c in recent" :key="c.person.handle" type="button" :title="nameOf(c)" @click="talk(c)">
          <span class="pl-ava" :class="tone(c.person.name)"><img v-if="avatarOf(c.person)" :src="avatarOf(c.person)" alt="" /><template v-else>{{ [...nameOf(c)][0] }}</template></span>
          <span class="n">{{ nameOf(c) }}</span></button>
      </div>
      <section v-for="g in groups" :key="g.letter">
        <h2 class="pl-sec" :data-letter="g.letter">{{ g.letter }}</h2>
        <template v-for="{ key, c, g: tg } in g.list" :key="key">
        <router-link v-if="tg" :to="telePath(tg.id)" class="pl-row" :class="{ on: pane && route.path === telePath(tg.id) }" data-testid="contact-tele" :data-id="tg.id">
          <TgBadge :name="tg.name" :size="40" />
          <span class="pl-mid">
            <span class="pl-nm"><b>{{ tg.name }}</b><em class="pl-tag g">Telegram</em><small v-if="tg.remark && tg.tg_name">{{ t('ct.nick', { name: tg.tg_name }) }}</small></span>
            <span v-if="tg.username" class="pl-last">@{{ tg.username }}</span>
          </span>
        </router-link>
        <div v-else-if="c" class="pl-row" :class="{ on: pane && route.path === pathOf(c) }" role="button" tabindex="0" data-testid="contact-row" :data-handle="c.person.handle" :data-can="c.can"
          @click="open(c)" @keydown.enter.self="open(c)">
          <span class="pl-ava s40" :class="tone(c.person.name)"><img v-if="avatarOf(c.person)" :src="avatarOf(c.person)" alt="" loading="lazy" /><template v-else>{{ [...nameOf(c)][0] }}</template></span>
          <span class="pl-mid">
            <span class="pl-nm"><b>{{ nameOf(c) }}</b><em v-if="c.mutual" class="pl-tag">{{ t('ct.mutual') }}</em><small v-if="c.remark">{{ t('ct.nick', { name: c.person.name }) }}</small></span>
            <span v-if="line(c)" class="pl-last">{{ line(c) }}</span>
          </span>
          <button type="button" class="pl-talk" :class="{ off: !c.can }" :aria-label="t('dm.go')" :title="c.can ? t('dm.go') : t('ct.why.' + (c.why || 'off'))" data-testid="contact-talk" @click.stop="talk(c)">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 5.500h16v11H9.500L5.500 20v-3.500H4z" /></svg></button>
        </div>
        </template>
      </section>
      <p v-if="needle && !shown.length" class="pl-empty">{{ t('ct.no_match') }}</p>
      <p v-else-if="!needle" class="pl-foot" data-testid="contacts-count">{{ t('ct.count', { n: lines.length }) }}</p>
    </template>
    <p v-else-if="!error" class="pl-foot">{{ t('loading') }}</p>
    <PersonCard v-if="card" :handle="card.person.handle ?? ''" :name="card.person.name" :avatar="card.person.avatar" @close="card = null" @note="s => emit('say', s)" />
  </div>
</template>
