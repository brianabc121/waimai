<script setup lang="ts">
// "消息设置" (docs/IM_UX_DESIGN.md §7.5, mockup 08; the offers part from
// docs/CARD_MESSAGE_DESIGN.md §8.3): reminders (allowed or not, what they
// show, a sound on an open page, the home screen), chats (the language
// they are translated into, Enter sends), the stores' offers, and what this
// device keeps. Reminders' contents are the account's; the rest is this
// device's own.
import { onMounted, ref, watch } from 'vue'
import { extend, intlTag, t } from '../../i18n'
import { cardOptIn, messageSettings, setFollowPush, setPromoOn, setPushPreview, setShowOnline, type MessageSettings } from '../../cardSends'
import { setTrTarget } from '../../chat'
import { LANGS } from '../../langs'
import { chatPush, disableChatPush, enableChatPush, setupChatPush } from '../../webpush'
import { home, install, showGuide } from '../../homeApp'
import { enterSends, setEnterSends, setSounds, sounds } from '../../im/prefs'
import { forget, usage } from '../../im/local'
import { forgetOutbox } from '../../im/outbox'
import MePage from './MePage.vue'
import { describe, me } from './me'

extend({
  'mst.h_alerts': ['提醒', 'Alerts'], 'mst.h_chats': ['聊天', 'Chats'], 'mst.h_offers': ['店铺优惠', 'Store offers'], 'mst.h_device': ['本机存储', 'This device'],
  'mst.push': ['开启提醒', 'Alerts'],
  'mst.push_on': ['已开启', 'On'], 'mst.push_off_state': ['未开启', 'Off'],
  'mst.push_denied': ['浏览器不允许通知，要在浏览器设置里打开', 'Blocked by the browser; allow notifications in its settings'],
  'mst.push_none': ['这个浏览器收不到提醒', 'This browser cannot get alerts'],
  'mst.push_ios': ['iPhone 要先添加到主屏幕', 'On iPhone, add it to your Home Screen first'],
  'mst.preview': ['通知显示消息内容', 'Show message text in alerts'],
  'mst.preview_hint': ['关掉后只显示“谁发来 1 条新消息”。短信提醒从不带消息内容。', 'When off, alerts only say who wrote. Text messages never show what was written.'],
  'mst.sound': ['页面里新消息提示音', 'Sound for new messages on the page'],
  'mst.home': ['添加到主屏幕', 'Add to Home Screen'],
  'mst.home_done': ['已从主屏幕打开', 'Opened from the Home Screen'],
  'mst.home_menu': ['用浏览器菜单里的“安装”或“添加到主屏幕”', 'Use “Install” or “Add to Home Screen” in the browser menu'],
  'mst.tr': ['翻译成', 'Translate into'],
  'mst.tr_page': ['跟随页面语言', 'The page’s language'],
  'mst.tr_hint': ['长按店铺或客服用别的语言写的消息，点“翻译”，下面就加一行这种语言的译文。', 'Long-press a message from a store or support in another language and pick “Translate” to see its translation in this one.'],
  'mst.telegram': ['Telegram 机器人', 'Telegram bot'],
  'mst.telegram_hint': ['在这里和 Telegram 用户聊天', 'Chat with people on Telegram from here'],
  'mst.enter': ['回车键发送', 'Enter sends'],
  'mst.enter_hint': ['关掉后回车换行，点发送键才发出', 'When off, Enter starts a new line and the send button sends'],
  // one switch for being seen online and when one read (docs/READ_RECEIPT_DESIGN.md §11, Q3)
  'mst.online': ['显示我的在线状态和已读时间', 'Show when I’m online and when I read messages'],
  'mst.online_hint': ['关掉后，商家、骑手和二手、招聘里聊天的人都看不到你是否在线、多久前在线、几点读的消息（仍会看到“已读”），你也看不到其他顾客的。平台客服仍能看到。', 'When off, stores, riders and people you chat with about second-hand items or jobs can’t see whether or when you were last online or when you read their messages (they still see “Read”), and you can’t see other customers’. Platform support still can.'],
  // the two pushes of following (docs/FOLLOW_DESIGN.md GS65)
  'mst.h_follow': ['关注', 'Following'],
  'mst.star_push': ['特别关注的人发新动态时提醒我', 'Alert me when a starred account posts'],
  'mst.star_push_hint': ['每个账号一天最多提醒 1 次，晚上 10 点到早上 8 点不提醒。关掉后，新动态仍然出现在“关注”里。', 'Once a day an account at most, never between 10 pm and 8 am. When off, new posts still show under “Following”.'],
  'mst.fans_push': ['有新粉丝时提醒我', 'Alert me about new followers'],
  'mst.fans_push_hint': ['一天最多提醒 1 次。不管开没开，新粉丝都会写在“通知”里；想完全不收，到隐私设置里关掉“新粉丝通知”。', 'Once a day at most. On or off, new followers are listed under Notices; to get none at all, turn off “New follower notices” in the privacy settings.'],
  'mst.kept': ['本机存了 {n} 个聊天，约 {size}', '{n} chats kept on this device, about {size}'],
  'mst.kept_none': ['本机没有存聊天记录', 'Nothing kept on this device'],
  'mst.clear': ['清除本机聊天记录', 'Clear chats on this device'],
  'mst.clear_q': ['清除这台设备上存的聊天记录、草稿和没发出去的消息？服务器上的聊天记录不受影响。', 'Clear the chats, drafts and unsent messages kept on this device? Your chats on the server stay.'],
  'mst.cleared': ['已清除', 'Cleared'],
})

