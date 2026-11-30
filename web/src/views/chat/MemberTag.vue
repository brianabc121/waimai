<script setup lang="ts">
// The store membership over the store's conversations (docs/STICKER_DESIGN.md
// §7.1): "商家会员 · 到 2027-01-31" or "未开通商家会员", for the owner and the
// managers only; the owner's opens the membership page.
import { computed, onMounted } from 'vue'
import { t } from '../../i18n'
import { currentRole, session } from '../../session'
import { loadMemberBrief, memberBrief, memberDay } from '../../stickers'

const role = computed(() => currentRole()?.role ?? '')
const shown = computed(() => role.value === 'owner' || role.value === 'manager')
onMounted(() => { if (shown.value && session.branchId) void loadMemberBrief(session.branchId) })
const st = computed(() => memberBrief.bid === session.branchId ? memberBrief.state : null)
const text = computed(() => {
  const s = st.value
  if (!s) return ''
  if (!s.active) return t('mbr.label_none')
  return t(s.status === 'trial' ? 'mbr.label_trial' : 'mbr.label_on', { day: memberDay(s.ends_at) })
})
</script>

<template>
  <template v-if="shown && text">
    <router-link v-if="role === 'owner'" to="/merchant/membership" class="mbt" :class="{ on: st?.active, soon: st?.soon }" data-testid="member-tag">{{ text }}</router-link>
    <span v-else class="mbt" :class="{ on: st?.active, soon: st?.soon }" data-testid="member-tag">{{ text }}</span>
  </template>
</template>

<style>
.mbt { font-size: 12px; border-radius: 999px; padding: 1px 9px; background: #f1f1f1; color: #6b7280; text-decoration: none; white-space: nowrap; }
.mbt.on { background: linear-gradient(135deg, #fbe7b4, #f3cf7a); color: #6b3a0a; }
.mbt.soon { box-shadow: inset 0 0 0 1px #e08a00; }
</style>
