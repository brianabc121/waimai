<script setup lang="ts">
// A store's card (docs/PROFILE_MOMENTS_DESIGN.md §5.3, mockup 04): opened
// from a staff member's picture in a group or the store's picture in the
// chat. The brand, open or not, rating, how far; its last posts, which open
// the store page's "动态"; its fans' group; "进店点单" and "私聊店铺". It
// speaks of the store only: staff are not members of the community.
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { pick, t } from '../../i18n'
import { count, type FollowState } from '../../follows'
import { storeCard, type StoreCard } from '../../profile'
import { storePath } from '../../site'
import MerchantBadge from '../im/MerchantBadge.vue'
import ProfileSheet from './ProfileSheet.vue'
import ThumbStrip from './ThumbStrip.vue'
import FollowButton from '../plaza/FollowButton.vue'

// name and logo: as the conversation showed them, until the card is read;
// chat: the card was opened in the chat with the store (no "私聊店铺" then)
const props = defineProps<{ slug: string; brand?: number; name?: string; logo?: string; chat?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
const card = ref<StoreCard | null>(null), error = ref('')

watch(() => [props.slug, props.brand], async () => {
  card.value = null; error.value = ''
  try { card.value = await storeCard(props.slug, props.brand ?? 0) } catch { error.value = t('pf.load_failed') }
}, { immediate: true })

const name = computed(() => card.value ? pick(card.value.store.name, card.value.store.name_en ?? '') : props.name ?? '')
const logo = computed(() => card.value?.store.logo || props.logo || '')
const slug = computed(() => card.value?.store.slug || props.slug)
const line = computed(() => {
  const c = card.value
  if (!c) return []
  // the score under the platform's rules, a new store's default too (docs/RATING_DESIGN.md)
  // "粉丝 N" at the end (docs/FOLLOW_DESIGN.md GS51)
  return [c.rating ? `★ ${c.rating.toFixed(1)}` : t('pf.no_rating'), t(c.open_now ? 'pf.open' : 'pf.closed'), c.km != null ? t('pf.km', { km: c.km }) : '',
    c.follow ? t('fo.fans_n', { n: count(c.follow.followers) }) : '']
})
const said = ref('')
function followed(st: FollowState) {
  const f = card.value?.follow
  if (f) Object.assign(f, { followed: st.followed, followers: st.followers, starred: st.followed && !!f.starred })
}
function go(to: string) { emit('close'); void router.push(to) }
const feed = () => go(storePath(slug.value) + '?tab=feed')
</script>

<template>
  <ProfileSheet testid="store-card" :label="name" @close="emit('close')">
    <div class="pf-who">
      <span class="pf-ava sq" :style="card?.store.color && !logo ? { background: card.store.color } : {}"><img v-small="80" v-if="logo" :src="logo" alt="" /><template v-else>{{ [...name][0] ?? '' }}</template></span>
      <span class="pf-nm"><b><span data-testid="pf-name">{{ name }}</span><MerchantBadge /></b>
        <small v-if="card" data-testid="pf-sub"><template v-for="(x, i) in line" :key="i"><template v-if="x"><template v-if="i"> · </template><span :class="{ star: i === 0 && card.reviews, on: i === 1 && card.open_now }">{{ x }}</span></template></template></small></span>
    </div>
    <div v-if="error" class="banner bad small" style="margin-top:10px">{{ error }}</div>
    <template v-if="card">
      <ThumbStrip :label="t('pf.store_posts')" :count="card.posts" :thumbs="card.thumbs" testid="pf-store-strip" @open="feed" />
      <template v-if="card.group">
        <a v-if="card.group.mine" class="pf-grp" :href="`/groups/${card.group.mine}`" data-testid="pf-group" data-in="1" @click.prevent="go(`/groups/${card.group.mine}`)">
          <span class="g"><img v-small="80" v-if="logo" :src="logo" alt="" /><template v-else>{{ [...name][0] }}</template></span>
          <span>{{ t('pf.in_group', { name: card.group.name }) }}</span><em>{{ t('pf.open_group') }} ›</em></a>
        <a v-else class="pf-grp" :href="`/g/${card.group.code}`" data-testid="pf-group" @click.prevent="go(`/g/${card.group.code}`)">
          <span class="g"><img v-small="80" v-if="logo" :src="logo" alt="" /><template v-else>{{ [...name][0] }}</template></span>
          <span>{{ t('pf.join_group', { name: card.group.name }) }}</span><em>{{ t('pf.join') }} ›</em></a>
      </template>
      <div class="pf-btns" :style="chat ? { gridTemplateColumns: '1fr' } : {}">
        <button type="button" class="pf-btn" data-testid="pf-order" @click="go(storePath(slug))">{{ t('pf.order') }}</button>
        <button v-if="!chat" type="button" class="pf-btn line" data-testid="pf-dm" @click="go(`/chat/${slug}`)">{{ t('pf.dm_store') }}</button>
      </div>
      <div v-if="card.follow" class="pf-fo">
        <FollowButton kind="store" :id="slug" :name="name" :followed="card.follow.followed" :starred="card.follow.starred" source="card" menu up wide quiet
          @change="followed" @star="on => { if (card?.follow) card.follow.starred = on }" @said="s => { said = s }" />
      </div>
      <p v-if="said" class="pf-foot" role="status" data-testid="pf-follow-said">{{ said }}</p>
    </template>
  </ProfileSheet>
</template>
