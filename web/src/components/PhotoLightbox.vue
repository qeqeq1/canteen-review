<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps({
  show: { type: Boolean, default: false },
  // [{ url, caption }]
  images: { type: Array, default: () => [] },
  index: { type: Number, default: 0 },
})

const emit = defineEmits(['close', 'update:index'])
const startX = ref(0)
const startY = ref(0)

const current = computed(() => props.images[props.index] || null)
const hasPrev = computed(() => props.index > 0)
const hasNext = computed(() => props.index < props.images.length - 1)

function move(step) {
  const next = props.index + step
  if (next < 0 || next >= props.images.length) return
  emit('update:index', next)
}

function onTouchStart(e) {
  startX.value = e.touches[0].clientX
  startY.value = e.touches[0].clientY
}

function onTouchEnd(e) {
  const dx = e.changedTouches[0].clientX - startX.value
  const dy = e.changedTouches[0].clientY - startY.value
  // 纵向滑动超过横向，判定为下滑关闭
  if (dy > 90 && Math.abs(dy) > Math.abs(dx)) {
    emit('close')
    return
  }
  if (Math.abs(dx) > 55) move(dx > 0 ? -1 : 1)
}

function onKey(e) {
  if (!props.show) return
  if (e.key === 'Escape') emit('close')
  if (e.key === 'ArrowLeft') move(-1)
  if (e.key === 'ArrowRight') move(1)
}

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))

// 打开展示时锁定背景滚动
watch(
  () => props.show,
  (visible) => {
    document.body.style.overflow = visible ? 'hidden' : ''
  }
)
onBeforeUnmount(() => {
  document.body.style.overflow = ''
})
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div
        v-if="show"
        class="fixed inset-0 z-[70] flex flex-col bg-black/95"
        @click="emit('close')"
        @touchstart.passive="onTouchStart"
        @touchend.passive="onTouchEnd"
      >
        <div class="flex items-center justify-between px-4 py-3 safe-top" @click.stop>
          <span class="text-[13px] text-white/60">
            {{ images.length ? index + 1 : 0 }} / {{ images.length }}
          </span>
          <button
            type="button"
            class="rounded-full p-2 text-white/80 active:bg-white/10"
            aria-label="关闭"
            @click="emit('close')"
          >
            <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
            </svg>
          </button>
        </div>

        <div class="flex min-h-0 flex-1 items-center justify-center px-2" @click.stop>
          <img
            v-if="current"
            :key="current.url"
            :src="current.url"
            :alt="current.caption || '图片'"
            class="max-h-full max-w-full object-contain"
          />
        </div>

        <div class="px-5 pb-6 pt-3 safe-bottom" @click.stop>
          <p v-if="current && current.caption" class="text-center text-[13px] text-white/70">
            {{ current.caption }}
          </p>
          <div class="mt-2 flex items-center justify-center gap-4">
            <button
              type="button"
              class="rounded-full border border-white/20 px-4 py-2 text-[13px] text-white/80
                     disabled:opacity-30"
              :disabled="!hasPrev"
              @click="move(-1)"
            >
              上一张
            </button>
            <button
              type="button"
              class="rounded-full border border-white/20 px-4 py-2 text-[13px] text-white/80
                     disabled:opacity-30"
              :disabled="!hasNext"
              @click="move(1)"
            >
              下一张
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