const set = ref<MessageSettings | null>(null), error = ref(''), busy = ref(false)
async function load() {
  try { set.value = await messageSettings() } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, id => { if (id) void load() }, { immediate: true })

// redrawn: a switch that could not be saved goes back to what the server
// has. Its checkbox was left where the customer put it ("显示我的在线状态"
// read off while stores still saw them online: review 21f1e0c F01-14); the
// setting did not change, so nothing drew it again.
const redrawn = ref(0)
async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); await load() } catch (e) { error.value = describe(e); redrawn.value++ }
  busy.value = false
}
const toggle = (on: boolean) => run(() => setPromoOn(on))
const preview = (on: boolean) => run(() => setPushPreview(on))
const showOnline = (on: boolean) => run(() => setShowOnline(on))
const followPush = (which: 'fans' | 'star', on: boolean) => run(() => setFollowPush(which, on))
const restore = (brand: number) => run(() => cardOptIn(brand))
const day = (at: string) => new Date(at).toLocaleDateString(intlTag(), { month: 'long', day: 'numeric' })
const on = (e: Event) => (e.target as HTMLInputElement).checked

// alerts on this browser
onMounted(() => { void setupChatPush('customer'); void readUsage() })
const pushSwitch = (want: boolean) => want ? enableChatPush('customer') : disableChatPush('customer')

// translation: '' follows the page's language
const trLang = ref((() => { try { return localStorage.getItem('ix-tr-lang') || '' } catch { return '' } })())
watch(trLang, v => setTrTarget(v))

// what this device keeps
const kept = ref<{ convs: number; bytes: number } | null>(null), cleared = ref(false)
async function readUsage() { kept.value = await usage().catch(() => null) }
const size = (b: number) => b < 1024 * 1024 ? Math.max(1, Math.round(b / 1024)) + ' KB' : (b / 1024 / 1024).toFixed(1) + ' MB'
async function clearDevice() {
  if (!confirm(t('mst.clear_q'))) return
  await forget(); await forgetOutbox()
  cleared.value = true
  await readUsage()
}
</script>

