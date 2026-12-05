<script setup>
import { computed } from 'vue'
import RatingStars from './RatingStars.vue'
import TagPill from './TagPill.vue'
import { formatPrice, formatScore, floorWindow, statusLabel, tagTone } from '../utils/format'

const props = defineProps({
  stall: { type: Object, required: true },
})

const location = computed(() => floorWindow(props.stall))
const inactive = computed(() => props.stall.status !== 'active')
</script>

<template>
  <RouterLink
    :to="`/stall/${stall.id}`"
    class="card block p-4 transition-colors active:bg-canvas"
  >
    <div class="flex gap-3">
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-slate-400">
          <span class="truncate">{{ stall.canteen_name }}</span>
          <span v-if="location">{{ location }}</span>
          <span
            v-if="inactive"
            class="rounded bg-warn-light px-1.5 py-0.5 text-[11px] text-warn"
          >
            {{ statusLabel(stall.status) }}
          </span>
        </div>

        <h3 class="mt-1 truncate text-[16px] font-semibold text-slate-800">
          {{ stall.name }}
        </h3>

        <div class="mt-2 flex items-center gap-2">
          <RatingStars :model-value="stall.rating_score" readonly :size="14" />
          <span
            class="text-[15px] font-semibold"
            :class="stall.rating_score > 0 ? 'text-star' : 'text-slate-300'"
          >
            {{ formatScore(stall.rating_score) }}
          </span>
          <span class="text-[12px] text-slate-400">
            {{ stall.review_count > 0 ? `${stall.review_count} 条评价` : '还没有评价' }}
          </span>
        </div>

        <div class="mt-2 flex flex-wrap items-center gap-2">
          <span class="text-[13px] font-medium text-slate-600">
            {{ formatPrice(stall.avg_price) }}
          </span>
          <span v-if="stall.avg_price_sample > 0" class="text-[11px] text-slate-300">
            {{ stall.avg_price_sample }} 人上报
          </span>
          <TagPill
            v-for="tag in stall.top_tags"
            :key="tag"
            :text="tag"
            size="xs"
            :tone="tagTone(tag, stall.rating_score)"
          />
        </div>
      </div>

      <div class="h-[74px] w-[74px] shrink-0 overflow-hidden rounded-xl bg-canvas">
        <img
          v-if="stall.cover_image"
          :src="stall.cover_image"
          alt="窗口实拍"
          loading="lazy"
          class="h-full w-full object-cover"
        />
        <div
          v-else
          class="flex h-full w-full items-center justify-center text-[11px] text-slate-300"
        >
          暂无实拍
        </div>
      </div>
    </div>
  </RouterLink>
</template>
