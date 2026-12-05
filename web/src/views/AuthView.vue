<script setup>
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { applyToken, refreshMe, takeLoginRedirect } from '../stores/auth'

const route = useRoute()
const router = useRouter()
const message = ref('正在完成登录')
const failed = ref(false)

onMounted(async () => {
  const token = route.query.token
  const error = route.query.error

  if (typeof token === 'string' && token) {
    message.value = '正在完成登录'
    try {
      await applyToken(token)
      const target = takeLoginRedirect()
      router.replace(target || '/')
      return
    } catch {
      failed.value = true
      message.value = '登录失败，请重试'
    }
  } else if (typeof error === 'string' && error) {
    failed.value = true
    message.value = error
  } else {
    await refreshMe()
    router.replace('/')
    return
  }

  setTimeout(() => router.replace('/'), 1800)
})
</script>

<template>
  <div class="flex min-h-screen flex-col items-center justify-center px-8">
    <span
      v-if="!failed"
      class="h-6 w-6 animate-spin rounded-full border-2 border-slate-200 border-t-brand"
    />
    <p class="mt-4 text-[14px]" :class="failed ? 'text-warn' : 'text-slate-500'">
      {{ message }}
    </p>
  </div>
</template>
