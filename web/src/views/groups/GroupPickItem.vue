<script setup lang="ts">
// A pick (精华) on a group's home (docs/PROFILE_MOMENTS_DESIGN.md §7.3,
// §7.5): the message as the chat has it, under its writer's picture and name,
// with a red 精华, who of the staff picked it, and the way back to the chat.
// Its likes are the chat's reactions to it; to answer, one replies in the chat.
import { computed } from 'vue'
import { cardKey, type CardView } from '../../cards'
import { groupImageUrl, quoteLine, whenShort } from '../../groups'
import type { HomePick } from '../../groupHome'
import { runTitle } from '../../runs'
import { t } from '../../i18n'
import { avatarOf } from '../../posts'
import type { StickerSide } from '../../stickers'
import StickerMsg from '../chat/StickerMsg.vue'
import MerchantBadge from '../im/MerchantBadge.vue'
import MsgReacts from '../im/MsgReacts.vue'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')

const props = defineProps<{ pick: HomePick; brand: string; logo?: string; side: StickerSide; pinned?: boolean }>()
const emit = defineEmits<{ chat: []; card: [v: CardView] }>()
const m = computed(() => props.pick.msg)
const staff = computed(() => m.value.who.kind === 'staff')
const pic = computed(() => staff.value ? props.logo ?? '' : avatarOf({ kind: 'customer', name: m.value.who.name, handle: m.value.who.handle, avatar: m.value.who.avatar }))
const refs = computed(() => (m.value.cards ?? []).map(v => ({ k: v.k, id: v.id, b: v.b })))
const views = computed(() => Object.fromEntries((m.value.cards ?? []).map(v => [cardKey(v), v])))
const perkLine = computed(() => {
  const p = m.value.perk
  if (!p) return ''
  if (p.kind === 'run') return p.run ? runTitle(p.run, p.run.timezone) : p.question ?? ''
  return p.kind === 'poll' ? p.question ?? '' : p.name ?? ''
})
</script>

<template>
  <article class="gpi" data-testid="gh-pick" :data-seq="m.seq">
    <span class="gpi-av" :class="{ staff }"><img v-small="100" v-if="pic" :src="pic" alt="" loading="lazy" /><i v-else>{{ [...(staff ? brand || m.who.name : m.who.name)][0] }}</i></span>
    <div class="gpi-main">
      <div class="gpi-hd">
        <b class="gpi-nm">{{ m.who.name }}</b><MerchantBadge v-if="staff" />
        <i class="gpi-tag" data-testid="gh-pick-tag">{{ t('gh.pick') }}</i>
        <i v-if="pinned" class="gpi-pin">{{ t('gh.pinned') }}</i>
      </div>
      <p v-if="m.reply" class="gpi-quote" data-testid="gh-pick-quote">{{ m.reply.name }}：{{ quoteLine(m.reply) }}</p>
      <div v-if="m.kind === 'image' && m.image" class="gpi-img"><button type="button" @click="emit('chat')"><img v-small="250" :src="groupImageUrl(m.image)" :alt="t('grp.kind_image')" loading="lazy" /></button></div>
      <div v-else-if="m.kind === 'sticker'" class="gpi-stk"><StickerMsg :id="Number(m.body)" :side="side" :mine="false" /></div>
      <CardMessage v-else-if="m.kind === 'cards' && refs.length" class="gpi-cards" :refs="refs" :views="views" viewer="customer" :mine="false" @go="v => emit('card', v)" @claim="emit('chat')" />
      <div v-else-if="m.kind === 'perk'" class="gpi-perk"><p v-if="m.body">{{ m.body }}</p><b v-if="perkLine">{{ perkLine }}</b></div>
      <p v-else class="gpi-tx" data-testid="gh-pick-text"><b v-for="n in m.mentions ?? []" :key="n" class="gpi-at">@{{ n }}</b>{{ m.body }}</p>
      <MsgReacts v-if="m.reacts?.length" class="gpi-reacts" :reacts="m.reacts" />
      <div class="gpi-ft">
        <time>{{ whenShort(m.sent_at) }}</time>
        <small data-testid="gh-pick-by">{{ t('gh.picked_by', { by: pick.by || brand }) }}</small>
        <span class="grow"></span>
        <button type="button" class="gpi-go" :title="t('gh.pick_likes')" data-testid="gh-pick-chat" @click="emit('chat')">{{ t('gh.in_chat') }} ›</button>
      </div>
    </div>
  </article>
</template>

<style scoped>
.gpi { display: grid; grid-template-columns: 44px minmax(0, 1fr); gap: 12px; padding: 16px; border-bottom: 1px solid #f1e7da; background: var(--paper, #fff); }
.gpi-av { width: 44px; height: 44px; border-radius: 10px; background: #6f8f3a; color: #fff; display: grid; place-items: center; overflow: hidden; font-weight: 700; font-size: 18px; }
.gpi-av.staff { background: var(--red, #9b1c1c); }
.gpi-av img { width: 100%; height: 100%; object-fit: cover; }
.gpi-av i { font-style: normal; }
.gpi-main { min-width: 0; }
.gpi-hd { display: flex; align-items: center; gap: 6px; min-height: 22px; flex-wrap: wrap; }
.gpi-nm { color: var(--red, #9b1c1c); font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 70%; }
.gpi-tag { font-style: normal; font-size: 11px; line-height: 16px; padding: 0 6px; border-radius: 4px; background: var(--red, #a02c20); color: #fff; flex: none; }
.gpi-pin { font-style: normal; font-size: 11px; line-height: 16px; padding: 0 6px; border-radius: 4px; border: 1px solid #e2c9a6; color: #8a5a00; flex: none; }
.gpi-quote { margin: 6px 0 0; font-size: 13px; color: var(--muted); border-inline-start: 3px solid #e7d6bf; padding-inline-start: 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gpi-tx { margin: 6px 0 0; font-size: 15px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.gpi-at { color: #3d5f8f; font-weight: 500; margin-inline-end: 4px; }
.gpi-img { margin-top: 8px; }
.gpi-img button { border: 0; padding: 0; background: #f1e7da; border-radius: 6px; overflow: hidden; cursor: pointer; max-width: min(66%, 260px); display: block; }
.gpi-img img { width: 100%; display: block; max-height: 320px; object-fit: cover; }
.gpi-stk { margin-top: 6px; }
.gpi-cards { margin-top: 8px; max-width: min(420px, 100%); }
.gpi-perk { margin-top: 8px; padding: 10px 12px; background: #fdf6ea; border: 1px solid #f0dcc0; border-radius: 12px; max-width: 420px; }
.gpi-perk p { margin: 0 0 4px; font-size: 14px; }
.gpi-perk b { font-size: 14px; }
.gpi-reacts { margin-top: 6px; pointer-events: none; }
.gpi-ft { display: flex; align-items: center; gap: 8px; margin-top: 8px; font-size: 12px; color: var(--muted); flex-wrap: wrap; }
.gpi-ft .grow { flex: 1; }
.gpi-go { border: 0; background: none; padding: 0; color: #3d5f8f; cursor: pointer; font-size: 13px; }
</style>
