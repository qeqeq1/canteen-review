<script setup>
import { computed } from 'vue'

const props = defineProps({
  // 索引 1 到 5 对应各星级条数
  distribution: { type: Array, default: () => [0, 0, 0, 0, 0, 0] },
})

const total = computed(() =>
  props.distribution.slice(1, 6).reduce((sum, n) => sum + (n || 0), 0)
)

const rows = computed(() =>
  [5, 4, 3, 2, 1].map((star) => {
    const count = props.distribution[star] || 0
    return {
      star,
      count,
      percent: total.value ? Math.round((count / total.value) * 100) : 0,
    }
  })
)
</script>

<template>
  <div v-if="total > 0" class="space-y-1.5">
    <div v-for="row in rows" :key="row.star" class="flex items-center gap-2">
      <span class="w-6 shrink-0 text-[11px] text-slate-400">{{ row.star }} 星</span>
      <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-canvas">
        <div
          class="h-full rounded-full bg-star transition-all"
          :style="{ width: row.percent + '%' }"
        />
      </div>
      <span class="w-8 shrink-0 text-right text-[11px] text-slate-400">{{ row.count }}</span>
    </div>
  </div>
</template>
