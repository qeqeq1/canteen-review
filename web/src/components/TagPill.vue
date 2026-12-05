<script setup>
import { computed } from 'vue'

const props = defineProps({
  text: { type: String, required: true },
  tone: { type: String, default: 'neutral' },
  size: { type: String, default: 'sm' },
})

const toneClass = computed(() => {
  if (props.tone === 'good') return 'bg-brand-light text-brand-dark'
  if (props.tone === 'warn') return 'bg-warn-light text-warn'
  return 'bg-slate-100 text-slate-500'
})

const sizeClass = computed(() =>
  props.size === 'xs' ? 'px-2 py-0.5 text-[11px]' : 'px-2.5 py-1 text-[12px]'
)
</script>

<template>
  <span
    class="inline-flex items-center whitespace-nowrap rounded-lg font-medium"
    :class="[toneClass, sizeClass]"
  >
    {{ text }}
  </span>
</template>
