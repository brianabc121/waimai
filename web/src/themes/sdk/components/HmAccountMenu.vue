<script setup lang="ts">
// The customer's menu under a template's account button (login() opens it
// for a customer logged in): who they are, their page, orders and addresses,
// logging out. Who they are is the platform's to show (R9).
import { useRouter } from 'vue-router'
import { customer, prettyPhone } from '../../../customer'
import { t } from '../../../i18n'
import { useShell } from '../shell'

const sh = useShell()
const router = useRouter()
</script>

<template>
  <div v-if="sh.ui.account && customer.verified" class="acct-menu" data-testid="account-menu">
    <div class="small muted">{{ t('sf.logged_in') }}</div>
    <div class="bold">{{ prettyPhone(customer.phone) }}</div>
    <router-link to="/me" class="btn small block" data-testid="my-center">{{ t('me.me') }}</router-link>
    <button class="btn small block" data-testid="my-orders" @click="router.push('/orders')">{{ t('ol.title') }}</button>
    <button class="btn small block" data-testid="my-addresses" @click="sh.ui.addresses = true; sh.ui.account = false">{{ t('ad.mine') }}</button>
    <button class="btn small block" data-testid="logout" @click="sh.logout()">{{ t('sf.logout') }}</button>
  </div>
</template>
