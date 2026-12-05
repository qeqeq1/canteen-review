<script setup>
defineProps({
  title: { type: String, default: '暂无内容' },
  desc: { type: String, default: '' },
})
</script>

<template>
  <div class="flex flex-col items-center justify-center px-6 py-12 text-center">
    <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-canvas">
      <svg
        class="h-6 w-6 text-slate-300"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
      >
        <rect x="3.5" y="5" width="17" height="14" rx="3" />
        <path d="M3.5 10h17M8 5v14" />
      </svg>
    </div>
    <p class="mt-3 text-[14px] font-medium text-slate-600">{{ title }}</p>
    <p v-if="desc" class="mt-1 text-[12px] text-slate-400">{{ desc }}</p>
    <slot />
  </div>
</template>
