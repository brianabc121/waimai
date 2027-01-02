<script setup lang="ts">
// A store's conversation with a customer on Telegram, in the place of one of
// its own (MessagesView.vue, docs/TELEGRAM_DESIGN.md §7, mockup 07): the
// heading, the messages, and on the right who they are and whether they are
// a customer of the store.
import { ref, watch } from 'vue'
import { t } from '../../i18n'
import { teleSub, type TeleView } from '../../telegram'
import DeskIcon from '../chat/DeskIcon.vue'
import CustomerCard from '../chat/CustomerCard.vue'
import TgAbout from './TgAbout.vue'
import TgBadge from './TgBadge.vue'
import TgChat from './TgChat.vue'

const props = defineProps<{ bid: number; base: string; id: number; quick?: { id: number; body: string }[]; fix?: string; marked?: boolean }>()
const emit = defineEmits<{ back: []; changed: []; mark: []; quicks: [] }>()
const v = ref<TeleView | null>(null), pane = ref<InstanceType<typeof TgChat> | null>(null), n = ref(0)
const infoOpen = ref(false), moreOpen = ref(false)
const cc = ref<{ x: number; y: number } | null>(null)
watch(() => props.id, () => { v.value = null; infoOpen.value = moreOpen.value = false; cc.value = null })
function changed() { n.value++; emit('changed') }
function about() { void pane.value?.load(); changed() }
function card() { infoOpen.value = false; pane.value?.card() }
function customer() {
  const r = document.querySelector('[data-testid=tele-linked]')?.getBoundingClientRect()
  cc.value = r ? { x: r.left, y: r.top } : { x: 0, y: 0 }
}
defineExpose({ load: () => pane.value?.load() })
</script>

<template>
  <section class="ms-chat dk-cream" data-testid="tele-desk" :data-id="id">
    <header class="ms-head dk-head">
      <button type="button" class="dk-back" data-testid="tele-desk-back" :aria-label="t('back')" @click="emit('back')"><DeskIcon name="back" :size="22" /></button>
      <template v-if="v">
        <TgBadge :name="v.name" :size="40" />
        <div class="dk-ttl"><b data-testid="tele-desk-name">{{ v.name }}</b><span class="dk-l2"><span>{{ teleSub(v) }}</span></span></div>
      </template>
      <div v-else class="dk-ttl"><b>Telegram</b></div>
      <button type="button" class="dk-ib ms-info-open" :class="{ on: infoOpen }" data-testid="tele-desk-info" :title="t('ch.info_open')" :aria-label="t('ch.info_open')" @click="infoOpen = !infoOpen"><DeskIcon name="user" :size="18" /></button>
      <span class="dk-more">
        <button type="button" class="dk-ib" data-testid="tele-desk-more" :title="t('ch.more')" :aria-label="t('ch.more')" :aria-expanded="moreOpen" @click="moreOpen = !moreOpen"><DeskIcon name="dots" :size="18" /></button>
        <template v-if="moreOpen">
          <div class="dk-menu-mask" @click="moreOpen = false"></div>
          <div class="dk-menu" role="menu">
            <button type="button" role="menuitem" data-testid="tele-desk-mark" @click="moreOpen = false; emit('mark')"><DeskIcon name="chat" :size="15" /> {{ t(marked ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
          </div>
        </template>
      </span>
    </header>
    <TgChat ref="pane" :key="id" :base="base" :id="id" side="store" :draft-key="`telegram:${id}`" :fix="fix" @view="w => { v = w; n++ }" @changed="emit('changed')" @left="emit('back')">
      <template #above>
        <div v-if="quick" class="dk-quick" data-testid="tele-quick">
          <span class="lb"><DeskIcon name="bolt" :size="14" /><span class="dk-word">{{ t('ch.quick') }}</span></span>
          <button v-for="q in quick" :key="q.id" type="button" data-testid="tele-quick-item" @click="pane?.put(q.body)">{{ q.body }}</button>
          <button type="button" class="more" @click="emit('quicks')">{{ t(quick.length ? 'ch.quick_manage' : 'ch.quick_add') }}</button>
        </div>
      </template>
    </TgChat>
  </section>
  <div v-if="infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
  <aside class="ms-info dk-info tele-dinfo" :class="{ open: infoOpen }" data-testid="tele-desk-about">
    <div class="ms-info-top"><h4>{{ t('ch.info_open') }}</h4><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
    <TgAbout v-if="v" :base="base" :id="id" side="store" :given="v" :n="n" @changed="about" @customer="customer" @card="card" />
  </aside>
  <CustomerCard v-if="cc && v?.linked" :bid="bid" :cid="v.linked" from="chat" :name="v.linked_name" :at="cc" @close="cc = null" />
</template>

<style>
.tele-dinfo .tele-about { background: none; padding: 0; min-height: 0; }
.dk-chip.tele { background: #e1f1fa; color: #14618c; }
</style>
