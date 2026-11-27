<template>
  <GiPageLayout margin>
    <CronTaskList />
  </GiPageLayout>
</template>

<script setup lang="ts">
import CronTaskList from '../sync-task/components/CronTaskList.vue'

defineOptions({ name: 'SystemCronTask' })
</script>
