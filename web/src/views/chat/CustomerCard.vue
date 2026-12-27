<script setup lang="ts">
// A customer's card in the store's back office (docs/PROFILE_MOMENTS_DESIGN.md
// §8.2, mockups 05, 09): by the picture tapped on a computer, from the
// bottom on a phone. What the store knew (its name for them, the tail of
// their number, orders here; in the group when and how they came), their
// community name, city and line, their last posts, and what they did about
// this store; "看全部动态" opens the drawer. Nothing of the community part
// when they keep it from stores, have none, or the store opened 500 today.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { intlTag, t } from '../../i18n'
import { avatarOf } from '../../posts'
import { customerCard, type CardFrom, type CustomerCardData } from '../../customerCard'
import ThumbStrip from '../profile/ThumbStrip.vue'
import { avaColour, avaText } from './deskAva'
import './ccdStrings'
import '../groups/deskStrings'
import '../profile/profile.css'
import './customercard.css'

// at: where the picture was tapped (the card stands by it on a computer);
// name and tail: as the page showed them, until the card is read
const props = defineProps<{ bid: number; cid: number; from: CardFrom; refId?: number; name?: string; tail?: string; at?: { x: number; y: number } }>()
const emit = defineEmits<{ close: []; moments: [ours: boolean, card: CustomerCardData]; member: [] }>()
const card = ref<CustomerCardData | null>(null), error = ref('')

async function load() {
  error.value = ''
  try { card.value = await customerCard(props.bid, props.cid, props.from, props.refId ?? 0) } catch (e) {
    error.value = e instanceof ApiError ? e.message : String(e)
  }
}
watch(() => [props.cid, props.from, props.refId], () => { card.value = null; void load() }, { immediate: true })

const name = computed(() => card.value?.store.name || props.name || '')
const tail = computed(() => card.value?.store.phone_tail || props.tail || '')
const ava = computed(() => avaText(name.value, tail.value))
const pic = computed(() => card.value?.handle && card.value.avatar ? avatarOf({ kind: 'customer', name: '', handle: card.value.handle, avatar: true }) : '')
const day = (s?: string) => s ? new Date(s).toLocaleDateString(intlTag(), { month: 'numeric', day: 'numeric' }) : ''
const facts = computed(() => {
  const s = card.value?.store
  if (!s) return []
  const out: string[] = []
  if (s.joined_at) out.push(t('grpd.m_joined', { t: day(s.joined_at), src: t('grpd.src.' + (s.source || 'store')) }))
  if (s.brand_orders != null) out.push(t('ccd.brand_orders', { n: s.brand_orders }))
  if (s.orders) {
    out.push(t('ccd.orders', { n: s.orders }))
    if (s.going) out.push(t('ccd.going', { n: s.going }))
    if (s.last_at) out.push(t('ccd.last', { d: day(s.last_at) }))
    if (s.first_at && day(s.first_at) !== day(s.last_at)) out.push(t('ccd.first', { d: day(s.first_at) }))
  } else if (s.brand_orders == null) out.push(t('ccd.no_orders'))
  return out
})
const sub = computed(() => [card.value?.nickname ? t('ccd.nick', { name: card.value.nickname }) : '', card.value?.city ? `📍 ${card.value.city}` : ''].filter(Boolean).join(' · '))
const ours = computed(() => {
  const o = card.value?.ours
  if (!o) return []
  return [o.shown ? t('ccd.shown', { n: o.shown }) : '', o.reviews ? t('ccd.reviews', { n: o.reviews }) : '', o.comments ? t('ccd.comments', { n: o.comments }) : ''].filter(Boolean)
})
const why = computed(() => card.value?.why ? t('ccd.why_' + card.value.why) : '')

// on a computer, by the picture: to its right, or its left near the right edge
const phone = ref(window.matchMedia('(max-width: 575px)').matches)
const place = computed(() => {
  if (phone.value || !props.at) return {}
  const w = 360, h = 520
  const x = props.at.x + 16 + w > window.innerWidth - 8 ? Math.max(8, props.at.x - w - 16) : props.at.x + 16
  const y = Math.max(8, Math.min(props.at.y - 24, window.innerHeight - h - 8))
  return { left: `${x}px`, top: `${y}px` }
})
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') emit('close') }
const onSize = () => { phone.value = window.matchMedia('(max-width: 575px)').matches }
onMounted(() => { window.addEventListener('keydown', onKey); window.addEventListener('resize', onSize) })
onBeforeUnmount(() => { window.removeEventListener('keydown', onKey); window.removeEventListener('resize', onSize) })
function moments(o: boolean) { if (card.value) emit('moments', o, card.value) }
</script>

<template>
  <Teleport to="body">
    <div class="cc-mask" :class="{ sheet: phone || !at }" data-testid="cc-mask" @click.self="emit('close')">
      <div class="cc-card" :style="place" role="dialog" :aria-label="t('ccd.label')" data-testid="customer-card" :data-cid="cid">
        <span class="cc-grip" aria-hidden="true"></span>
        <button type="button" class="cc-x" :aria-label="t('close')" data-testid="cc-close" @click="emit('close')">×</button>
        <div class="cc-who">
          <span class="dk-ava" :class="{ dg: !pic && ava.digits }" :style="{ background: avaColour(card?.customer_id || cid) }"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ ava.text }}</template></span>
          <div class="cc-nm">
            <b data-testid="cc-name">{{ name }}<small v-if="tail">{{ t('ccd.tail', { n: tail }) }}</small><i v-if="card?.ops" class="cc-ops" data-testid="cc-ops">{{ t('ccd.ops') }}</i></b>
            <small v-if="sub" data-testid="cc-sub">{{ sub }}</small>
          </div>
        </div>
        <div v-if="error" class="banner bad small" data-testid="cc-error">{{ error }}</div>
        <template v-if="card">
          <p v-if="facts.length" class="cc-facts" data-testid="cc-facts"><span v-for="(f, i) in facts" :key="i">{{ f }}</span></p>
          <p v-if="card.ops" class="cc-why" data-testid="cc-ops-line">{{ t('ccd.ops_line') }}</p>
          <p v-if="card.bio" class="pf-bio" data-testid="cc-bio">“{{ card.bio }}”</p>
          <p v-if="why" class="cc-why" data-testid="cc-why" :data-why="card.why">{{ why }}</p>
          <p v-else-if="card.hidden" class="cc-why" data-testid="cc-hidden">{{ t('ccd.hidden') }}</p>
          <template v-else>
            <ThumbStrip :label="t('ccd.posts')" :count="card.posts" :thumbs="card.thumbs" testid="cc-strip" @open="moments(false)" />
            <p v-if="card.visibility === 'month'" class="cc-small">{{ t('pf.month_note') }}</p>
          </template>
          <div v-if="ours.length" class="cc-ours">
            <button v-for="(o, i) in ours" :key="i" type="button" data-testid="cc-ours" @click="moments(true)">{{ o }}</button>
          </div>
          <div class="cc-btns">
            <button v-if="!why && !card.hidden" type="button" class="btn primary small" data-testid="cc-all" @click="moments(false)">{{ t('ccd.see_all') }}</button>
            <button v-if="from === 'group'" type="button" class="btn small" data-testid="cc-member" @click="emit('member')">{{ t('ccd.member') }}</button>
          </div>
          <p class="cc-small">{{ t('ccd.note') }}</p>
        </template>
      </div>
    </div>
  </Teleport>
</template>
