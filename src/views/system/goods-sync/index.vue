<template>
  <GiPageLayout margin>
    <SyncConfigList />
  </GiPageLayout>
</template>

<script setup lang="ts">
import SyncConfigList from '../sync-task/components/SyncConfigList.vue'

defineOptions({ name: 'SystemGoodsSync' })
</script>