<template>
  <MePage :title="t('mst.title')" back="/messages" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="mst-error">{{ error }}</div>

    <h3 class="mst-h">{{ t('mst.h_alerts') }}</h3>
    <div class="card me-rows">
      <div data-help="ms-push" class="mst-on" data-testid="mst-push">
        <span class="grow">{{ t('mst.push') }}
          <small v-if="chatPush.supported">{{ t(chatPush.denied ? 'mst.push_denied' : chatPush.on ? 'mst.push_on' : 'mst.push_off_state') }}</small>
          <small v-else>{{ t(home.ios && !home.standalone ? 'mst.push_ios' : 'mst.push_none') }}</small></span>
        <input v-if="chatPush.supported" type="checkbox" class="switch" :checked="chatPush.on" :disabled="chatPush.busy || (chatPush.denied && !chatPush.on)"
          data-testid="mst-push-on" @change="pushSwitch(on($event))" />
        <button v-else-if="home.ios && !home.standalone" type="button" class="pill" data-testid="mst-push-how" @click="showGuide">{{ t('hi.how') }}</button>
      </div>
      <label v-if="set" class="mst-on"><span class="grow">{{ t('mst.preview') }}<small>{{ t('mst.preview_hint') }}</small></span>
        <input type="checkbox" :key="'mst-preview' + redrawn" class="switch" :checked="set.push_preview" :disabled="busy" data-testid="mst-preview" @change="preview(on($event))" /></label>
      <label class="mst-on"><span class="grow">{{ t('mst.sound') }}</span>
        <input type="checkbox" class="switch" :checked="sounds" data-testid="mst-sound" @change="setSounds(on($event))" /></label>
      <div data-help="ms-home" class="mst-on" data-testid="mst-home">
        <span class="grow">{{ t('mst.home') }}<small v-if="home.standalone">{{ t('mst.home_done') }}</small>
          <small v-else-if="!home.canInstall && !home.ios">{{ t('mst.home_menu') }}</small></span>
        <button v-if="!home.standalone && home.canInstall" type="button" class="pill" data-testid="mst-install" @click="install">{{ t('hi.install') }}</button>
        <button v-else-if="!home.standalone && home.ios" type="button" class="pill" data-testid="mst-home-how" @click="showGuide">{{ t('hi.how') }}</button>
      </div>
    </div>

    <h3 class="mst-h">{{ t('mst.h_chats') }}</h3>
    <div class="card me-rows">
      <label class="mst-on"><span class="grow">{{ t('mst.tr') }}</span>
        <select v-model="trLang" class="mst-select" data-testid="mst-tr-lang">
          <option value="">{{ t('mst.tr_page') }}</option>
          <option v-for="l in LANGS" :key="l.code" :value="l.code">{{ l.name }}</option>
        </select></label>
      <label class="mst-on"><span class="grow">{{ t('mst.enter') }}<small>{{ t('mst.enter_hint') }}</small></span>
        <input type="checkbox" class="switch" :checked="enterSends" data-testid="mst-enter" @change="setEnterSends(on($event))" /></label>
      <label v-if="set" class="mst-on"><span class="grow">{{ t('mst.online') }}<small>{{ t('mst.online_hint') }}</small></span>
        <input type="checkbox" :key="'mst-online' + redrawn" class="switch" :checked="set.show_online" :disabled="busy" data-testid="mst-online" @change="showOnline(on($event))" /></label>
    </div>
    <p class="note mst-note">{{ t('mst.tr_hint') }}</p>
    <!-- a bot of one's own, for people on Telegram (docs/TELEGRAM_DESIGN.md HT1) -->
    <div class="card me-rows">
      <router-link class="mst-on" to="/me/telegram" data-help="mst-telegram" data-testid="mst-telegram"><span class="grow">{{ t('mst.telegram') }}<small>{{ t('mst.telegram_hint') }}</small></span><span class="muted">›</span></router-link>
    </div>

    <template v-if="set">
      <h3 class="mst-h">{{ t('mst.h_follow') }}</h3>
      <div class="card me-rows" data-help="mst-follow">
        <label class="mst-on"><span class="grow">{{ t('mst.star_push') }}<small>{{ t('mst.star_push_hint') }}</small></span>
          <input :key="'mst-star' + redrawn" type="checkbox" class="switch" :checked="set.star_push" :disabled="busy" data-testid="mst-star-push"
            @change="followPush('star', on($event))" /></label>
        <label class="mst-on"><span class="grow">{{ t('mst.fans_push') }}<small>{{ t('mst.fans_push_hint') }}</small></span>
          <input :key="'mst-fans' + redrawn" type="checkbox" class="switch" :checked="set.fans_push" :disabled="busy" data-testid="mst-fans-push"
            @change="followPush('fans', on($event))" /></label>
      </div>

      <h3 class="mst-h">{{ t('mst.h_offers') }}</h3>
      <div class="card me-rows">
        <label class="mst-on"><span>{{ t('mst.promo_on') }}</span>
          <input :key="'mst-promo' + redrawn" type="checkbox" class="switch" :checked="set.promo_on" :disabled="busy" data-testid="mst-promo-on"
            @change="toggle(on($event))" /></label>
      </div>
      <p class="note mst-note">{{ t('mst.promo_hint') }}</p>

      <h3 class="mst-h">{{ t('mst.optouts') }}</h3>
      <div v-if="!set.optouts.length" class="card empty" data-testid="mst-optouts-none">{{ t('mst.optouts_none') }}</div>
      <div v-else class="card me-rows">
        <div v-for="o in set.optouts" :key="o.brand_id" class="mst-row" data-testid="mst-optout" :data-brand="o.brand_id">
          <span class="me-logo mst-logo">{{ o.store.slice(0, 1) }}</span>
          <span class="grow"><b>{{ o.store }}</b><small>{{ day(o.at) }}</small></span>
          <button type="button" class="pill" :disabled="busy" data-testid="mst-restore" @click="restore(o.brand_id)">{{ t('mst.restore') }}</button>
        </div>
      </div>
    </template>

    <h3 class="mst-h">{{ t('mst.h_device') }}</h3>
    <div class="card me-rows">
      <div class="mst-on" data-testid="mst-kept">
        <span class="grow">{{ kept && kept.convs ? t('mst.kept', { n: kept.convs, size: size(kept.bytes) }) : t('mst.kept_none') }}
          <small v-if="cleared" data-testid="mst-cleared">{{ t('mst.cleared') }}</small></span>
        <button type="button" class="pill" :disabled="!kept || !kept.convs" data-testid="mst-clear" @click="clearDevice">{{ t('mst.clear') }}</button>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.mst-on { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 13px 14px; cursor: pointer; }
