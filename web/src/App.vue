<script setup lang="ts">
import { watch } from 'vue'
import { useRoute } from 'vue-router'
import { NConfigProvider, NMessageProvider, NDialogProvider, NNotificationProvider, zhCN, dateZhCN } from 'naive-ui'
import { xcpcNaiveThemeOverrides } from '@/app/theme/naive-theme'

const route = useRoute()

watch(
  () => [route.path, route.query.mode],
  ([p, mode]) => {
    if (String(p).startsWith('/screen') && mode === 'obs') {
      document.body.classList.add('obs-transparent')
    } else {
      document.body.classList.remove('obs-transparent')
    }
  },
  { immediate: true }
)
</script>

<template>
  <NConfigProvider :locale="zhCN" :date-locale="dateZhCN" :theme-overrides="xcpcNaiveThemeOverrides">
    <NNotificationProvider>
      <NMessageProvider>
        <NDialogProvider>
          <RouterView />
        </NDialogProvider>
      </NMessageProvider>
    </NNotificationProvider>
  </NConfigProvider>
</template>
