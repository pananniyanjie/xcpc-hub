<script setup lang="ts">
import { onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppNavbar from '@/shared/components/AppNavbar.vue'
import { initGlobalRuntime } from '@/shared/store'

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

onMounted(() => {
  initGlobalRuntime()
})
</script>

<template>
  <AppNavbar />
  <router-view />
</template>
