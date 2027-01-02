<script setup lang="ts">
// "我的 → 隐私设置" (docs/FEED_PLAZA_DESIGN.md §9.2, 效果图 05): who sees the
// customer's page, whether it shows their city and the stores they ordered
// from; whether search engines may show what they write (docs/SEO_DESIGN.md
// §8.5); whether their hot posts are read in cities further away
// (docs/PLAZA_HEAT_DESIGN.md §8); whether the notes they write are kept to tap again (常用备注,
// docs/NOTE_MEMORY_DESIGN.md §7, Q10); the block list, the community record
// and rules, closing the account. 关注 (docs/FOLLOW_DESIGN.md GS66): whether
// others may follow them, open their lists of following and followers,
// have them suggested, and whether new followers are told to them.
import { computed, onMounted, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { myBlocks, myPrivacy, plazaError, savePrivacy, type Privacy } from '../../plaza'
import { loadCustomer } from '../../customer'
import { customerMemory, loadCustomerMemory, setRememberNotes } from '../../customerMemory'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import '../profile/pfStrings'
import '../../dm' // 谁能主动私聊我
import '../../follows' // 关注
import '../../ops' // 平台运营号
import '../../recoMine' // 推荐设置
import { myLevel, setLevelShown } from '../../level/level'

const p = reactive<Privacy>({ visibility: 'all', show_city: true, show_stores: false, search: true, shops_see: true, dm_who: 'mates', strangers_tell: true, far: true })
const blocked = ref<number | null>(null)
const ready = ref(false), error = ref(''), saved = ref(false)
// got: the settings were read. Until they are, their switches are not
// shown: drawn from the defaults above, one tap saved all five of them over
// what the customer had chosen (a page for all to see, shops reading their
// posts: review 21f1e0c F01-4). last is what the server has, to go back to
// when a change could not be saved.
const got = ref(false), reading = ref(false)
let last: Privacy | null = null
async function read() {
  reading.value = true; error.value = ''
  try {
    last = await myPrivacy()
    Object.assign(p, last)
    got.value = true
  } catch (e) { error.value = plazaError(e) }
  reading.value = false
}
onMounted(async () => {
  // the rest is each its own, on its way beside the settings: one that is
  // slow or fails hides no setting (review d70f746 F17-13)
  void myBlocks().then(bl => { blocked.value = bl.people.length + bl.brands.length }).catch(e => { others.value = plazaError(e) })
  void loadCustomer().then(on => on ? loadCustomerMemory(true) : null).catch(() => null)
  void myLevel(true).then(lv => { if (lv.on) levelShown.value = lv.shown }).catch(() => null)
  await read()
  ready.value = true
})
// why the block list could not be read
const others = ref('')
const keepNotes = computed(() => customerMemory.value?.remember !== false)
// "别人能看到我的等级" (docs/USER_LEVEL_DESIGN.md §9.5, DJ38): there once the
// platform shows levels to customers. null: not there, or not read.
const levelShown = ref<boolean | null>(null)
async function saveLevel(e: Event) {
  const box = e.target as HTMLInputElement
  error.value = ''
  try {
    levelShown.value = (await setLevelShown(box.checked)).shown
    saved.value = true
    clearTimeout(timer); timer = window.setTimeout(() => { saved.value = false }, 1600)
  } catch (err) { box.checked = !!levelShown.value; error.value = plazaError(err) }
}
async function saveNotes(e: Event) {
  const box = e.target as HTMLInputElement
  error.value = ''
  if (!(await setRememberNotes(box.checked))) { box.checked = keepNotes.value; error.value = t('nm.c.save_failed'); return }
  saved.value = true
  clearTimeout(timer); timer = window.setTimeout(() => { saved.value = false }, 1600)
}
let timer = 0
// One save at a time: each tap sends all the settings, so two taps close
// together could land out of order and the earlier turn back what the later
// one set (two switches tapped one after the other, the second undone:
// follow.cjs on PR #822). A tap while one is on its way waits for it and
// sends the settings as they are then; what the server answers is put back
// on the page only when no other tap waits behind it.
let saving: Promise<void> = Promise.resolve(), waiting = 0
function save() {
  if (!got.value) return
  waiting++
  saving = saving.then(saveNow)
}
async function saveNow() {
  error.value = ''
  try {
    last = await savePrivacy({ ...p })
    if (waiting === 1) Object.assign(p, last)
    saved.value = true
    clearTimeout(timer); timer = window.setTimeout(() => { saved.value = false }, 1600)
  } catch (e) {
    error.value = plazaError(e)
    if (last && waiting === 1) Object.assign(p, last)
  } finally {
    waiting--
  }
}
const tiers = ['all', 'month', 'self'] as const
const callers = ['mates', 'contacts', 'none'] as const
</script>

<template>
  <MePage :title="t('me.privacy')" layout="narrow">
    <MeIntro :title="t('mi.privacy')" :sub="t('mi.privacy_sub')" icon="M6 11h12v9.5H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3M12 14.5v2.5" />
    <div v-if="error || others" class="banner bad" data-testid="privacy-error">{{ error || others }}</div>
    <template v-if="ready">
      <div v-if="!got" class="card" data-testid="privacy-unread">
        <p class="note">{{ t('pz.privacy_unread') }}</p>
        <button type="button" class="btn" :disabled="reading" data-testid="privacy-retry" @click="read">{{ t('retry') }}</button>
      </div>
      <div v-if="got" class="card">
        <h2>{{ t('pz.who_sees') }}</h2>
        <label v-for="v in tiers" :key="v" class="tier" :data-v="v">
          <input v-model="p.visibility" type="radio" :value="v" @change="save" />
          <span><b>{{ t('pz.v.' + v) }}</b><small>{{ t('pz.v.' + v + '_sub') }}<template v-if="v === 'self'"> · {{ t('fo.pv.self_note') }}</template></small></span>
        </label>
      </div>
      <!-- 关注 (docs/FOLLOW_DESIGN.md GS66) -->
      <div v-if="got && p.follow_ok !== undefined" class="card me-rows" data-testid="privacy-follow">
        <h2 class="rows-h">{{ t('fo.pv.h') }}</h2>
        <label class="sw"><span>{{ t('fo.pv.follow_ok') }}<small>{{ t('fo.pv.follow_ok_s') }}</small></span><input v-model="p.follow_ok" type="checkbox" role="switch" data-testid="privacy-follow-ok" @change="save" /></label>
        <label class="sw"><span>{{ t('fo.pv.lists') }}<small>{{ t('fo.pv.lists_s') }}</small></span><input v-model="p.lists_public" type="checkbox" role="switch" data-testid="privacy-lists" @change="save" /></label>
        <label class="sw"><span>{{ t('fo.pv.suggest') }}<small>{{ t('fo.pv.suggest_s') }}</small></span><input v-model="p.suggest_ok" type="checkbox" role="switch" data-testid="privacy-suggest" @change="save" /></label>
        <label class="sw"><span>{{ t('fo.pv.notify') }}<small>{{ t('fo.pv.notify_s') }}</small></span><input v-model="p.fans_notify" type="checkbox" role="switch" data-testid="privacy-fans-notify" @change="save" /></label>
        <label v-if="p.tell_posted !== undefined" class="sw"><span>{{ t('fo.pv.tell') }}<small>{{ t('fo.pv.tell_s') }}</small></span><input v-model="p.tell_posted" type="checkbox" role="switch" data-testid="privacy-tell-posted" @change="save" /></label>
      </div>
      <!-- 平台运营号 (docs/OPS_API_DESIGN.md YY18) -->
      <div v-if="got && p.ops_ok !== undefined" class="card me-rows" data-testid="privacy-ops">
        <label class="sw"><span>{{ t('ops.pv.ok') }}<small>{{ t('ops.pv.ok_s') }}</small></span><input v-model="p.ops_ok" type="checkbox" role="switch" data-testid="privacy-ops-ok" @change="save" /></label>
        <router-link to="/about/ops-accounts" data-testid="privacy-ops-about">{{ t('ops.about_link') }}<span class="v">›</span></router-link>
      </div>
      <div v-if="levelShown !== null" class="card me-rows">
        <label class="sw"><span>{{ t('lv.shown') }}<small>{{ t('lv.shown_sub') }}</small></span><input :checked="levelShown" type="checkbox" role="switch" data-testid="privacy-level" @change="saveLevel" /></label>
      </div>
      <div v-if="got" class="card me-rows">
        <label class="sw"><span>{{ t('pz.show_city') }}</span><input data-help="pv-city" v-model="p.show_city" type="checkbox" role="switch" data-testid="privacy-city" @change="save" /></label>
        <label class="sw"><span>{{ t('pz.show_stores') }}<small>{{ t('pz.show_stores_sub') }}</small></span><input v-model="p.show_stores" type="checkbox" role="switch" data-testid="privacy-stores" @change="save" /></label>
        <!-- docs/PROFILE_MOMENTS_DESIGN.md §6.3, §8.4 -->
        <label class="sw"><span>{{ t('pf.shops_see') }}<small>{{ t('pf.shops_see_sub') }}</small></span><input v-model="p.shops_see" type="checkbox" role="switch" data-testid="privacy-shops" @change="save" /></label>
      </div>
      <!-- 私聊 (docs/USER_GROUP_DESIGN.md §21, docs/CONTACTS_DESIGN.md §7, mockup 07) -->
      <div v-if="got" class="card" data-testid="privacy-dm" data-help="pv-dm">
        <h2>{{ t('dm.set') }}</h2>
        <label v-for="v in callers" :key="v" class="tier">
          <input v-model="p.dm_who" type="radio" :value="v" :data-testid="'privacy-dm-' + v" @change="save" />
          <span><b>{{ t('dm.set.' + v) }}</b><small>{{ t('dm.set.' + v + '_s') }}</small></span>
        </label>
        <label v-if="p.dm_who === 'mates'" class="sw tell"><span>{{ t('dm.set.tell') }}<small>{{ t('dm.set.tell_s') }}</small></span><input v-model="p.strangers_tell" type="checkbox" role="switch" data-testid="privacy-strangers-tell" @change="save" /></label>
      </div>
      <div v-if="got" class="card me-rows">
        <label class="sw"><span>{{ t('pz.far_ok') }}<small>{{ t('pz.far_ok_sub') }}</small></span><input v-model="p.far" type="checkbox" role="switch" data-testid="privacy-far" @change="save" /></label>
      </div>
      <div v-if="got" class="card me-rows">
        <label class="sw"><span>{{ t('pz.search_ok') }}<small>{{ t('pz.search_ok_sub') }}</small></span><input v-model="p.search" type="checkbox" role="switch" data-testid="privacy-search" @change="save" /></label>
      </div>
      <div v-if="customerMemory" class="card me-rows">
        <label class="sw"><span>{{ t('nm.c.keep') }}<small>{{ t('nm.c.keep_sub') }}</small></span><input :checked="keepNotes" type="checkbox" role="switch" data-testid="privacy-notes" @change="saveNotes" /></label>
      </div>
      <!-- 推荐设置 (docs/PLAZA_RECO_DESIGN.md RC69) -->
      <div class="card me-rows">
        <router-link to="/me/reco" data-testid="privacy-reco" data-help="pv-reco"><span>{{ t('rcm.set') }}<small>{{ t('rcm.set_sub') }}</small></span><span class="v">›</span></router-link>
      </div>
      <div class="card me-rows">
        <router-link to="/me/blocks" data-testid="privacy-blocks">{{ t('pz.blocklist') }}<span class="v">{{ blocked == null ? '' : t('pz.people_n', { n: blocked }) }} ›</span></router-link>
        <router-link to="/me/community">{{ t('pz.my_record') }}<span class="v">›</span></router-link>
        <router-link to="/me/rules">{{ t('pz.rules') }}<span class="v">›</span></router-link>
        <router-link to="/me/close" class="red" data-testid="privacy-close">{{ t('pz.close') }}<span class="v">›</span></router-link>
      </div>
      <p class="note">🛡 {{ t('pz.privacy_note') }}</p>
    </template>
    <div v-if="saved" class="me-toast" role="status" data-testid="privacy-saved">{{ t('pz.saved') }}</div>
  </MePage>
</template>

<style scoped>
.tier { display: flex; align-items: flex-start; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); cursor: pointer; }
.tier:last-child { border-bottom: 0; }
.tell { display: flex; align-items: center; gap: 10px; padding: 10px 0 2px; cursor: pointer; }
.tier input { margin-top: 3px; accent-color: var(--red); }
.tier span { display: grid; gap: 2px; }
.tier small, .sw small, .me-rows a small { color: var(--muted); font-size: 12px; display: block; }
.sw { justify-content: space-between; }
.rows-h { display: block; min-height: 0; padding: 12px 0 2px; border-bottom: 0; cursor: default; }
.sw input { appearance: none; -webkit-appearance: none; width: 46px; height: 28px; border-radius: 14px; background: #e3d6c4; position: relative; cursor: pointer; flex: none; border: 0; transition: background .2s; }
.sw input::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 22px; height: 22px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: inset-inline-start .2s; }
.sw input:checked { background: var(--red); }
.sw input:checked::after { inset-inline-start: 21px; }
.red { color: var(--red) !important; }
</style>
