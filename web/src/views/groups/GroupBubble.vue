<script setup lang="ts">
// One message of a customer group (docs/CUSTOMER_GROUP_DESIGN.md §6.3, §8.1,
// mockups 03 and 07), as a customer, the store's desk or the platform sees
// it: the staff under the brand with the "商家" badge and a gold "店员" mark, customers by their
// community name; an answer quotes what it answers; cards are the same as in
// the one-to-one chat.
import { computed } from 'vue'
import { cardKey, type CardView } from '../../cards'
import { t } from '../../i18n'
import { avatarOf } from '../../posts'
import type { PayAskCard as Ask } from '../../payFor'
import { deletedLine, groupImageUrl, quoteLine, whenShort, type GroupMsg } from '../../groups'
import '../../groupHome' // the line of a post (gh.*)
import '../../chat' // sending, failed (ch.*)
import '../../riderChat' // a voice message gone (rc.gone)
import { roleName, sysLine } from '../../ownGroups'
import { textPieces } from '../../textPieces'
import type { StickerSide, StickerView } from '../../stickers'
import StickerMsg from '../chat/StickerMsg.vue'
import PerkCard from './PerkCard.vue'
import OwnPollCard from './OwnPollCard.vue'
import GroupOrderCard from './GroupOrderCard.vue'
import MsgMeta from '../im/MsgMeta.vue'
import MsgReacts from '../im/MsgReacts.vue'
import MerchantBadge from '../im/MerchantBadge.vue'
import VoiceBubble from '../im/VoiceBubble.vue'
import ChatVideoMsg from '../../video/ChatVideoMsg.vue'
import { clock } from '../../video/plan'
import '../../video/chatStrings' // cv.*: a video's words
import '../../im/receipt' // the words of reading (rcp.*)
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')
const PayAskCard = lazyPart(() => import('../payfor/PayAskCard.vue'), 'card')

const props = defineProps<{
  m: GroupMsg
  viewer: 'customer' | 'store' | 'platform'
  side: StickerSide
  brand: string // the brand's name, for the staff and an @ of the store
  logo?: string
  on?: boolean // its actions are open
  busy?: string // a card whose coupon is being claimed
  state?: 'sending' | 'failed'
  perkBusy?: boolean // its perk is being claimed or voted
  cont?: boolean // goes on from the sender's message before: no name, no picture (docs/IM_UX_DESIGN.md §6.3)
  reedit?: boolean // recalled here: its words can come back to the box (§6.9)
  seen?: boolean // the reader's own, seen at the store: ✓✓ (docs/READ_RECEIPT_DESIGN.md §7)
  links?: boolean // a group customers made: a web address in the words can be tapped (docs/USER_GROUP_DESIGN.md §7.3)
}>()
// perk: what was done on a perk's card (claim, use, remind, vote, due, end, result, run)
// poll: what was done on the poll of a group customers made (vote, end, due)
// react: a reaction pill tapped ("" takes mine back); reedit: the recalled words back to the box
// post: the line telling of the store's post to the group was tapped (docs/PROFILE_MOMENTS_DESIGN.md §7.4)
// refuse: its writer's "不同意" to the store picking it (精华, §7.5)
// appeal, drop: of the reader's own video the model kept from the group (docs/CHAT_VIDEO_DESIGN.md §11)
// ask: the request to pay on it changed; without one, it is to be read again (docs/PAY_FOR_ME_DESIGN.md §5)
const emit = defineEmits<{ ask: [c?: Ask]; appeal: []; drop: []; link: [url: string]; pick: []; go: [v: CardView]; claim: [v: CardView]; sticker: [v: StickerView]; who: [e: MouseEvent]; perk: [what: string, arg?: unknown]; poll: [what: string, arg?: unknown]; gorder: [what: 'open' | 'due']; view: []; react: [emoji: string]; reedit: []; post: [id: number]; refuse: [] }>()

