<script setup lang="ts">
// The cards under an assistant's message (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
// §5.4): a product with its picture, price and offer, or an offer with where
// and when it applies. The server writes them from what it looked up; the
// model only names which. A tap takes the customer to the store's page with
// the product open, or to its offers page; elsewhere they are only shown.
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { storePath } from '../../site'
import type { AssistCard } from '../../chat'

const props = defineProps<{ cards: AssistCard[]; go?: boolean }>()
const router = useRouter()
function open(c: AssistCard) {
  if (!props.go || !c.slug) return
  const base = storePath(c.slug)
  if (c.go === 'item') void router.push({ path: base, query: { item: String(c.id) } })
  else if (c.go === 'offers') void router.push(base.replace(/\/$/, '') + '/offers')
  else void router.push(base)
}
const action = (c: AssistCard) => t(c.go === 'item' ? 'ast.card.see' : c.go === 'offers' ? 'ast.card.offers' : 'ast.card.order')
</script>

<template>
  <div class="ac-cards" data-testid="chat-cards">
    <component :is="go ? 'button' : 'div'" v-for="c in cards" :key="c.k + c.id" :type="go ? 'button' : undefined" class="ac-card" :class="[c.k, { off: c.off }]"
      data-testid="chat-card" :data-kind="c.k" :data-id="c.id" @click="open(c)">
      <img v-small="90" v-if="c.k === 'item' && c.pic" :src="c.pic" alt="" class="ac-pic" />
      <span v-else class="ac-ic" aria-hidden="true">{{ c.k === 'item' ? '🍽' : c.k === 'svc' ? '📅' : c.k === 'job' ? '💼' : '%' }}</span>
      <span class="ac-body">
        <b>{{ c.k === 'offer' ? c.text : c.name }}</b>
        <small v-if="c.k !== 'offer'"><span class="ac-price">{{ c.price }}</span><em v-if="c.tag" class="ac-tag">{{ c.tag }}</em><em v-if="c.off" class="ac-off">{{ t('ast.card.off') }}</em></small>
        <small v-else>{{ [c.name, c.for ? t('ast.card.for_' + c.for) : '', c.hours].filter(Boolean).join(' · ') }}</small>
      </span>
      <span v-if="go" class="ac-go">{{ action(c) }} ›</span>
    </component>
  </div>
</template>

<style scoped>
.ac-cards { display: grid; gap: 6px; max-width: min(82%, 360px); width: 100%; }
.ac-cards.me { align-self: flex-end; }
.ac-card { display: flex; gap: 10px; align-items: center; border: 1px solid #ead9c3; border-radius: 12px; background: #fff; padding: 8px 10px; font: inherit; text-align: start; color: inherit; width: 100%; }
button.ac-card { cursor: pointer; }
.ac-card.off { opacity: .7; }
.ac-pic { width: 48px; height: 48px; border-radius: 8px; object-fit: cover; flex: none; }
.ac-ic { width: 40px; height: 40px; border-radius: 10px; flex: none; display: grid; place-items: center; background: #fdeec8; color: #8a5a00; font-weight: 700; }
.ac-body { flex: 1; min-width: 0; display: grid; gap: 2px; }
.ac-body b { font-size: 14px; line-height: 1.35; overflow-wrap: anywhere; }
.ac-body small { font-size: 12px; color: var(--muted, #6b7280); display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; }
.ac-price { color: var(--brand-dark, #7a1f16); font-weight: 700; }
.ac-tag { font-style: normal; color: #8a5a00; background: #fdeec8; border-radius: 5px; padding: 0 6px; }
.ac-off { font-style: normal; color: var(--bad, #b42318); }
.ac-go { flex: none; font-size: 12px; color: var(--brand, #a02c20); white-space: nowrap; }
</style>
