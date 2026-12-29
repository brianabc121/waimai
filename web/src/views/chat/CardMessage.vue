<script setup lang="ts">
// A card message (docs/CARD_MESSAGE_DESIGN.md §5.2): products, an offer, a
// coupon to claim, a top-up tier, a store, an order or a customer's coupon,
// as they are now. One product is a big card; several are a row to swipe.
import { computed, defineAsyncComponent, ref } from 'vue'
import { intlTag, money, t } from '../../i18n'
import '../../cardSends'
import { cardKey, couponWords, payWords, type CardMsg, type CardRef, type CardView } from '../../cards'
import { clock } from '../../chat'
import { locTitle } from '../../locations'
import LocationCard from './LocationCard.vue'
import LocationView from './LocationView.vue'
import OfficialBadge from '../im/OfficialBadge.vue'
import { useRouter } from 'vue-router'
import { bookLink } from '../../cards'
import { dayLabel } from '../../service'
import '../service/svcStrings'
import { catLook, countText, phaseText, placeText, progressText, whenText } from '../../meetups'
import { catName, openText, whereText, ypIcon, ypTone } from '../../yp'
import { houseCardPrice, houseCardShape, houseCardTag } from '../../homesNav'
// a group order on a post in the plaza: only posts carry one
const RunPostCard = defineAsyncComponent(() => import('../runs/RunPostCard.vue'))
// the platform's 答案是… on a helper question (docs/HELPER_GROW_DESIGN.md ZS55)
const HelperAnswerPick = defineAsyncComponent(() => import('../admin/HelperAnswerPick.vue'))

const props = defineProps<{
  refs: CardRef[]
  views: Record<string, CardView>
  info?: CardMsg
  viewer: 'customer' | 'store' | 'platform'
  mine: boolean
  busy?: string // the card whose coupon is being claimed
  small?: boolean // the card waiting above the box
  party?: string // the platform's support: the conversation, for 答案是… on a helper question
  links?: string[] // the platform's support: the links it sent after the card
}>()
const emit = defineEmits<{ go: [v: CardView]; claim: [v: CardView]; optout: [] }>()

const cards = computed(() => props.refs.map(r => props.views[cardKey(r)] ?? { k: r.k, id: r.id, b: r.b, state: 'loading' as never }))
const kind = computed(() => props.refs[0]?.k ?? 'item')
const many = computed(() => cards.value.length > 1)
const loading = (v: CardView) => (v.state as string) === 'loading'
const dead = (v: CardView) => v.state === 'invalid'
// "sent at ₱180, updated" (Q13): the price the server kept when it was sent
function sentAt(v: CardView): number {
  const s = props.info?.sent?.find(x => cardKey(x) === cardKey(v))
  return s?.p && v.price && s.p !== v.price ? s.p : 0
}
const has = (list: CardRef[] | undefined, v: CardView) => !!list?.some(x => x.k === v.k && x.id === v.id)
// what the customer did, for the store that sent it (Q15)
const did = computed(() => {
  if (props.viewer === 'customer' || !props.mine || !props.info) return ''
  const parts: string[] = []
  if (props.info.opened?.length) parts.push(t('cm.opened'))
  if (props.info.claimed?.length) parts.push(t('cm.claimed_by'))
  return parts.join(' · ')
})
// a rates card's two currencies (docs/OPS_API_DESIGN.md YY35), in the page's
// language, never a price (HL45)
const fxPair = (v: CardView) => (v.n ?? '').split('-').filter(c => /^[A-Z]{3}$/.test(c))
const fxName = (c: string) => { try { return new Intl.DisplayNames([intlTag()], { type: 'currency' }).of(c) || c } catch { return c } }
const go = (v: CardView) => { if (props.viewer === 'customer' && !dead(v) && !loading(v)) emit('go', v) }
const stateWord = (v: CardView) => v.state === 'ok' ? '' : v.k === 'listing' && v.state === 'ended' ? t('cm.state_listing_ended')
  : v.k === 'house' && v.state === 'ended' ? t('cm.state_house_ended')
  : v.k === 'job' && v.state === 'gone' ? t('cm.state_job_gone') : t('cm.state_' + v.state)
const forWord = (v: CardView) => v.for ? t('cm.for_' + v.for) : ''
const day = (s?: string) => s ? s.slice(5, 10) : ''
// a customer's location (§9.1): everyone who sees it opens the map
const opened = ref<CardView | null>(null)
const locWho = computed(() => t(props.viewer === 'customer' ? 'lc.me' : 'lc.customer_at'))
// a booking card (docs/BOOKING_DESIGN.md §13): a time tapped opens the booking page with it chosen
const router = useRouter()
function bookAt(v: CardView, d: string, time: string) {
  if (props.viewer !== 'customer' || v.state !== 'ok' || !v.slug) return
  void router.push(bookLink(v.slug, v, d, time))
}
// a meetup's card says when it no longer takes sign-ups: "已截止", "已取消"…
const meetupWord = (v: CardView) => v.meetup ? phaseText(v.meetup) : ''
const svcStatus = (v: CardView) => v.status?.startsWith('svc_') ? t('bk.st.' + v.status.slice(4)) : t('s.' + (v.status ?? ''))
</script>

