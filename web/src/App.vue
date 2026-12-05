<script setup>
import { onMounted, ref } from 'vue'
import { RouterView } from 'vue-router'
import ToastHost from './components/ToastHost.vue'
import { loadMeta } from './stores/meta'
import { consumeTicket, refreshMe } from './stores/auth'

const booting = ref(true)

onMounted(async () => {
  await handleTicket()
  await loadMeta()
  await refreshMe()
  booting.value = false
})

/**
 * App WebView 免登入口。
 * ticket 拼在查询串上（# 之前），只消费一次，读取后立即从地址栏移除，
 * 避免用户刷新页面或复制链接时重复使用同一张票据。
 */
async function handleTicket() {
  const params = new URLSearchParams(location.search)
  const ticket = params.get('ticket')
  if (!ticket) return

  history.replaceState(null, '', location.pathname + location.hash)
  try {
    await consumeTicket(ticket)
  } catch (err) {
    // 票据过期或已使用时静默失败，用户仍可手动登录
    console.warn('免登未成功:', err.message)
  }
}
</script>

<template>
  <div class="min-h-screen bg-canvas">
    <RouterView v-if="!booting" />
    <div v-else class="flex min-h-screen items-center justify-center">
      <span
        class="h-6 w-6 animate-spin rounded-full border-2 border-slate-200 border-t-brand"
        aria-label="加载中"
      />
    </div>
  </div>
  <ToastHost />
</template>
