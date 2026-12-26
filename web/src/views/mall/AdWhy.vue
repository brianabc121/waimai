<script setup lang="ts">
// "Why you see this ad" (docs/MALL_ADS_DESIGN.md TG9): where the store paid
// to be (stores nearby, a search word, in-store services), how ads are
// ranked and what they are not; and reporting the ad (§11, §18.6 point 2),
// from the card's own token, signed in or not. A sheet from the bottom on
// a phone, a box in the middle from a tablet up. StoreCard, the in-store
// services list, and the plaza's homes, directory, 二手 and jobs (AdMark,
// docs/LISTING_ADS_DESIGN.md TG71: who pays for it, why it fits; a person's
// own 推一推 is reported as the listing itself, on its page, §20.4).
import { computed, ref } from 'vue'
import { ApiError, post } from '../../api'
import { extend, t } from '../../i18n'
import { deviceID } from '../../postStats'
import { TG_REPORT_REASONS } from '../../tgAd'

// the box's texts are here, not in tgAd.ts: StoreCard and the services
// list load this box only when the ⓘ is tapped, so the mall's first page
// does not carry them (e2e/pageweight.cjs)
extend({
  'tg.ad.why_1': ['这家店付费推广了“附近的店”。', 'This store pays to be shown among the stores near you.'],
  'tg.ad.why_search': ['这家店付费推广了“{w}”。', 'This store pays to be shown for “{w}”.'],
  'tg.ad.why_services': ['这家店付费推广了“到店服务”。', 'This store pays to be shown among in-store services.'],
  'tg.ad.why_2': ['广告按商家的出价和店铺质量（评分、点的人多不多、离你多远）排，只给能送到你这里、正在营业的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how far it is from you). Only stores that are open and deliver to you are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_2_search': ['广告按商家的出价和店铺质量（评分、点的人多不多、和你搜的有多相关）排，只给能送到你这里、正在营业的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how well it fits what you searched). Only stores that are open and deliver to you are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_2_services': ['广告按商家的出价和店铺质量（评分、点的人多不多、离你多远）排，只给今天或明天约得到的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how far it is from you). Only stores you can book today or tomorrow are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_3': ['每页广告不超过两成，其他店照综合排序。点进去的价钱、活动、配送费都和自己找进来的一样。',
    'Ads are at most one in five on a page; the other stores keep their usual order. Prices, offers and delivery fees are the same as when you find the store yourself.'],
  'tg.ad.why_3_search': ['广告不超过三成，其他店照搜索结果的顺序。点进去的价钱、活动、配送费都和自己找进来的一样。',
    'Ads are at most three in ten; the other stores keep the order of the results. Prices, offers and delivery fees are the same as when you find the store yourself.'],
  'tg.ad.why_3_services': ['每页广告不超过两成，其他店照离你远近排。点进去的价钱、活动都和自己找进来的一样。',
    'Ads are at most one in five on a page; the other stores keep their order by distance. Prices and offers are the same as when you find the store yourself.'],
  'tg.ad.why_4': ['评分和评价不能花钱买。', 'Ratings and reviews cannot be bought.'],
  'tg.ad.ok': ['知道了', 'Got it'],
  // the plaza's lists (docs/LISTING_ADS_DESIGN.md TG71): who pays, why it fits, how it is ranked
  'tg.ad.why_by': ['这是广告，由“{b}”付费推广。', 'This is an ad, paid for by “{b}”.'],
  'tg.ad.why_home_2': ['给你看是因为它符合你选的条件（这个城市圈、这个标签和你勾的筛选）。广告按推广人的出价和信息质量（写得全不全、执照核对过没有、看的人点不点）排，只从符合条件的房源里挑，不按你的个人资料投。',
    'You see it because it fits what you chose (this city, this tab and your filters). Ads are ranked by what the advertiser bids and how good the listing is (how complete, whether the licence was checked, whether people tap it); they are picked only from homes that fit, and nothing about you is used.'],
  'tg.ad.why_home_3': ['广告不超过两成（搜索时三成），同一个推广人一页最多一条，其他房源照“最新发布”排。',
    'Ads are at most one in five (three in ten in a search), one per advertiser on a page; the other homes keep the newest-first order.'],
  'tg.ad.why_home_4': ['“看过的人说”、核对标记和评价不能花钱买。', 'What viewers said, checked marks and reviews cannot be bought.'],
  'tg.ad.why_yp_2': ['给你看是因为它在这个城市圈和分类里，也符合你选的条件。广告按推广人的出价和信息质量（资料全不全、推荐多不多、点的人多不多、离你多远）排，不按你的个人资料投。',
    'You see it because it is in this city and category and fits what you chose. Ads are ranked by what the advertiser bids and how good the entry is (how complete, how many recommend it, whether people tap it, how far it is); nothing about you is used.'],
  'tg.ad.why_yp_3': ['广告不超过两成（搜索时三成），同一个推广人一页最多一条，其他条目照“离我近”排。',
    'Ads are at most one in five (three in ten in a search), one per advertiser on a page; the other entries keep their order by distance.'],
  'tg.ad.why_yp_4': ['推荐、评论和“平台核实”不能花钱买。', 'Recommendations, comments and the platform\'s check cannot be bought.'],
  // a person's own 推一推 (docs/LISTING_ADS_DESIGN.md TG80): who pays is who listed it
  'tg.ad.why_person': ['这是广告，由发布的人自己付费推广（推一推）。', 'This is an ad, paid for by the person who posted it.'],
  'tg.ad.why_market_2': ['给你看是因为它在这个城市圈里，也符合你搜的和选的条件。广告按出价和信息质量（写得全不全、卖家评价、点的人多不多、离你多远）排，不按你的个人资料投。',
    'You see it because it is in this city and fits what you searched and chose. Ads are ranked by the bid and how good the listing is (how complete, the seller’s reviews, whether people tap it, how far it is); nothing about you is used.'],
  'tg.ad.why_market_3': ['广告不超过两成（搜索时三成），同一个人一页最多一条，其他闲置照“附近”排。', 'Ads are at most one in five (three in ten in a search), one per person on a page; the other listings keep their order by distance.'],
  'tg.ad.why_market_4': ['卖家评价和价钱不能花钱买，点进去和自己找进来的一样。', 'Reviews and prices cannot be bought; the listing is the same as when you find it yourself.'],
  'tg.ad.rp.listing': ['个人推的广告，请到信息页里举报这条信息。', 'For an ad a person paid for, report the listing itself on its page.'],
  // a job (docs/LISTING_ADS_DESIGN.md §20.7)
  'tg.ad.why_jobs_2': ['给你看是因为它在这个城市圈里，也符合你搜的和选的条件。广告按出价和信息质量（写得全不全、投递有没有及时看、点的人多不多、离你多远）排，不按你的个人资料投。',
    'You see it because it is in this city and fits what you searched and chose. Ads are ranked by the bid and how good the job post is (how complete, whether applications are opened in time, whether people tap it, how far it is); nothing about you is used.'],
  'tg.ad.why_jobs_3': ['广告不超过两成（搜索时三成），同一个招聘方一页最多一条，其他职位照“附近”排。', 'Ads are at most one in five (three in ten in a search), one per employer on a page; the other jobs keep their order by distance.'],
  'tg.ad.why_jobs_4': ['认证和评分不能花钱买，投递和自己找进来的一样。', 'Checks and ratings cannot be bought; applying is the same as when you find the job yourself.'],
})

// reporting an ad's card (§11, §18.6 point 2): what is wrong with it; the
// platform reads it with the card's place, never with who sent it
extend({
  'tg.ad.report': ['举报这个广告', 'Report this ad'],
  'tg.ad.rp.title': ['这个广告有什么问题？', 'What is wrong with this ad?'],
  'tg.ad.rp.wrong': ['店铺和广告上写的不符', 'The store is not what the ad says'],
  'tg.ad.rp.misleading': ['误导人（价格、优惠、配送费写得不对）', 'It misleads (price, offers or delivery fee wrong)'],
  'tg.ad.rp.offensive': ['让人不舒服', 'It is offensive'],
  'tg.ad.rp.other': ['其他', 'Something else'],
  'tg.ad.rp.detail': ['补充说明（可不填，最多 500 字）', 'More about it (optional, up to 500 characters)'],
  'tg.ad.rp.send': ['提交', 'Send'],
  'tg.ad.rp.back': ['返回', 'Back'],
  'tg.ad.rp.thanks': ['谢谢，平台会看这条举报。', 'Thank you: the platform will look at it.'],
  'tg.ad.rp.pick': ['选一个原因', 'Choose a reason'],
  'tg.ad.rp.old': ['这个广告已经过了很久，刷新页面再举报', 'This ad was shown too long ago: reload the page and report it again'],
  'tg.e.TG_REPORTED': ['你今天已经举报过这个广告了', 'You reported this ad today already'],
})

const props = defineProps<{ ad: { kind?: string; term?: string; token?: string; by?: string; person?: boolean } }>()
const emit = defineEmits<{ (e: 'close'): void }>()
const lines = computed(() => {
  const k = props.ad.kind
  const by = props.ad.person ? t('tg.ad.why_person') : t('tg.ad.why_by', { b: props.ad.by ?? '' })
  if (k?.startsWith('homes_')) return [by, t('tg.ad.why_home_2'), t('tg.ad.why_home_3'), t('tg.ad.why_home_4')]
  if (k === 'yp') return [by, t('tg.ad.why_yp_2'), t('tg.ad.why_yp_3'), t('tg.ad.why_yp_4')]
  if (k === 'market') return [by, t('tg.ad.why_market_2'), t('tg.ad.why_market_3'), t('tg.ad.why_market_4')]
  if (k === 'jobs') return [by, t('tg.ad.why_jobs_2'), t('tg.ad.why_jobs_3'), t('tg.ad.why_jobs_4')]
  if (k === 'search') return [t('tg.ad.why_search', { w: props.ad.term ?? '' }), t('tg.ad.why_2_search'), t('tg.ad.why_3_search'), t('tg.ad.why_4')]
  if (k === 'services') return [t('tg.ad.why_services'), t('tg.ad.why_2_services'), t('tg.ad.why_3_services'), t('tg.ad.why_4')]
  return [t('tg.ad.why_1'), t('tg.ad.why_2'), t('tg.ad.why_3'), t('tg.ad.why_4')]
})

const reporting = ref(false), sent = ref(false), busy = ref(false)
const reason = ref(''), detail = ref(''), error = ref('')
async function send() {
  if (busy.value) return
  if (!reason.value) { error.value = t('tg.ad.rp.pick'); return }
  busy.value = true; error.value = ''
  try {
    await post('/mall/tg/report', { token: props.ad.token, device: deviceID(), reason: reason.value, detail: detail.value.trim() })
    sent.value = true
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'TG_REPORTED' ? t('tg.e.TG_REPORTED') : code === 'TG_REPORT_LISTING' ? t('tg.ad.rp.listing') : code === 'VALIDATION' ? t('tg.ad.rp.old') : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <Teleport to="body">
    <div class="adwhy" role="dialog" aria-modal="true" :aria-label="t('tg.ad.why')" data-testid="mall-ad-why" @click.self="emit('close')">
      <div class="sheet">
        <template v-if="!reporting">
          <h4>{{ t('tg.ad.why') }}</h4>
          <ul><li v-for="(l, i) in lines" :key="i">{{ l }}</li></ul>
          <button class="ok" data-testid="mall-ad-why-ok" @click="emit('close')">{{ t('tg.ad.ok') }}</button>
          <p v-if="ad.person" class="plain" data-testid="mall-ad-report-listing">{{ t('tg.ad.rp.listing') }}</p>
          <button v-else-if="ad.token" class="link" data-testid="mall-ad-report" @click="reporting = true">{{ t('tg.ad.report') }}</button>
        </template>
        <template v-else-if="sent">
          <h4>{{ t('tg.ad.report') }}</h4>
          <p class="said" data-testid="mall-ad-report-sent">{{ t('tg.ad.rp.thanks') }}</p>
          <button class="ok" @click="emit('close')">{{ t('tg.ad.ok') }}</button>
        </template>
        <form v-else data-testid="mall-ad-report-form" @submit.prevent="send">
          <h4>{{ t('tg.ad.rp.title') }}</h4>
          <label v-for="r in TG_REPORT_REASONS" :key="r" class="pick"><input v-model="reason" type="radio" name="tg-report" :value="r" :data-testid="'mall-ad-report-' + r" /> {{ t('tg.ad.rp.' + r) }}</label>
          <textarea v-model="detail" maxlength="500" rows="3" :placeholder="t('tg.ad.rp.detail')" data-testid="mall-ad-report-detail"></textarea>
          <p v-if="error" class="err" data-testid="mall-ad-report-error">{{ error }}</p>
          <button class="ok" :disabled="busy" data-testid="mall-ad-report-send">{{ t('tg.ad.rp.send') }}</button>
          <button type="button" class="link" @click="reporting = false; error = ''">{{ t('tg.ad.rp.back') }}</button>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.adwhy { position: fixed; inset: 0; z-index: 90; background: rgba(40, 20, 10, .45); display: flex; align-items: flex-end; justify-content: center; }
.adwhy .sheet { width: 100%; max-width: 520px; background: var(--paper, #fffaf3); color: var(--ink, #3b1f14); border-radius: 18px 18px 0 0; padding: 18px 20px calc(16px + env(safe-area-inset-bottom)); }
.adwhy h4 { font-size: 17px; font-weight: 800; margin: 0 0 8px; }
.adwhy ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 6px; font-size: 14px; line-height: 1.55; color: #5b4636; }
.adwhy .ok { margin-top: 14px; width: 100%; height: 44px; border: 0; border-radius: 22px; background: var(--red, #9a2a1c); color: #fff; font-size: 15px; font-weight: 700; cursor: pointer; }
.adwhy .ok:disabled { opacity: .6; }
.adwhy .plain { margin: 10px 0 0; text-align: center; color: #8a6a55; font-size: 13px; line-height: 1.5; }
.adwhy .link { display: block; margin: 10px auto 0; border: 0; background: none; color: #8a6a55; font-size: 13px; text-decoration: underline; cursor: pointer; padding: 4px; }
.adwhy .pick { display: flex; gap: 8px; align-items: center; font-size: 14px; color: #4a3428; padding: 7px 0; border-bottom: 1px solid #efe3d4; cursor: pointer; }
.adwhy textarea { width: 100%; margin-top: 10px; border: 1px solid #e2d3c1; border-radius: 10px; padding: 8px 10px; font: inherit; font-size: 14px; resize: vertical; background: #fff; }
.adwhy .err { margin: 8px 0 0; color: #a3261a; font-size: 13px; }
.adwhy .said { margin: 0; font-size: 14px; line-height: 1.6; color: #5b4636; }
@media (min-width: 768px) { .adwhy { align-items: center; } .adwhy .sheet { border-radius: 16px; padding-bottom: 18px; } }
</style>
