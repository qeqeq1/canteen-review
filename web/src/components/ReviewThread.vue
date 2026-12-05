<script setup>
import { computed, ref } from 'vue'
import RatingStars from './RatingStars.vue'
import TagPill from './TagPill.vue'
import { timeAgo } from '../utils/format'

// 旧评价的点赞达到这个数就不再折叠。
// 与后端无耦合，只是展示策略，改这里即可调整门槛。
const LIKE_EXPAND_THRESHOLD = 3

const props = defineProps({
  thread: { type: Object, required: true },
  canLike: { type: Boolean, default: false },
})

const emit = defineEmits(['like', 'open-images'])

const expanded = ref(false)

const current = computed(() => props.thread.items[0])
const history = computed(() => props.thread.items.slice(1))

// 点赞够多的旧评价直接露出，其余默认折叠。
// 露出时保持原有先后顺序，不因为分组而打乱时间。
const folded = computed(() =>
  history.value.filter((it) => it.like_count < LIKE_EXPAND_THRESHOLD)
)
const visible = computed(() =>
  history.value.filter((it) => expanded.value || it.like_count >= LIKE_EXPAND_THRESHOLD)
)

function toggle() {
  expanded.value = !expanded.value
}

function isNumericNickname(name) {
  return /^\d/.test(name || '')
}
</script>

<template>
  <div class="card p-3.5">
    <div class="flex items-center justify-between">
      <div class="flex items-center gap-2">
        <div
          class="flex h-7 w-7 items-center justify-center rounded-full bg-canvas text-xs text-slate-500"
        >
          <svg
            v-if="isNumericNickname(thread.nickname)"
            class="h-3.5 w-3.5 text-slate-400"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
          >
            <circle cx="12" cy="8.5" r="3.8" />
            <path d="M5 19.5c1.6-3.3 4.2-5 7-5s5.4 1.7 7 5" stroke-linecap="round" />
          </svg>
          <template v-else>{{ (thread.nickname || '同学').slice(0, 1) }}</template>
        </div>
        <span class="text-base text-slate-600">{{ thread.nickname }}</span>
        <span
          v-if="thread.is_mine"
          class="rounded bg-brand-light px-1.5 py-0.5 text-2xs text-brand-dark"
        >
          我的
        </span>
      </div>
      <span class="text-xs text-slate-300">{{ timeAgo(current.created_at) }}</span>
    </div>

    <div class="mt-2 flex items-center gap-2">
      <RatingStars :model-value="current.rating" readonly :size="13" />
      <span v-if="thread.items.length > 1" class="text-xs text-slate-400">
        第 {{ current.user_seq }} 次评价
      </span>
      <span v-if="current.dish_name" class="text-xs text-slate-400">
        {{ current.dish_name }}
      </span>
    </div>

    <p v-if="current.content" class="mt-2 text-base leading-relaxed text-slate-700">
      {{ current.content }}
    </p>

    <div v-if="current.tags.length" class="mt-2 flex flex-wrap gap-1.5">
      <TagPill
        v-for="tag in current.tags"
        :key="tag"
        :text="tag"
        size="xs"
        :tone="current.rating >= 4 ? 'good' : 'warn'"
      />
    </div>

    <div
      v-if="current.images.length"
      class="mt-2.5 grid grid-cols-3 gap-1.5"
      :class="current.images.length === 1 ? 'max-w-[45%]' : ''"
    >
      <button
        v-for="(img, i) in current.images"
        :key="i"
        type="button"
        class="relative h-[104px] overflow-hidden rounded-lg bg-canvas"
        @click="emit('open-images', current, i)"
      >
        <img
          :src="img"
          alt="评价图片"
          loading="lazy"
          class="absolute inset-0 h-full w-full object-cover"
        />
      </button>
    </div>

    <!-- 旧评价默认折叠；点赞达到门槛的常驻显示 -->
    <div
      v-for="item in visible"
      :key="item.id"
      class="mt-3 rounded-xl border border-line bg-canvas/60 p-2.5"
    >
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-2">
          <RatingStars :model-value="item.rating" readonly :size="11" />
          <span class="text-xs text-slate-400">第 {{ item.user_seq }} 次评价</span>
          <span
            v-if="item.like_count >= LIKE_EXPAND_THRESHOLD"
            class="rounded bg-brand-light px-1.5 py-0.5 text-2xs text-brand-dark"
          >
            点赞较多
          </span>
        </div>
        <span class="text-xs text-slate-300">{{ timeAgo(item.created_at) }}</span>
      </div>
      <p v-if="item.content" class="mt-1.5 text-base leading-relaxed text-slate-600">
        {{ item.content }}
      </p>
      <div v-if="item.images.length" class="mt-2 grid grid-cols-4 gap-1.5">
        <button
          v-for="(img, i) in item.images"
          :key="i"
          type="button"
          class="relative h-[56px] overflow-hidden rounded-md bg-canvas"
          @click="emit('open-images', item, i)"
        >
          <img :src="img" alt="评价图片" loading="lazy" class="absolute inset-0 h-full w-full object-cover" />
        </button>
      </div>

      <!-- 历史评价也要能点赞，否则「点赞够多就展开」没有入口 -->
      <div class="mt-2 flex justify-end">
        <button
          type="button"
          class="flex items-center gap-1 rounded-lg px-1.5 py-0.5 text-2xs transition-colors"
          :class="item.liked_by_me ? 'text-brand' : 'text-slate-400'"
          :disabled="item.is_mine"
          @click="emit('like', item)"
        >
          <svg class="h-3 w-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
            <path
              d="M7 20V10l4.5-6a2 2 0 013.4 1.9L14 9h4.3a2 2 0 011.9 2.6l-2.2 7A2 2 0 0116.1 20H7z"
              stroke-linejoin="round"
            />
            <path d="M7 10H4v10h3" stroke-linejoin="round" />
          </svg>
          {{ item.like_count > 0 ? item.like_count : '有用' }}
        </button>
      </div>
    </div>

    <div class="mt-2.5 flex items-center justify-between">
      <button
        v-if="folded.length"
        type="button"
        class="rounded-lg px-1 py-1 text-xs text-slate-400 active:bg-canvas"
        @click="toggle"
      >
        {{ expanded ? '收起先前记录' : `展开 ${folded.length} 条先前记录` }}
      </button>
      <span v-else />

      <button
        type="button"
        class="flex items-center gap-1 rounded-lg px-2 py-1 text-xs transition-colors"
        :class="current.liked_by_me ? 'text-brand' : 'text-slate-400'"
        :disabled="current.is_mine"
        @click="emit('like', current)"
      >
        <svg class="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <path
            d="M7 20V10l4.5-6a2 2 0 013.4 1.9L14 9h4.3a2 2 0 011.9 2.6l-2.2 7A2 2 0 0116.1 20H7z"
            stroke-linejoin="round"
          />
          <path d="M7 10H4v10h3" stroke-linejoin="round" />
        </svg>
        {{ current.like_count > 0 ? current.like_count : '有用' }}
      </button>
    </div>
  </div>
</template>