<template>
  <div class="cmsg" :class="[kind, { me: mine, many, small }]" data-testid="card-msg" :data-kind="kind">
    <div class="cm-row">
      <template v-for="v in cards" :key="cardKey(v)">
        <div v-if="loading(v)" class="cm-card cm-wait" data-testid="card-loading"></div>
        <div v-else-if="dead(v)" class="cm-card cm-dead" data-testid="card-dead">{{ t('cm.gone') }}</div>

        <!-- a product -->
        <button v-else-if="v.k === 'item'" type="button" class="cm-card cm-item" :class="{ off: v.state !== 'ok' }" data-testid="card-item" :data-state="v.state" @click="go(v)">
          <span class="pic"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ (v.name ?? '').slice(0, 1) }}</i>
            <em v-if="stateWord(v)" class="st">{{ stateWord(v) }}</em></span>
          <span class="body">
            <b class="nm">{{ v.name }}</b>
            <span v-if="v.tag" class="tg">{{ v.tag }}</span>
            <span class="pr"><span>{{ money(v.price ?? 0, v.currency) }}</span><small v-if="v.from">{{ t('cm.from') }}</small></span>
            <small v-if="sentAt(v)" class="was" data-testid="card-was">{{ t('cm.was', { p: money(sentAt(v), v.currency) }) }}</small>
            <span v-if="!many && viewer === 'customer'" class="btn small primary go">{{ t('cm.look') }}</span>
            <small v-if="many || viewer !== 'customer'" class="sub">{{ v.store }}</small>
          </span>
        </button>

        <!-- an offer of the store -->
        <button v-else-if="v.k === 'promo'" type="button" class="cm-card cm-promo" :class="{ off: v.state !== 'ok' }" data-testid="card-promo" :data-state="v.state" @click="go(v)">
          <i class="badge">{{ t('cm.badge_promo') }}</i>
          <span class="body"><b>{{ v.text }}</b><small v-if="v.name && v.name !== v.text">{{ v.name }}</small>
            <small>{{ [forWord(v), v.hours, v.expires_at ? t('cm.until', { d: day(v.expires_at) }) : ''].filter(Boolean).join(' · ') }}</small>
            <small class="sub">{{ v.store }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small></span>
          <span v-if="viewer === 'customer' && v.state === 'ok'" class="btn small go">{{ t('cm.order') }}</span>
        </button>

        <!-- a platform coupon the platform's support put into the customer's account (§7.4) -->
        <div v-else-if="v.k === 'pcoupon'" class="cm-card cm-coupon" :class="{ off: v.state !== 'ok' }" data-testid="card-pcoupon" :data-state="v.state">
          <span class="amt"><b>{{ money(v.value ?? 0, v.currency) }}</b><small>{{ (v.threshold ?? 0) > 0 ? t('cm.min', { min: money(v.threshold ?? 0, v.currency) }) : t('cm.no_min') }}</small></span>
          <span class="body">
            <b>{{ v.name || couponWords(v) }}</b>
            <small v-if="v.where">{{ t('cm.pc_where', { where: v.where }) }}</small>
            <small>{{ v.expires_at ? t('cm.expires', { d: day(v.expires_at) }) : v.valid_days ? t('cm.valid_days', { n: v.valid_days }) : '' }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small>
            <small class="sub" data-testid="card-pcoupon-in">{{ t('cm.platform') }} · {{ viewer === 'customer' ? t('cm.in_account') : t('cm.in_their_account') }}</small>
            <button v-if="viewer === 'customer' && v.state === 'ok'" type="button" class="btn small go inl" data-testid="card-pcoupon-look" @click="go(v)">{{ t('cm.look') }}</button>
          </span>
        </div>

        <!-- a coupon to claim, and a customer's own coupon -->
        <div v-else-if="v.k === 'coupon' || v.k === 'mycoupon'" class="cm-card cm-coupon" :class="{ off: v.state !== 'ok' && !(v.k === 'coupon' && v.claimed) }" data-testid="card-coupon" :data-state="v.state" :data-claimed="v.claimed || null">
          <span class="amt"><b>{{ money(v.value ?? 0, v.currency) }}</b><small>{{ (v.threshold ?? 0) > 0 ? t('cm.min', { min: money(v.threshold ?? 0, v.currency) }) : t('cm.no_min') }}</small></span>
          <span class="body">
            <b>{{ v.k === 'mycoupon' ? t('cm.my_coupon') : (v.name || couponWords(v)) }}</b>
            <small>{{ couponWords(v) }}</small>
            <small v-if="v.k === 'coupon'">{{ v.valid_days ? t('cm.valid_days', { n: v.valid_days }) : '' }}<template v-if="v.left != null"> · {{ t('cm.left', { n: v.left }) }}</template></small>
            <small v-else>{{ v.expires_at ? t('cm.expires', { d: day(v.expires_at) }) : '' }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small>
            <small class="sub">{{ v.issuer === 'platform' ? t('cm.platform') : v.store }}</small>
          </span>
          <template v-if="viewer === 'customer'">
            <button v-if="v.k === 'coupon' && v.state === 'ok' && !v.claimed" type="button" class="btn small primary go" :disabled="busy === cardKey(v)" data-testid="card-claim" @click="emit('claim', v)">{{ t('cm.claim') }}</button>
            <button v-else-if="v.k === 'coupon' && v.claimed" type="button" class="btn small go" data-testid="card-use" @click="go(v)">{{ t('cm.use') }}</button>
            <button v-else-if="v.k === 'mycoupon'" type="button" class="btn small go" @click="go(v)">{{ t('cm.look') }}</button>
            <span v-else class="st2">{{ stateWord(v) }}</span>
          </template>
          <i v-if="v.k === 'coupon' && v.claimed" class="stamp">{{ t('cm.claimed') }}</i>
        </div>

        <!-- a top-up tier -->
        <button v-else-if="v.k === 'tier'" type="button" class="cm-card cm-tier" :class="{ off: v.state !== 'ok' }" data-testid="card-tier" :data-state="v.state" @click="go(v)">
          <span class="body"><b>{{ t('cm.tier', { pay: money(v.pay ?? 0, v.currency), bonus: money(v.bonus ?? 0, v.currency) }) }}</b>
            <small v-if="v.text">{{ v.text }}</small><small>{{ t('cm.tier_note') }}</small>
            <small class="sub">{{ v.store }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small></span>
          <span v-if="viewer === 'customer' && v.state === 'ok'" class="btn small go">{{ t('cm.top_up') }}</span>
        </button>

        <!-- a store -->
        <button v-else-if="v.k === 'store'" type="button" class="cm-card cm-store" :class="{ off: v.state !== 'ok' }" data-testid="card-store" :data-state="v.state" @click="go(v)">
          <span class="cover" :style="v.cover ? { backgroundImage: `url(${v.cover})` } : {}"></span>
          <span class="body">
            <span class="logo"><img v-small="60" v-if="v.logo" :src="v.logo" alt="" /><i v-else>{{ (v.name ?? '').slice(0, 1) }}</i></span>
            <b>{{ v.name }}</b>
            <small><template v-if="v.rating">★ {{ v.rating.toFixed(1) }} · </template>{{ v.open ? t('cm.open') : t('cm.closed') }} · {{ v.open_time }}</small>
            <small>{{ [v.delivery ? t('cm.delivery') : '', v.pickup ? t('cm.pickup') : '', v.book ? t('cm.book') : ''].filter(Boolean).join(' · ') }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small>
            <span v-if="viewer === 'customer'" class="btn small primary go">{{ t('cm.visit') }}</span>
          </span>
        </button>

        <!-- an invitation to one of the store's customer groups (docs/CUSTOMER_GROUP_DESIGN.md §7.1) -->
        <button v-else-if="v.k === 'group'" type="button" class="cm-card cm-group" :class="{ off: v.state !== 'ok' }" data-testid="card-group" :data-state="v.state" @click="go(v)">
          <span class="logo"><img v-small="60" v-if="v.logo" :src="v.logo" alt="" /><i v-else>{{ (v.store ?? v.name ?? '').slice(0, 1) }}</i><em>{{ t('cm.group_mark') }}</em></span>
          <span class="body">
            <small class="sub">{{ t('cm.group_invite') }}</small>
            <b>{{ v.name }}</b>
            <small>{{ t('cm.group_members', { n: v.members ?? 0 }) }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small>
            <small v-if="v.text" class="intro">{{ v.text }}</small>
            <span v-if="viewer === 'customer' && v.state === 'ok'" class="btn small go" :class="{ primary: !v.claimed }">{{ t(v.claimed ? 'cm.group_open' : 'cm.group_join') }}</span>
          </span>
        </button>

        <!-- a customer's location -->
        <div v-else-if="v.k === 'loc'" class="cm-loc" data-testid="card-loc" :data-state="v.state">
          <LocationCard :loc="v.state === 'ok' ? v.loc : null" :who="locWho" :when="v.created_at ? clock(v.created_at) : ''" @open="opened = v" />
        </div>
        <!-- a second-hand listing (docs/SECONDHAND_JOBS_DESIGN.md §13) -->
        <button v-else-if="v.k === 'listing'" type="button" class="cm-card cm-item cm-listing" :class="{ off: v.state !== 'ok' }" data-testid="card-listing" :data-state="v.state" @click="go(v)">
          <span class="pic"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ (v.name ?? '').slice(0, 1) }}</i>
            <em v-if="stateWord(v)" class="st">{{ stateWord(v) }}</em></span>
          <span class="body">
            <i class="kd">{{ t('cm.kind_listing').replace(/[[\]]/g, '') }}</i>
            <b class="nm">{{ v.name }}</b>
            <span class="pr"><span>{{ v.free ? t('cm.free') : money(v.price ?? 0, v.currency) }}</span></span>
            <small class="sub">{{ v.where }}</small>
            <span v-if="!many && viewer === 'customer'" class="btn small primary go">{{ t('cm.see_listing') }}</span>
          </span>
        </button>
        <!-- a news of 河马新闻 (docs/NEWS_DESIGN.md §5.5): the official mark, never a store's -->
        <button v-else-if="v.k === 'news'" type="button" class="cm-card cm-item cm-news" :class="{ off: v.state !== 'ok' }" data-testid="card-news" :data-state="v.state" @click="go(v)">
          <span class="pic"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ (v.store ?? '').slice(0, 2) }}</i>
            <em v-if="stateWord(v)" class="st">{{ stateWord(v) }}</em></span>
          <span class="body">
            <i class="kd">{{ v.store }}<OfficialBadge /></i>
            <b class="nm">{{ v.name || t('cm.state_off') }}</b>
            <small class="sub">{{ [v.text, v.created_at ? clock(v.created_at) : ''].filter(Boolean).join(' · ') }}</small>
            <span v-if="!many && viewer === 'customer' && v.state === 'ok'" class="btn small primary go">{{ t('cm.read_news') }}</span>
          </span>
        </button>
        <!-- a meetup (docs/MEETUP_DESIGN.md HZ31, HZ33): read as it is now; a group's one is not for others -->
        <button v-else-if="v.k === 'meetup'" type="button" class="cm-card cm-item cm-meetup" :class="{ off: v.state !== 'ok' }" data-testid="card-meetup" :data-state="v.state" @click="go(v)">
          <span class="pic" :style="v.meetup && !v.pic ? { background: catLook(v.meetup.category).bg } : {}"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ v.meetup ? catLook(v.meetup.category).icon : '' }}</i>
            <em v-if="meetupWord(v)" class="st">{{ meetupWord(v) }}</em></span>
          <span class="body">
            <i class="kd">{{ t('cm.kind_meetup').replace(/[[\]]/g, '') }}</i>
            <template v-if="v.meetup">
              <b class="nm">{{ v.meetup.title }}</b>
              <small class="when">{{ whenText(v.meetup) }}</small>
              <small class="sub">{{ placeText(v.meetup) }}</small>
              <small class="sub">{{ [countText(v.meetup), progressText(v.meetup)].filter(Boolean).join(' · ') }}</small>
              <span v-if="!many && viewer === 'customer' && v.state === 'ok'" class="btn small primary go">{{ t('hz.card.see') }}</span>
            </template>
            <b v-else class="nm">{{ t(v.state === 'groups' ? 'cm.state_groups' : 'cm.gone') }}</b>
          </span>
        </button>
        <!-- an entry of the directory (docs/YELLOW_PAGES_DESIGN.md HY16): read as it is now -->
        <button v-else-if="v.k === 'yp'" type="button" class="cm-card cm-item cm-yp" :class="{ off: v.state !== 'ok' }" data-testid="card-yp" :data-state="v.state" @click="go(v)">
          <span class="pic" :style="v.yp && !v.pic ? { background: ypTone(v.yp.category) } : {}"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>{{ v.yp ? ypIcon(v.yp.category) : '📒' }}</i>
            <em v-if="stateWord(v)" class="st">{{ stateWord(v) }}</em></span>
          <span class="body">
            <i class="kd">{{ t('cm.kind_yp').replace(/[[\]]/g, '') }}</i>
            <b class="nm">{{ v.name || t('cm.gone') }}</b>
            <template v-if="v.yp">
              <small class="sub">{{ [catName(v.yp.category), whereText({ ...v.yp, distance_km: undefined })].filter(Boolean).join(' · ') }}</small>
              <small class="sub">{{ openText(v.yp.open) }}</small>
              <span v-if="!many && viewer === 'customer' && v.state === 'ok'" class="btn small primary go">{{ t('cm.see_yp') }}</span>
            </template>
          </span>
        </button>
        <!-- a home to rent or sell (docs/HOMES_DESIGN.md FY18): read as it is now, its first photo -->
        <button v-else-if="v.k === 'house'" type="button" class="cm-card cm-item cm-house" :class="{ off: v.state !== 'ok' }" data-testid="card-house" :data-state="v.state" :data-code="v.code" @click="go(v)">
          <span class="pic"><img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><i v-else>🏠</i>
            <em v-if="stateWord(v)" class="st">{{ stateWord(v) }}</em></span>
          <span class="body">
            <i class="kd">{{ v.house ? houseCardTag(v.house) : t('cm.kind_house').replace(/[[\]]/g, '') }}</i>
            <b class="nm">{{ v.name || t('cm.gone') }}</b>
            <template v-if="v.house">
              <b class="pr" data-testid="card-house-price">{{ houseCardPrice(v) }}</b>
              <small class="sub">{{ [houseCardShape(v.house), v.where].filter(Boolean).join(' · ') }}</small>
              <span v-if="!many && viewer === 'customer' && v.state === 'ok'" class="btn small primary go">{{ t('cm.see_house') }}</span>
            </template>
          </span>
        </button>
        <!-- a pair of the rates page on a post of the platform's accounts (docs/OPS_API_DESIGN.md YY35) -->
        <button v-else-if="v.k === 'fx'" type="button" class="cm-card cm-item cm-fx" :class="{ off: v.state !== 'ok' }" data-testid="card-fx" :data-state="v.state" @click="go(v)">
          <span class="pic"><i>💱</i></span>
          <span class="body">
            <i class="kd">{{ t('cm.kind_fx').replace(/[[\]]/g, '') }}</i>
            <b class="nm">{{ fxPair(v).length === 2 ? fxPair(v).map(fxName).join(' → ') : t('cm.gone') }}</b>
            <small class="sub">{{ fxPair(v).join(' / ') }} · {{ t('cm.fx_sub') }}</small>
            <span v-if="!many && viewer === 'customer' && v.state === 'ok'" class="btn small primary go">{{ t('cm.see_fx') }}</span>
          </span>
        </button>
        <!-- a group order on a post in the plaza (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC7) -->
        <RunPostCard v-else-if="v.k === 'run' || v.k === 'gorder'" :v="v" :customer="viewer === 'customer'" @go="go(v)" />
        <!-- a store's job -->
        <button v-else-if="v.k === 'job'" type="button" class="cm-card cm-promo cm-job" :class="{ off: v.state !== 'ok' }" data-testid="card-job" :data-state="v.state" @click="go(v)">
          <i class="badge">{{ t('cm.kind_job').replace(/[[\]]/g, '') }}</i>
          <span class="body"><b>{{ v.name }}</b>
            <small>{{ [v.job_kind ? t('cm.job_' + v.job_kind) : '', payWords(v)].filter(Boolean).join(' · ') }}</small>
            <small class="sub">{{ [v.store, v.where].filter(Boolean).join(' · ') }}<template v-if="stateWord(v)"> · <em>{{ stateWord(v) }}</em></template></small></span>
          <span v-if="viewer === 'customer' && v.state === 'ok'" class="btn small go">{{ t('cm.apply') }}</span>
        </button>
        <!-- a booking card: a service, the person, the next free times -->
        <div v-else-if="v.k === 'svc'" class="cm-card cm-svc" :class="{ off: v.state === 'off' }" data-testid="card-svc" :data-state="v.state">
          <button type="button" class="cm-svc-h" @click="go(v)">
            <img v-small="250" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /><span class="body"><b>{{ v.name }}</b>
              <small>{{ [v.price ? money(v.price, v.currency) + (v.from ? ' ' + t('bk.c.from') : '') : '', v.minutes ? t('bk.minutes', { n: v.minutes }) : '', v.staff ? t('cm.svc_staff', { name: v.staff }) : ''].filter(Boolean).join(' · ') }}</small>
              <small class="sub">{{ v.store }}<template v-if="stateWord(v) && v.state !== 'full'"> · <em>{{ stateWord(v) }}</em></template></small></span></button>
          <div v-if="v.state === 'ok' && v.slots?.length" class="cm-slots"><small>{{ t(v.class ? 'cm.svc_class_free' : 'cm.svc_free') }}</small>
            <div v-for="d in v.slots" :key="d.day" class="cm-sday"><span>{{ dayLabel(d.day) }}</span>
              <button v-for="x in d.times" :key="x" type="button" class="cm-slot" :disabled="viewer !== 'customer'" data-testid="card-svc-time" @click="bookAt(v, d.day, x)">{{ x }}</button></div></div>
          <small v-else-if="v.state === 'full'" class="cm-full">{{ t(v.class ? 'cm.svc_class_full' : 'cm.svc_full') }}</small>
          <button v-if="viewer === 'customer' && v.state !== 'off'" type="button" class="btn small go" @click="go(v)">{{ t(v.class ? 'cm.svc_class_book' : 'cm.svc_book') }}</button>
        </div>
        <!-- a question of the helper, taken to the platform's support (docs/HELPER_DESIGN.md ZS31) -->
        <div v-else-if="v.k === 'helper'" class="cm-card cm-helper" data-testid="card-helper" :data-state="v.state">
          <span class="body"><i class="kd">{{ t('cm.helper_from') }}</i>
            <small v-if="v.state === 'ended'">{{ t('cm.helper_gone') }}</small>
            <template v-else>
              <b class="q">“{{ v.name }}”</b>
              <small v-if="v.where">{{ t('cm.helper_where', { p: v.where }) }}</small>
              <small v-if="v.text">{{ t('cm.helper_gave', { e: v.text }) }}</small>
              <small v-else-if="v.answer === 'none'">{{ t('cm.helper_none') }}</small>
              <small v-if="v.vote" data-testid="card-helper-vote">{{ t(v.vote === 'up' ? 'cm.helper_up' : 'cm.helper_down') }}<template v-if="v.note">：{{ v.note }}</template></small>
              <HelperAnswerPick v-if="viewer === 'platform' && v.helper && party" :party="party" :ask="Number(v.id)" :bit="v.helper" :links="links ?? []" />
            </template></span>
        </div>
        <!-- an order -->
        <button v-else-if="v.k === 'order'" type="button" class="cm-card cm-order" data-testid="card-order" @click="go(v)">
          <span class="body"><b>{{ v.order_kind === 'service' ? t('cm.svc_order', { no: v.public_no ?? '' }) : t('ch.order_card', { no: v.public_no ?? '' }) }}</b>
            <small>{{ v.store }} · <i class="tag warn">{{ svcStatus(v) }}</i></small>
            <small v-if="v.order_kind === 'service'">{{ v.starts_at ? clock(v.starts_at) : '' }} · {{ v.name }}</small>
            <small v-else>{{ v.created_at ? clock(v.created_at) : '' }} · {{ money(v.total ?? 0, v.currency) }}</small>
            <small v-if="viewer === 'customer' && v.token" class="go-l">{{ t('ch.view_order') }}</small></span>
        </button>
      </template>
    </div>
    <div v-if="did" class="cm-did" data-testid="card-did">{{ did }}</div>
    <!-- one of the store's offers (§8.3): the customer can say no more under it; the desk sees it counted -->
    <div v-if="info?.promo && !small" class="cm-promo-l" data-testid="card-promo-line">{{ t('mst.promo_line') }}<template v-if="viewer === 'customer'"> ·
      <button type="button" class="cm-nomore" data-testid="card-no-more" @click="emit('optout')">{{ t('mst.no_more') }}</button></template></div>
    <LocationView v-if="opened?.loc" :loc="opened.loc" :title="locTitle(opened.loc, locWho)" :when="opened.created_at ? t('lc.at', { t: clock(opened.created_at) }) : ''"
      :mode="viewer === 'customer' ? 'walking' : 'driving'" @close="opened = null" />
  </div>