.mst-on small { display: block; color: var(--muted); font-size: 12px; margin-top: 2px; line-height: 1.4; }
.mst-note { margin: 0; padding: 0 6px; }
.mst-h { margin: 8px 6px 0; font-size: 14px; font-weight: 600; color: var(--muted); }
.mst-row { display: flex; align-items: center; gap: 10px; cursor: default; }
.mst-row b { display: block; font-size: 14px; font-weight: 600; overflow-wrap: anywhere; }
.mst-row small { display: block; color: var(--muted); font-size: 12px; margin-top: 2px; }
.mst-logo { width: 28px; height: 28px; border-radius: 8px; font-size: 13px; }
.mst-select { flex: none; max-width: 48%; height: 32px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; font: inherit; font-size: 13px; padding: 0 8px; }
.grow { flex: 1; min-width: 0; }
.switch { appearance: none; -webkit-appearance: none; width: 46px; height: 26px; border-radius: 13px; background: #d9d2c8; position: relative; cursor: pointer; flex: none; border: 0; padding: 0; margin: 0; }
.switch::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 20px; height: 20px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; box-shadow: 0 1px 2px rgba(0,0,0,.2); }
.switch:checked { background: var(--brand); } .switch:checked::after { inset-inline-start: 23px; }
.switch:disabled { opacity: .5; cursor: default; }
</style>
