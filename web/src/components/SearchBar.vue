<script setup>
defineProps({
  modelValue: { type: String, default: '' },
  placeholder: { type: String, default: '搜索窗口或菜品' },
})

defineEmits(['update:modelValue'])
</script>

<template>
  <div class="relative">
    <svg
      class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2"
      aria-hidden="true"
    >
      <circle cx="11" cy="11" r="7" />
      <path d="M20 20l-3.5-3.5" stroke-linecap="round" />
    </svg>
    <input
      :value="modelValue"
      type="search"
      :placeholder="placeholder"
      class="w-full rounded-2xl border border-line bg-card py-3 pl-10 pr-4 text-[14px]
             text-slate-700 placeholder:text-slate-400 outline-none
             focus:border-brand/50"
      @input="$emit('update:modelValue', $event.target.value)"
    />
  </div>
</template>