const staff = computed(() => props.m.who.kind === 'staff')
// the customer's own on the right; at the desk and on the platform, the staff's
const right = computed(() => props.viewer === 'customer' ? !!props.m.mine : staff.value)
// the server signs staff as "brand · name" already
const name = computed(() => props.m.who.name)
const pic = computed(() => staff.value ? props.logo ?? '' : avatarOf({ kind: 'customer', name: props.m.who.name, handle: props.m.who.handle, avatar: props.m.who.avatar }))
const refs = computed(() => (props.m.cards ?? []).map(v => ({ k: v.k, id: v.id, b: v.b })))
const views = computed(() => Object.fromEntries((props.m.cards ?? []).map(v => [cardKey(v), v])))
// an @ of the store, or of the reader, stands out
const lit = computed(() => props.viewer === 'customer' ? !!props.m.at_me : !!props.m.at_store)
// why the reader's own video stays with them: the minute the model saw, and why
const held = computed(() => props.viewer === 'customer' ? props.m.video?.held : undefined)
const heldLine = computed(() => {
  const h = held.value
  if (!h) return ''
  const at = h.marks[0]?.t
  return t(at != null ? 'grp.v.held_at' : 'grp.v.held_why', { at: clock(at ?? 0), why: h.why || t('grp.v.held_none') })
})
const tone = (s: string) => [...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 6
</script>

<template>
  <div v-if="m.kind === 'deleted'" class="gm-tip" :class="{ 'ix-recalled': m.recalled }" data-testid="gm-deleted" :data-by="m.deleted_by" :data-recalled="m.recalled || null" :data-seq="m.seq">
    {{ deletedLine(m) }}<button v-if="reedit" type="button" class="ix-reedit" data-testid="gm-reedit" @click="emit('reedit')">{{ t('ix.reedit') }}</button></div>
  <!-- a grey line of a group customers made: who came, who owns it now, its new name (docs/USER_GROUP_DESIGN.md §6.4) -->
  <div v-else-if="m.kind === 'sys'" class="gm-tip gm-sys" data-testid="gm-sys" :data-type="m.sys?.type" :data-seq="m.seq">{{ sysLine(m.sys) }}</div>
  <!-- the store posted to the group: a small card that opens it on the group's home (§7.4) -->
  <button v-else-if="m.kind === 'post'" type="button" class="gm-post" data-testid="gm-post" :data-seq="m.seq" :data-post="m.post" :disabled="!m.post" @click="m.post && emit('post', m.post)">
    <span class="gm-post-ic" aria-hidden="true">📌</span>
    <span class="gm-post-t"><b>{{ t('gh.posted', { store: brand }) }}</b><small>{{ m.body }}</small></span>
    <i v-if="m.post">{{ t('gh.see') }} ›</i>
  </button>
  <div v-else class="gm" :class="{ right, staff, lit, on, cont, failed: state === 'failed' }" data-testid="gm" :data-seq="m.seq" :data-kind="m.kind" :data-mine="!!m.mine || null" :data-staff="staff || null">
    <span v-if="cont && (!right || viewer !== 'customer')" class="gm-ava gap" aria-hidden="true"></span>
    <button v-else-if="!right || viewer !== 'customer'" type="button" class="gm-ava" :class="'t' + tone(m.who.name)" :aria-label="name" data-testid="gm-who" @click="emit('who', $event)">
      <img v-if="pic" :src="pic" alt="" loading="lazy" /><i v-else>{{ [...(staff ? brand || m.who.name : m.who.name)][0] }}</i>
      <b v-if="staff" class="gm-mark">{{ t('grp.mark') }}</b>
    </button>
    <div class="gm-col">
      <div v-if="!cont && (!right || viewer !== 'customer')" class="gm-name">
        <span class="gm-nm" data-testid="gm-who-name" @click="emit('who', $event)">{{ name }}</span><MerchantBadge v-if="staff" /><i v-if="staff" class="gm-staff">{{ t(m.who.owner ? 'grp.owner' : 'grp.staff') }}</i>
        <i v-else-if="m.who.role" class="gm-role" :class="m.who.role" data-testid="gm-role">{{ roleName(m.who.role) }}</i>
        <small v-if="viewer !== 'customer'">{{ whenShort(m.sent_at) }}</small>
        <small v-if="viewer !== 'customer' && m.reports" class="gm-rep" data-testid="gm-reports">{{ t('grp.report') }} {{ m.reports }}</small>
        <small v-if="viewer !== 'customer' && m.offer" class="gm-offer" data-testid="gm-offer">{{ t('grp.offer_mark') }}</small>
        <small v-if="m.picked" class="gm-pickmark" data-testid="gm-picked-mark">{{ t('gh.pick') }}</small>
      </div>
      <div v-if="m.kind === 'sticker'" class="gm-stk" data-testid="gm-sticker" @click="emit('pick')">
        <StickerMsg :id="Number(m.body)" :side="side" :mine="right" @open="v => emit('sticker', v)" />
      </div>
      <!-- a friend asked to pay an order; the platform reads a reported one as words -->
      <div v-else-if="m.kind === 'cards' && refs[0]?.k === 'payask' && viewer === 'customer'" class="gm-poll" @click="emit('pick')">
        <PayAskCard :c="m.cards?.[0]?.ask" @changed="c => emit('ask', c)" /></div>
      <div v-else-if="m.kind === 'cards' && refs[0]?.k === 'payask'" class="gm-bub" role="button" tabindex="0" @click="emit('pick')" @keydown.enter="emit('pick')">
        <span class="gm-text">{{ t('grp.kind_payask') }} {{ m.cards?.[0]?.name }} {{ m.cards?.[0]?.ask?.note }}</span></div>
      <CardMessage v-else-if="m.kind === 'cards' && refs.length" class="gm-cards" :refs="refs" :views="views" :viewer="viewer" :mine="right" :busy="busy"
        @click="emit('pick')" @go="v => emit('go', v)" @claim="v => emit('claim', v)" />
      <template v-else-if="m.kind === 'perk'">
        <div v-if="m.body" class="gm-bub" role="button" tabindex="0" @click="emit('pick')" @keydown.enter="emit('pick')"><span class="gm-text">{{ m.body }}</span></div>
        <PerkCard v-if="m.perk" :p="m.perk" :viewer="viewer" :busy="perkBusy" @claim="emit('perk', 'claim')" @use="emit('perk', 'use')"
          @remind="on => emit('perk', 'remind', on)" @vote="c => emit('perk', 'vote', c)" @due="emit('perk', 'due')" @end="emit('perk', 'end')" @result="emit('perk', 'result')"
          @run="emit('perk', 'run')" />
        <div v-else class="gm-tip" data-testid="gm-perk-gone">{{ t('grp.pk.gone_msg') }}</div>
      </template>
      <!-- a poll of a group customers made (docs/USER_GROUP_DESIGN.md §11.1); the platform reads a reported one as words -->
      <div v-else-if="m.kind === 'poll' && m.poll && viewer === 'customer'" class="gm-poll" @click="emit('pick')">
        <OwnPollCard :p="m.poll" :busy="perkBusy" @vote="c => emit('poll', 'vote', c)" @end="emit('poll', 'end')" @due="emit('poll', 'due')" @go="v => emit('go', v)" />
      </div>
      <div v-else-if="m.kind === 'poll'" class="gm-bub" role="button" tabindex="0" @click="emit('pick')" @keydown.enter="emit('pick')">
        <span class="gm-text">{{ t('grp.kind_poll') }} {{ m.poll?.question }}</span></div>
      <!-- a group order of a group customers made (docs/USER_GROUP_DESIGN.md §11.2); the platform reads a reported one as words -->
      <div v-else-if="m.kind === 'gorder' && m.gorder && viewer === 'customer'" class="gm-poll" @click="emit('pick')">
        <GroupOrderCard :c="m.gorder" @open="emit('gorder', 'open')" @due="emit('gorder', 'due')" />
      </div>
      <div v-else-if="m.kind === 'gorder'" class="gm-bub" role="button" tabindex="0" @click="emit('pick')" @keydown.enter="emit('pick')">
        <span class="gm-text">{{ t('grp.kind_gorder') }} {{ m.gorder?.store }} {{ m.body }}</span></div>
      <div v-else class="gm-bub" role="button" tabindex="0" @click="emit('pick')" @keydown.enter.self="emit('pick')">
        <span v-if="m.reply" class="gm-quote" data-testid="gm-quote">{{ m.reply.name }}：{{ quoteLine(m.reply) }}</span>
        <!-- a voice message of a group customers made (docs/USER_GROUP_DESIGN.md §7.4): its file is kept 90 days -->
        <template v-if="m.kind === 'voice'">
          <span v-if="!m.voice?.src || m.voice.gone" class="cp-gone" data-testid="gm-voice-gone">{{ t('grp.kind_voice') }} {{ t('rc.gone') }}</span>
          <VoiceBubble v-else :src="m.voice.src" :sec="m.voice.sec" :mine="right" @gone="m.voice.gone = true" />
        </template>
        <!-- a video (docs/CHAT_VIDEO_DESIGN.md §7): its file is kept as long as the chats' videos are -->
        <template v-else-if="m.kind === 'video'">
          <span v-if="!m.video?.src || m.video.gone" class="cp-gone" data-testid="gm-video-gone">{{ t('cv.gone') }}</span>
          <ChatVideoMsg v-else :src="m.video.src" :poster="m.video.poster" :sec="m.video.sec" :size="m.video.size" :w="m.video.w" :h="m.video.h" testid="gm-video"
            @gone="m.video.gone = true" />
        </template>
        <button v-else-if="m.kind === 'image' && m.image" type="button" class="gm-img" data-testid="gm-image" :aria-label="t('grp.kind_image')" @click.stop="m.image.startsWith('blob:') ? emit('pick') : emit('view')">
          <img v-small.asis :src="m.image.startsWith('blob:') ? m.image : groupImageUrl(m.image)" :alt="t('grp.kind_image')" loading="lazy" /></button>
        <span v-else class="gm-text"><b v-if="m.at_all" class="gm-at" data-testid="gm-at-all">@{{ t('ug.everyone') }}</b><b v-if="m.at_store" class="gm-at">@{{ brand }}</b><b v-for="n in m.mentions ?? []" :key="n" class="gm-at">@{{ n }}</b><template v-if="links"><template v-for="(p, i) in textPieces(m.body ?? '')" :key="i"><a v-if="p.url" class="gm-link" :href="p.url" target="_blank" rel="noopener noreferrer nofollow" data-testid="gm-link" @click.stop.prevent="emit('link', p.url as string)">{{ p.t }}</a><template v-else>{{ p.t }}</template></template></template><template v-else>{{ m.body }}</template></span>
        <MsgMeta v-if="viewer === 'customer'" :over="m.kind === 'image' || (m.kind === 'video' && !!m.video?.src && !m.video.gone)" :at="m.sent_at"
          :tick="state === 'failed' ? 'failed' : state === 'sending' ? 'sending' : m.mine && m.status === 'published' ? (seen ? 'read' : 'sent') : ''" />
      </div>
      <!-- the reader's own video the model kept from the group: why, and what they may do (效果图 06) -->
      <div v-if="held" class="gm-held" data-testid="gm-video-held" :data-appealed="held.appealed ? '' : null">
        <b>{{ t('grp.v.held') }}</b>
        <p data-testid="gm-video-why">{{ heldLine }}</p>
        <div class="gm-held-acts">
          <span v-if="held.appealed" data-testid="gm-video-appealed">{{ t('grp.v.appealed') }}</span>
          <button v-else-if="!m.video?.gone" type="button" data-testid="gm-video-appeal" @click="emit('appeal')">{{ t('grp.v.appeal') }}</button>
          <button type="button" data-testid="gm-video-drop" @click="emit('drop')">{{ t('grp.v.drop') }}</button>
        </div>
        <small>{{ t('grp.v.only_you') }}</small>
      </div>
      <small v-else-if="m.status === 'pending'" class="gm-note" data-testid="gm-pending">{{ t('grp.pending') }}</small>
      <small v-else-if="m.status === 'folded'" class="gm-note" data-testid="gm-folded">{{ t('grp.folded') }}</small>
      <small v-if="state === 'sending'" class="gm-note">{{ t('ch.sending') }}</small>
      <!-- whatever the message is, the line itself sends it again (review d70f746 F10b-2) -->
      <button v-else-if="state === 'failed'" type="button" class="gm-note bad gm-again" data-testid="gm-again" @click="emit('pick')">{{ t('ch.failed') }}</button>
      <!-- the store picked the reader's own message: they alone see this, and may say no (§7.5) -->
      <small v-if="viewer === 'customer' && m.mine && m.picked" class="gm-picked" data-testid="gm-picked">{{ t('gh.pick_mine') }} ·
        <button type="button" data-testid="gm-pick-no" @click="emit('refuse')">{{ t('gh.pick_no') }}</button></small>
      <!-- how many reacted with each emoji (§6.8): a customer taps one to react the same -->
      <MsgReacts v-if="m.reacts?.length" class="gm-reacts" :class="{ ro: viewer !== 'customer' }" :reacts="m.reacts" :mine="right"
        @toggle="e => viewer === 'customer' && emit('react', e)" />
      <!-- at the desk, how many of the members read the store's message; never who (§7, Q9) -->
      <small v-if="viewer === 'store' && m.views?.of" class="gm-views" data-testid="gm-views" :data-read="m.views.read" :data-of="m.views.of"
        :title="t('rcp.views_hint', { n: m.views.read, of: m.views.of })">
        <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z" /><circle cx="12" cy="12" r="3" /></svg>
        {{ t('rcp.views', { n: m.views.read, of: m.views.of }) }}</small>
      <slot />
    </div>
  </div>
</template>

<style>
.gm { display: flex; gap: 8px; align-items: flex-start; max-width: 88%; }
.gm.right { align-self: flex-end; flex-direction: row-reverse; }
.gm-ava { position: relative; width: 36px; height: 36px; border-radius: 10px; border: 0; padding: 0; flex: none; overflow: visible; display: grid; place-items: center; cursor: pointer;
  background: #6f8f3a; color: #fff; font: inherit; font-weight: 700; font-size: 15px; }
.gm-ava img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
.gm-ava i { font-style: normal; }
.gm-ava.t1 { background: #2f6ea3; } .gm-ava.t2 { background: #b4584a; } .gm-ava.t3 { background: #8a6a2b; } .gm-ava.t4 { background: #5d6fa8; } .gm-ava.t5 { background: #3f8a7a; }
.gm.staff .gm-ava { background: var(--red, #a02c20); }
.gm-mark { position: absolute; inset-inline-end: -3px; bottom: -3px; background: var(--gold, #f4cf73); color: var(--red, #a02c20); font-size: 9px; line-height: 13px; padding: 0 3px; border-radius: 4px; }
.gm-col { display: flex; flex-direction: column; gap: 3px; min-width: 0; align-items: flex-start; }
.gm.right .gm-col { align-items: flex-end; }
.gm-name { display: flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; font-size: 12px; color: var(--muted, #7b6657); }
.gm-nm { cursor: pointer; }
.gm-staff { font-style: normal; font-size: 11px; background: var(--gold-soft, #fbe7b3); color: #8a5a00; border-radius: 4px; padding: 0 5px; }
.gm-role { font-style: normal; font-size: 11px; background: #e3ecf7; color: #2c5a8f; border-radius: 4px; padding: 0 5px; }
.gm-role.owner { background: var(--gold-soft, #fbe7b3); color: #8a5a00; }
.gm-rep { color: #b42318; }
.gm-offer { color: #9a3412; background: #ffedd5; border-radius: 4px; padding: 0 5px; }
.gm-pickmark { color: #fff; background: var(--red, #a02c20); border-radius: 4px; padding: 0 5px; font-size: 11px; }
.gm-picked { max-width: 260px; font-size: 11.5px; line-height: 1.45; color: var(--muted, #8a7768); background: rgba(0, 0, 0, .04); border-radius: 8px; padding: 4px 8px; text-align: start; }
.gm-picked button { border: 0; background: none; padding: 0; font: inherit; color: var(--red, #a02c20); text-decoration: underline; cursor: pointer; }
.gm-bub { background: #fff; border-radius: 4px 14px 14px 14px; padding: 8px 12px; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 15px; line-height: 1.45;
  box-shadow: 0 1px 1px rgba(0, 0, 0, .04); cursor: pointer; max-width: 100%; color: var(--ink); }
.gm.right .gm-bub { background: var(--red, #a02c20); color: #fff; border-radius: 14px 4px 14px 14px; }
.gm.right.staff .gm-bub { background: #eaf4ea; color: var(--ink); border: 1px solid #cfe5cf; }
.gm.lit .gm-bub { box-shadow: 0 0 0 2px #f08a4b; }
.gm.on .gm-bub, .gm.on .gm-cards, .gm.on .gm-poll .pk { outline: 2px solid #f5a524; outline-offset: 2px; }
.gm-poll { cursor: pointer; max-width: 100%; }
.gm.failed .gm-bub { opacity: .6; }
.gm-quote { display: block; font-size: 12.5px; color: #6b5a4c; background: rgba(0, 0, 0, .05); border-inline-start: 3px solid #d9b25f; border-radius: 4px; padding: 3px 8px; margin-bottom: 5px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 260px; }
.gm.right:not(.staff) .gm-quote { color: #fbe7b3; background: rgba(255, 255, 255, .14); }
.gm-at { font-weight: 600; color: #c2410c; margin-inline-end: 4px; }
.gm-link { color: #1d4ed8; text-decoration: underline; overflow-wrap: anywhere; }
.gm.right:not(.staff) .gm-link { color: #fff; }
.gm.right:not(.staff) .gm-at { color: #ffd9a8; }
.gm-bub:has(.gm-img) { padding: 4px; background: #fff !important; }
.gm-img { display: block; border: 0; padding: 0; background: none; cursor: zoom-in; }
.gm-img img { display: block; max-width: min(220px, 60vw); max-height: 260px; border-radius: 10px; }
.gm-bub:has(.gm-img) { position: relative; }
.gm-bub:has(.cvm) { position: relative; padding: 4px; background: #fff !important; }
.gm-held { max-width: min(300px, 76vw); background: #fff; border: 1px solid #f3c7bf; border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; text-align: start; }
.gm-held b { color: #b42318; font-size: 14px; }
.gm-held p { margin: 0; font-size: 13.5px; line-height: 1.5; color: var(--ink, #2f1810); white-space: pre-wrap; }
.gm-held-acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.gm-held-acts button { border: 1px solid var(--line, #e6d8c4); background: #fff; border-radius: 999px; padding: 3px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink, #2f1810); }
.gm-held-acts span { font-size: 12.5px; color: #9a6700; }
.gm-held small { justify-self: end; font-size: 11.5px; color: var(--muted, #8a7768); }
.gm.cont { margin-top: -5px; }
.gm-ava.gap { visibility: hidden; height: 1px; }
.gm.right .ix-meta { color: rgba(255, 246, 227, .78); }
.gm.right.staff .ix-meta { color: #9a8a7b; }
.gm-stk { cursor: pointer; }
.gm-cards { max-width: min(320px, 76vw); }
.gm-note { font-size: 11.5px; color: #9a6700; } .gm-note.bad { color: #b42318; }
.gm-again { border: 0; background: none; padding: 2px 0; font-family: inherit; text-align: start; text-decoration: underline; cursor: pointer; }
.gm-reacts { margin: -8px 6px 0; max-width: 100%; }
.gm-reacts.ro button { cursor: default; }
.gm-views { display: inline-flex; align-items: center; gap: 4px; margin: 2px 6px 0; padding: 1px 8px; border-radius: 999px;
  background: rgba(0, 0, 0, .05); color: #7a6a5c; font-size: 11.5px; cursor: help; font-variant-numeric: tabular-nums; }
.gm-post { align-self: center; display: flex; align-items: center; gap: 10px; width: min(360px, 92%); border: 1px solid #f1d58a; background: #fffaf0; border-radius: 12px; padding: 8px 12px;
  font: inherit; text-align: start; cursor: pointer; box-shadow: 0 1px 2px rgba(0, 0, 0, .04); }
.gm-post:disabled { cursor: default; }
.gm-post-ic { font-size: 18px; flex: none; }
.gm-post-t { display: grid; gap: 1px; min-width: 0; flex: 1; }
.gm-post-t b { font-size: 13.5px; color: var(--ink, #2f1810); }
.gm-post-t small { font-size: 12px; color: var(--muted, #7b6657); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gm-post i { font-style: normal; font-size: 13px; color: var(--red, #a02c20); white-space: nowrap; }
.gm-tip { align-self: center; background: rgba(0, 0, 0, .05); color: #7b6657; font-size: 12px; border-radius: 10px; padding: 4px 12px; max-width: 92%; text-align: center; }
@media (min-width: 768px) { .gm { max-width: 70%; } }
</style>
