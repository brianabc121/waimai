<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ApiError, put } from '../../api'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { t } from '../../i18n'
import type { MerchantRow } from './types'

const props = defineProps<{ merchant: MerchantRow }>()
const emit = defineEmits<{ saved: []; close: [] }>()
const f = reactive({ name: props.merchant.name, contact_name: props.merchant.contact_name, contact_phone: props.merchant.contact_phone,
  contact_phone_ext: props.merchant.contact_phone_ext ?? '', note: props.merchant.note })
// the contact's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
const error = ref('')

async function save() {
  error.value = ''
  if (f.contact_phone && phoneBox.value && !phoneBox.value.check()) return
  try { await put(`/admin/merchants/${props.merchant.id}`, f); emit('saved') } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = (e as Error).message
  }
}
</script>

<template>
  <div class="adm-mask" @click="emit('close')"></div>
  <form class="adm-drawer" data-testid="merchant-edit" @submit.prevent="save">
    <div class="dh"><h2>{{ t('edit') }} · {{ merchant.name }}</h2></div>
    <div class="db">
      <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
      <label class="field"><span>{{ t('merchant_name') }}</span><input v-model="f.name" name="name" required /></label>
      <div class="f2">
        <label class="field"><span>{{ t('ad.contact') }}</span><input v-model="f.contact_name" name="contact_name" /></label>
        <div class="pfield"><span>{{ t('ad.contact_phone') }}</span><PhoneInput ref="phoneBox" v-model="f.contact_phone" v-model:ext="f.contact_phone_ext" use="business" country="PH"
          :label="t('ad.contact_phone')" :input-attrs="{ name: 'contact_phone' }" testid="adm-contact-phone" /></div>
      </div>
      <label class="field"><span>{{ t('ad.note_private') }}</span><input v-model="f.note" name="note" /></label>
    </div>
    <div class="df"><button type="button" class="btn" @click="emit('close')">{{ t('cancel') }}</button><button class="btn primary">{{ t('save') }}</button></div>
  </form>
</template>
