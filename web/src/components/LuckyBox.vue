<script setup>
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api/client'
import { formatPrice, formatScore } from '../utils/format'

const props = defineProps({
  show: { type: Boolean, default: false },
  canteenId: { type: Number, default: 0 },
})

const emit = defineEmits(['close'])
const router = useRouter()

const stall = ref(null)
const loading = ref(false)
const error = ref('')

async function draw() {
  loading.value = true
  error.value = ''
  try {
    const query = props.canteenId ? `?canteen_id=${props.canteenId}` : ''
    const data = await api(`/api/random${query}`, { auth: false })
    stall.value = data.stall
    if (!data.stall) error.value = '这个范围内还没有可推荐窗口'
  } catch (err) {
    error.value = err.message || '抽取失败'
  } finally {
    loading.value = false
  }
}

watch(
  () => props.show,
  (visible) => {
    if (visible) draw()
  }
)

function go() {
  if (!stall.value) return
  const id = stall.value.id
  emit('close')
  router.push(`/stall/${id}`)
}
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div
        v-if="show"
        class="fixed inset-0 z-40 bg-slate-900/35"
        @click="emit('close')"
      />
    </Transition>

    <Transition name="sheet">
      <div
        v-if="show"
        class="fixed inset-x-0 bottom-0 z-40 mx-auto w-full max-w-shell px-4 pb-6 safe-bottom"
      >
        <div class="card p-5 shadow-float">
          <div class="flex items-center justify-between">
            <h3 class="text-[16px] font-semibold text-slate-800">今天吃什么</h3>
            <button
              type="button"
              class="rounded-full p-1.5 text-slate-400 active:bg-canvas"
              aria-label="关闭"
              @click="emit('close')"
            >
              <svg
                class="h-5 w-5"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
              >
                <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
              </svg>
            </button>
          </div>

          <div class="mt-4 min-h-[92px]">
            <div v-if="loading" class="space-y-2 py-4">
              <div class="h-4 w-1/2 animate-pulse rounded bg-slate-100" />
              <div class="h-3 w-1/3 animate-pulse rounded bg-slate-100" />
            </div>

            <div v-else-if="error" class="py-6 text-center text-[13px] text-slate-400">
              {{ error }}
            </div>

            <div v-else-if="stall">
              <div class="text-[12px] text-slate-400">
                {{ stall.canteen_name }} {{ stall.floor }} {{ stall.window_no }}
              </div>
              <div class="mt-1 text-[20px] font-semibold text-slate-800">
                {{ stall.name }}
              </div>
              <div class="mt-2 flex items-center gap-3 text-[13px] text-slate-500">
                <span class="text-star">{{ formatScore(stall.rating_score) }}</span>
                <span>{{ formatPrice(stall.avg_price) }}</span>
              </div>
            </div>
          </div>

          <div class="mt-5 flex gap-3">
            <button type="button" class="btn-ghost flex-1" :disabled="loading" @click="draw">
              换一个
            </button>
            <button
              type="button"
              class="btn-primary flex-1"
              :disabled="loading || !stall"
              @click="go"
            >
              去看看
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
