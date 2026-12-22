<script setup lang="ts">
// A customer's posts as the store sees them (docs/PROFILE_MOMENTS_DESIGN.md
// §8.3, mockup 06): a drawer from the right on a computer, the whole page on
// a phone; their cover, picture, name and line on top; "全部" as their page's
// album, "和本店有关" the posts showing this store, their comments under its
// posts and their reviews. Read only: a post opens in a new tab.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { latest } from '../../retry'
import { intlTag, t } from '../../i18n'
import { avatarOf, type FeedPost } from '../../posts'
import { customerMoments, type CardFrom, type CustomerCardData, type CustomerMomentsData } from '../../customerCard'
import MomentsAlbum from '../profile/MomentsAlbum.vue'
import { avaColour, avaText } from './deskAva'
import './ccdStrings'
import '../profile/profile.css'
import './customercard.css'

const props = defineProps<{ bid: number; cid: number; from: CardFrom; refId?: number; card: CustomerCardData; ours?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const tab = ref<'all' | 'ours'>(props.ours ? 'ours' : 'all')
const data = ref<CustomerMomentsData | null>(null), posts = ref<FeedPost[]>([]), error = ref(''), busy = ref(false)

// Each tab asks for itself, whatever is still on its way, and an answer that
// comes after the tab changed is dropped: the first tab's answer used to
// land under the next tab's heading (which never asked, `busy` being on), or
// a late "more" left the drawer blank (review 21f1e0c F10a-2)
const turn = latest()
async function load(more = false) {
  if (more && busy.value) return
  const mine = turn.next()
  busy.value = true; error.value = ''
  try {
    const r = await customerMoments(props.bid, props.cid, props.from, props.refId ?? 0, tab.value === 'ours', more ? posts.value.length : 0)
    if (!mine()) return
    if (more) posts.value = [...posts.value, ...r.posts]
    else { data.value = r; posts.value = r.posts }
    if (data.value) data.value.more = r.more
  } catch (e) { if (mine()) error.value = e instanceof ApiError ? e.message : String(e) } finally { if (mine()) busy.value = false }
}
watch(tab, () => { data.value = null; posts.value = []; void load() }, { immediate: true })

const c = computed(() => props.card)
const name = computed(() => c.value.nickname || c.value.store.name)
const pic = computed(() => c.value.handle && c.value.avatar ? avatarOf({ kind: 'customer', name: '', handle: c.value.handle, avatar: true }) : '')
const ava = computed(() => avaText(name.value, c.value.store.phone_tail))
const oursN = computed(() => c.value.ours.shown + c.value.ours.comments + c.value.ours.reviews)
const day = (s: string) => new Date(s).toLocaleDateString(intlTag(), { year: 'numeric', month: 'numeric', day: 'numeric' })
const why = computed(() => data.value?.why ? t('ccd.why_' + data.value.why) : '')
const empty = computed(() => !!data.value && !posts.value.length && !data.value.comments.length && !data.value.reviews.length)
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') emit('close') }
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <div class="cm-mask" data-testid="cm-mask" @click.self="emit('close')">
      <aside class="cm-drawer warm" role="dialog" :aria-label="t('ccd.posts')" data-testid="customer-moments" :data-cid="cid">
        <header class="cm-top" :class="{ none: !c.cover }">
          <img v-if="c.cover" :src="c.cover" alt="" data-testid="cm-cover" />
          <button type="button" class="cm-x" :aria-label="t('close')" data-testid="cm-close" @click="emit('close')">×</button>
          <b class="cm-name" data-testid="cm-name">{{ name }}</b>
          <span class="cm-ava" :style="{ background: avaColour(cid) }"><img v-if="pic" :src="pic" alt="" /><template v-else>{{ ava.text }}</template></span>
        </header>
        <p v-if="c.bio" class="cm-bio">{{ c.bio }}<template v-if="c.city"> · 📍 {{ c.city }}</template></p>
        <div class="cm-tabs" role="tablist">
          <button type="button" role="tab" :class="{ on: tab === 'all' }" :aria-selected="tab === 'all'" data-testid="cm-tab-all" @click="tab = 'all'">{{ t('ccd.tab_all', { n: c.posts }) }}</button>
          <button type="button" role="tab" :class="{ on: tab === 'ours' }" :aria-selected="tab === 'ours'" data-testid="cm-tab-ours" @click="tab = 'ours'">{{ t('ccd.tab_ours', { n: oursN }) }}</button>
        </div>
        <div class="cm-body" data-testid="cm-body" :data-tab="tab">
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <p v-if="why" class="cc-why" data-testid="cm-why">{{ why }}</p>
          <p v-else-if="data?.hidden && tab === 'all'" class="cc-why">{{ t('ccd.hidden') }}</p>
          <p v-if="c.visibility === 'month' && tab === 'all'" class="cc-small">{{ t('pf.month_note') }}</p>
          <template v-if="data">
            <h4 v-if="tab === 'ours' && posts.length" class="cm-h">{{ t('ccd.sec_shown') }}</h4>
            <MomentsAlbum v-if="posts.length" :posts="posts" :to="id => `/p/${id}`" tab data-testid="cm-album" />
            <button v-if="data.more" type="button" class="btn small cm-more" :disabled="busy" data-testid="cm-more" @click="load(true)">{{ t('ccd.more') }}</button>
            <template v-if="tab === 'ours'">
              <template v-if="data.comments.length">
                <h4 class="cm-h">{{ t('ccd.sec_comments') }}</h4>
                <a v-for="k in data.comments" :key="k.id" class="cm-row" :href="`/p/${k.post_id}`" target="_blank" rel="noopener" data-testid="cm-comment">
                  <small>{{ day(k.at) }} · {{ t('ccd.on_post', { post: k.post }) }}</small><span>{{ k.body }}</span></a>
              </template>
              <template v-if="data.reviews.length">
                <h4 class="cm-h">{{ t('ccd.sec_reviews') }}</h4>
                <div v-for="r in data.reviews" :key="r.id" class="cm-row" data-testid="cm-review">
                  <small><span class="cm-stars">{{ '★'.repeat(r.rating) }}{{ '☆'.repeat(5 - r.rating) }}</span> {{ day(r.at) }} · {{ t('ccd.order_no', { no: r.order_no }) }}</small>
                  <span v-if="r.comment">{{ r.comment }}</span></div>
              </template>
            </template>
            <p v-if="empty && !why && !data.hidden" class="cc-why">{{ tab === 'ours' ? t('ccd.none_ours') : t('pf.none_yet') }}</p>
          </template>
          <p class="cc-small">{{ t('ccd.note') }}</p>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
