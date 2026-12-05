<script setup>
import { computed, ref } from 'vue'

const props = defineProps({
  modelValue: { type: Number, default: 0 },
  readonly: { type: Boolean, default: false },
  size: { type: Number, default: 22 },
})

const emit = defineEmits(['update:modelValue'])
const hovered = ref(0)

const active = computed(() => {
  if (props.readonly) return Math.round(props.modelValue || 0)
  return hovered.value || props.modelValue
})

function pick(value) {
  if (props.readonly) return
  emit('update:modelValue', value)
}
</script>

<template>
  <div
    class="inline-flex items-center"
    :role="readonly ? 'img' : 'radiogroup'"
    :aria-label="readonly ? `评分 ${modelValue} 星` : '选择星级'"
    @mouseleave="hovered = 0"
  >
    <button
      v-for="i in 5"
      :key="i"
      type="button"
      :disabled="readonly"
      :aria-label="`${i} 星`"
      class="p-0.5 transition-transform active:scale-90 disabled:active:scale-100"
      @click="pick(i)"
      @mouseenter="!readonly && (hovered = i)"
    >
      <svg
        :width="size"
        :height="size"
        viewBox="0 0 24 24"
        aria-hidden="true"
        class="block"
      >
        <path
          d="M12 2.6l2.9 5.86 6.47.94-4.68 4.56 1.1 6.44L12 17.35l-5.79 3.05 1.1-6.44L2.63 9.4l6.47-.94z"
          :fill="i <= active ? '#E5A93C' : '#E4E7EC'"
        />
      </svg>
    </button>
  </div>
</template>
