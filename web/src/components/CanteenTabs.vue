<script setup>
import { computed } from 'vue'

const props = defineProps({
  campuses: { type: Array, default: () => [] },
  canteens: { type: Array, default: () => [] },
  campus: { type: String, default: '' },
  canteenId: { type: Number, default: 0 },
})

const emit = defineEmits(['update:campus', 'update:canteenId'])

const visibleCanteens = computed(() =>
  props.campus
    ? props.canteens.filter((c) => c.campus === props.campus)
    : props.canteens
)

function pickCampus(name) {
  emit('update:campus', name)
  emit('update:canteenId', 0)
}
</script>

<template>
  <div class="space-y-2">
    <div
      v-if="campuses.length > 1"
      class="no-scrollbar flex gap-2 overflow-x-auto"
    >
      <button
        v-for="name in campuses"
        :key="name"
        type="button"
        class="whitespace-nowrap rounded-full px-3.5 py-1.5 text-[13px] transition-colors"
        :class="
          campus === name
            ? 'bg-brand text-white'
            : 'bg-card text-slate-500 border border-line'
        "
        @click="pickCampus(name)"
      >
        {{ name }}
      </button>
    </div>

    <div class="no-scrollbar flex gap-2 overflow-x-auto">
      <button
        type="button"
        class="whitespace-nowrap rounded-full px-3.5 py-1.5 text-[13px] transition-colors"
        :class="
          canteenId === 0
            ? 'bg-slate-800 text-white'
            : 'bg-card text-slate-500 border border-line'
        "
        @click="emit('update:canteenId', 0)"
      >
        全部食堂
      </button>
      <button
        v-for="c in visibleCanteens"
        :key="c.id"
        type="button"
        class="whitespace-nowrap rounded-full px-3.5 py-1.5 text-[13px] transition-colors"
        :class="
          canteenId === c.id
            ? 'bg-slate-800 text-white'
            : 'bg-card text-slate-500 border border-line'
        "
        @click="emit('update:canteenId', c.id)"
      >
        {{ c.name }}
      </button>
    </div>
  </div>
</template>