</template>

<style scoped>
/* The cards in the customer's colours: cream, gold and deep red. */
.cmsg { width: 300px; max-width: 100%; display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; }
.cmsg.me { margin-inline-start: auto; }
.cmsg.loc { width: fit-content; }
.cmsg.many, .cmsg.small { width: 100%; }
.cm-row { display: flex; gap: 8px; }
.many .cm-row { overflow-x: auto; scroll-snap-type: x mandatory; padding-bottom: 4px; scrollbar-width: thin; }
.many .cm-card { flex: 0 0 150px; scroll-snap-align: start; }
.cm-card { position: relative; display: flex; flex: 1; min-width: 0; text-align: start; border: 1px solid #ecdcc3; border-radius: 12px; background: #fff; color: var(--ink, #3b2418); padding: 0; overflow: hidden; font: inherit; cursor: pointer; }
.cm-card.off { opacity: .62; }
.cm-card small { display: block; color: #8a6f5c; font-size: 12px; line-height: 1.45; overflow-wrap: anywhere; }
.cm-card .sub { color: #a08672; }
.cm-card .go { margin-top: 6px; align-self: flex-start; pointer-events: none; }
.cm-card button.go { pointer-events: auto; }
.cm-wait { min-height: 72px; background: linear-gradient(90deg, #f7efe3, #fbf6ee, #f7efe3); cursor: default; }
.cm-dead { padding: 12px; color: #a08672; font-size: 13px; cursor: default; background: #faf5ee; }
.cm-item { flex-direction: column; }
.cm-item .pic { position: relative; display: block; flex: none; aspect-ratio: 16 / 9; min-height: 0; overflow: hidden; background: #f3e6d2; }
.many .cm-item .pic { aspect-ratio: 4 / 3; }
.cm-item .pic img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.cm-item .pic i { position: absolute; inset: 0; display: grid; place-items: center; font-size: 30px; font-style: normal; font-weight: 700; color: #a02c20; }
.cm-item .st { position: absolute; inset-inline-start: 8px; top: 8px; padding: 1px 8px; border-radius: 999px; background: rgba(0, 0, 0, .6); color: #fff; font-size: 11px; font-style: normal; }
.cm-item .body { display: flex; flex-direction: column; gap: 2px; padding: 8px 10px 10px; min-width: 0; }
.cm-item .nm { font-size: 14px; line-height: 1.35; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.cm-item .tg { align-self: flex-start; padding: 0 6px; border-radius: 4px; background: #fbe3dc; color: #a02c20; font-size: 11px; line-height: 18px; }
.cm-item .pr { color: #a02c20; font-weight: 700; font-size: 15px; font-variant-numeric: tabular-nums; }
.cm-item .pr small { display: inline; margin-inline-start: 2px; color: #a02c20; font-weight: 400; }
.cm-item .was { color: #a08672; }
.cm-promo { align-items: center; gap: 10px; padding: 10px 12px; background: #fdf6ea; border-color: #ecd6ad; }
.cm-promo .badge { flex: none; padding: 3px 8px; border-radius: 6px; background: linear-gradient(135deg, #e7c27a, #c99a45); color: #5b2b12; font-size: 12px; font-style: normal; font-weight: 700; }
.cm-promo .body, .cm-tier .body, .cm-order .body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.cm-promo b, .cm-tier b, .cm-order b { font-size: 14px; }
.cm-promo .go, .cm-tier .go { margin: 0; flex: none; }
.cm-coupon { align-items: stretch; background: #fff8f4; border-color: #f0c9bc; }
.cm-coupon::before, .cm-coupon::after { content: ''; position: absolute; top: 50%; width: 14px; height: 14px; margin-top: -7px; border-radius: 50%; background: var(--paper, #fffaf2); border: 1px solid #f0c9bc; }
.cm-coupon::before { inset-inline-start: -8px; } .cm-coupon::after { inset-inline-end: -8px; }
.cm-coupon .amt { flex: none; width: 92px; display: flex; flex-direction: column; justify-content: center; align-items: center; padding: 10px 6px; background: #a02c20; color: #fff; }
.cm-coupon .amt b { font-size: 18px; font-variant-numeric: tabular-nums; }
.cm-coupon .amt small { color: #fde5c4; text-align: center; }
.cm-coupon .body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; padding: 10px 12px; }
.cm-coupon .go { position: absolute; inset-inline-end: 10px; bottom: 10px; margin: 0; }
.cm-coupon .go.inl { position: static; margin-top: 6px; align-self: flex-start; }
.cm-coupon .st2 { position: absolute; inset-inline-end: 10px; bottom: 10px; color: #a08672; font-size: 12px; }
.cm-coupon .stamp { position: absolute; inset-inline-end: 8px; top: 6px; padding: 0 6px; border: 1.5px solid #a02c20; border-radius: 4px; color: #a02c20; font-size: 11px; font-style: normal; transform: rotate(-8deg); }
.cm-tier { align-items: center; gap: 10px; padding: 10px 12px; border: 1.5px solid #d9b46a; background: #fffdf7; }
.cm-store { flex-direction: column; }
.cm-store .cover { display: block; aspect-ratio: 3 / 1; background: #efe0c8 center / cover no-repeat; }
.cm-store .body { position: relative; display: flex; flex-direction: column; gap: 1px; padding: 8px 12px 12px 72px; }
.cm-store .logo { position: absolute; inset-inline-start: 12px; top: -22px; width: 50px; height: 50px; border-radius: 50%; border: 2px solid #fff; overflow: hidden; background: #fbe3dc; display: grid; place-items: center; }
.cm-store .logo img { width: 100%; height: 100%; object-fit: cover; }
.cm-store .logo i { font-style: normal; font-weight: 700; color: #a02c20; }
.cm-order { padding: 10px 12px; }
.cm-helper { cursor: default; padding: 10px 12px; }
.cm-helper .body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.cm-helper .kd { font-style: normal; font-size: 11px; color: var(--red, #a02c20); }
.cm-helper .q { font-size: 14px; overflow-wrap: anywhere; }
.cm-group { align-items: flex-start; gap: 10px; padding: 10px 12px; background: #fffaf2; border-color: #ecd6ad; }
.cm-group .logo { position: relative; flex: none; width: 44px; height: 44px; border-radius: 12px; overflow: visible; background: #a02c20; display: grid; place-items: center; }
.cm-group .logo img { width: 100%; height: 100%; object-fit: cover; border-radius: 12px; }
.cm-group .logo i { font-style: normal; font-weight: 700; color: #f3c86b; font-size: 18px; }
.cm-group .logo em { position: absolute; inset-inline-end: -4px; bottom: -4px; padding: 0 3px; border-radius: 4px; background: #c99a45; color: #fff; font-size: 10px; font-style: normal; line-height: 14px; }
.cm-group .body { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.cm-group b { font-size: 14px; }
.cm-group .intro { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.small .cm-group { padding-block: 6px; }
.cm-listing .kd { font-style: normal; font-size: 11px; color: #23784b; background: #e6f3ea; border-radius: 5px; padding: 0 6px; width: fit-content; }
.cm-job .badge { background: #e7eefb; color: #2f5fa8; }
.cm-news .kd { font-style: normal; font-size: 11px; color: var(--red, #a02c20); display: inline-flex; align-items: center; gap: 4px; width: fit-content; }
.cm-news .pic i { font-size: 13px; }
.cm-meetup .kd { font-style: normal; font-size: 11px; color: #7a4c00; background: #fbe7b3; border-radius: 5px; padding: 0 6px; width: fit-content; }
.cm-meetup .pic i { font-size: 34px; font-weight: 400; }
.cm-meetup .when { color: #a02c20; font-weight: 600; }
.cm-yp .kd { font-style: normal; font-size: 11px; color: #6b4a1f; background: #f3e3c6; border-radius: 5px; padding: 0 6px; width: fit-content; }
.cm-yp .pic i { font-size: 34px; font-weight: 400; }
.cm-house .kd { font-style: normal; font-size: 11px; color: #fff; background: #2f6f5e; border-radius: 5px; padding: 0 6px; width: fit-content; }
.cm-house .pic i { font-size: 34px; font-style: normal; }
.cm-house .pr { color: var(--red); font-size: 15px; }
.cm-fx .kd { font-style: normal; font-size: 11px; color: #1f4f6b; background: #dcecf5; border-radius: 5px; padding: 0 6px; width: fit-content; }
.cm-fx .pic { background: #eaf3f8; }
.cm-fx .pic i { font-size: 34px; font-weight: 400; }
.cm-order .go-l { color: #a02c20; }
/* small: the card waiting above the box, or the one just copied — a line, no buttons */
.small .cm-card { cursor: default; }
.small .go, .small .go-l, .small .stamp, .small .st2, .small .cm-store .cover { display: none; }
.small .cm-item { flex-direction: row; }
.small .cm-item .pic { flex: none; width: 52px; height: 52px; aspect-ratio: auto; }
.small .cm-item .body { justify-content: center; padding: 6px 10px; }
.small .cm-item .nm { -webkit-line-clamp: 1; }
.small.many .cm-card { flex: 0 0 200px; }
.small .cm-coupon .amt { width: 72px; padding: 6px 4px; }
.small .cm-coupon .amt b { font-size: 15px; }
.small .cm-coupon .body, .small .cm-promo, .small .cm-tier, .small .cm-order { padding-block: 6px; }
.small .cm-store { flex-direction: row; }
.small .cm-store .body { padding: 6px 10px 6px 62px; min-height: 52px; justify-content: center; }
.small .cm-store .logo { top: 6px; width: 40px; height: 40px; border: 0; }
.cm-did { font-size: 11px; color: #8a6f5c; text-align: end; }
.cm-promo-l { font-size: 11px; color: #a08672; }
.cmsg.me .cm-promo-l { text-align: end; }
.cm-nomore { background: none; border: 0; padding: 0; color: #8a6f5c; font: inherit; text-decoration: underline; cursor: pointer; }
.cmsg:not(.me) .cm-did { text-align: start; }
.cm-svc { display: grid; gap: 6px; padding: 10px; text-align: start; }
.cm-svc-h { display: flex; gap: 10px; align-items: center; border: 0; background: none; padding: 0; font: inherit; color: inherit; text-align: start; cursor: pointer; }
.cm-svc-h img { width: 54px; height: 54px; border-radius: 10px; object-fit: cover; flex: none; }
.cm-slots { display: grid; gap: 4px; }
.cm-slots small, .cm-full { color: var(--muted); font-size: 12px; }
.cm-sday { display: flex; gap: 4px; flex-wrap: wrap; align-items: center; font-size: 12px; }
.cm-sday span { min-width: 44px; color: var(--muted); }
.cm-slot { border: 1px solid var(--brand, #a1281f); color: var(--brand, #a1281f); background: #fff; border-radius: 8px; padding: 2px 8px; font: inherit; font-size: 12.5px; cursor: pointer; }
.cm-slot:disabled { cursor: default; opacity: .8; }
</style>
