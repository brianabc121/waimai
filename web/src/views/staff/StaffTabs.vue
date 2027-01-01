<script setup lang="ts">
// The row of sub-pages under "Staff".
import { computed } from 'vue'
import { t } from '../../i18n'
import { can, isOwner } from '../../session'
import { featureOn } from '../../features'
import '../../perms'
import './strings'
import '../../officeStrings'
// 考勤 and the work reports are 进阶功能 F39, 角色权限 F40
// (docs/MERCHANT_FEATURES_DESIGN.md §4.3): with neither, the list is all
const tabs = computed(() => ({
  attendance: featureOn('attendance') && can('staff.attendance'),
  reports: featureOn('attendance') && can('staff.reports'),
  roles: featureOn('roles') && isOwner(),
}))
const any = computed(() => tabs.value.attendance || tabs.value.reports || tabs.value.roles)
</script>

<template>
  <div class="ox-head st-head no-print">
    <div><h1>{{ t('staff') }}</h1><p class="ox-sub">{{ t('ox.st.sub') }}</p></div>
    <div class="ox-acts"><slot /></div>
  </div>
  <nav v-if="any" class="ox-tabs stafftabs no-print" data-testid="staff-tabs">
    <router-link v-if="can('staff.view')" to="/merchant/staff" exact-active-class="on" data-tab="list">{{ t('sr.tab.list') }}</router-link>
    <router-link v-if="tabs.attendance" to="/merchant/staff/attendance" active-class="on" data-tab="attendance">{{ t('sr.tab.attendance') }}</router-link>
    <router-link v-if="tabs.reports" to="/merchant/staff/kitchen" active-class="on" data-tab="kitchen">{{ t('sr.tab.kitchen') }}</router-link>
    <router-link v-if="tabs.reports" to="/merchant/staff/riders" active-class="on" data-tab="riders">{{ t('sr.tab.riders') }}</router-link>
    <router-link v-if="tabs.roles" to="/merchant/staff/roles" active-class="on" data-tab="roles">{{ t('rp.nav') }}</router-link>
  </nav>
</template>

<style scoped>
.st-head { margin-bottom: 14px; }
.stafftabs { margin-bottom: 16px; }
</style>
