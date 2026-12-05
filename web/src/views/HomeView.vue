<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api/client'
import { metaState, loadMeta } from '../stores/meta'
import CanteenTabs from '../components/CanteenTabs.vue'
import SearchBar from '../components/SearchBar.vue'
import StallCard from '../components/StallCard.vue'
import LuckyBox from '../components/LuckyBox.vue'
import EmptyState from '../components/EmptyState.vue'
import TagPill from '../components/TagPill.vue'
import { formatScore } from '../utils/format'

const campus = ref('')
const canteenId = ref(0)
const keyword = ref('')

const items = ref([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const error = ref('')
const luckyShow = ref(false)

// 选中某个食堂时，在筛选栏下方展示它的整体评分与入口
const currentCanteen = computed(() => {
  if (!canteenId.value) return null
  return metaState.canteens.find((c) => c.id === canteenId.value) || null
})
const sentinel = ref(null)

let observer = null
let debounceTimer = null
let requestSeq = 0

async function fetchPage(reset) {
  const targetPage = reset ? 1 : page.value + 1
  const seq = ++requestSeq

  loading.value = true
  error.value = ''
  try {
    const qs = new URLSearchParams()
    if (canteenId.value) qs.set('canteen_id', String(canteenId.value))
    if (campus.value && !canteenId.value) qs.set('campus', campus.value)
    if (keyword.value.trim()) qs.set('q', keyword.value.trim())
    qs.set('page', String(targetPage))
    qs.set('page_size', '20')

    const data = await api(`/api/stalls?${qs.toString()}`, { auth: false })
    // 快速切换筛选时丢弃过期响应
    if (seq !== requestSeq) return

    if (reset) {
      items.value = data.items || []
      page.value = 1
    } else {
      items.value = items.value.concat(data.items || [])
      page.value = targetPage
    }
    total.value = data.total || 0
  } catch (err) {
    if (seq === requestSeq) error.value = err.message || '加载失败'
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function reload() {
  requestSeq += 1
  items.value = []
  page.value = 1
  fetchPage(true)
}

watch([canteenId, keyword], () => {
  clearTimeout(debounceTimer)
  debounceTimer = setTimeout(reload, 280)
})

watch(campus, () => {
  canteenId.value = 0
})

onMounted(async () => {
  // 每次回到首页都刷新食堂评分，避免评价后显示旧数字
  await loadMeta(true)
  if (!campus.value && metaState.campuses.length > 0) {
    campus.value = metaState.campuses[0]
  }
  await fetchPage(true)
  setupObserver()
})

onBeforeUnmount(() => {
  clearTimeout(debounceTimer)
  if (observer) observer.disconnect()
})

function setupObserver() {
  if (!sentinel.value || typeof IntersectionObserver === 'undefined') return
  observer = new IntersectionObserver(
    (entries) => {
      const hit = entries.some((e) => e.isIntersecting)
      if (!hit) return
      if (loading.value || items.value.length >= total.value) return
      fetchPage(false)
    },
    { rootMargin: '240px' }
  )
  observer.observe(sentinel.value)
}
</script>

<template>
  <div class="min-h-screen pb-28">
    <header class="shell px-4 pt-4 safe-top">
      <h1 class="text-[22px] font-semibold tracking-tight text-slate-800">食堂点评</h1>
      <p class="mt-1 text-[12px] text-slate-400">
        看看同学们今天在吃什么，避开踩雷窗口
      </p>
    </header>

    <div class="shell mt-4 space-y-3 px-4">
      <CanteenTabs
        :campuses="metaState.campuses"
        :canteens="metaState.canteens"
        :campus="campus"
        :canteen-id="canteenId"
        @update:campus="campus = $event"
        @update:canteen-id="canteenId = $event"
      />
      <SearchBar v-model="keyword" />

      <RouterLink
        v-if="currentCanteen"
        :to="`/canteen/${currentCanteen.id}`"
        class="card flex items-center gap-3 px-4 py-3 active:bg-canvas"
      >
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="text-[14px] font-medium text-slate-700">{{ currentCanteen.name }}</span>
            <span class="text-[13px] font-semibold text-star">
              {{ formatScore(currentCanteen.rating_score) }}
            </span>
            <span class="text-[11px] text-slate-400">
              {{ currentCanteen.review_count }} 条环境评价
            </span>
          </div>
          <div v-if="currentCanteen.top_tags.length" class="mt-1.5 flex flex-wrap gap-1.5">
            <TagPill
              v-for="tag in currentCanteen.top_tags"
              :key="tag"
              :text="tag"
              size="xs"
            />
          </div>
        </div>
        <span class="shrink-0 text-[12px] text-brand">食堂评价</span>
      </RouterLink>
    </div>

    <main class="shell mt-4 space-y-3 px-4">
      <div v-if="error" class="card px-4 py-6 text-center text-[13px] text-warn">
        {{ error }}
        <button type="button" class="ml-2 underline" @click="reload">重试</button>
      </div>

      <template v-else>
        <StallCard v-for="stall in items" :key="stall.id" :stall="stall" />

        <div v-if="loading" class="space-y-3">
          <div v-for="n in 3" :key="n" class="card h-[110px] animate-pulse bg-white" />
        </div>

        <EmptyState
          v-if="!loading && items.length === 0"
          title="没有找到窗口"
          desc="换个关键词，或者到别的食堂看看"
        />

        <div v-if="items.length > 0 && items.length >= total" class="py-4 text-center text-[12px] text-slate-300">
          已经到底了
        </div>
      </template>

      <div ref="sentinel" class="h-1" />
    </main>

    <!-- 今日吃什么：浮层入口 -->
    <div class="pointer-events-none fixed inset-x-0 bottom-6 z-30 mx-auto w-full max-w-shell px-4 safe-bottom">
      <button
        type="button"
        class="pointer-events-auto flex w-full items-center justify-center gap-2 rounded-2xl
               bg-slate-800 py-3.5 text-[14px] font-medium text-white shadow-float
               transition-transform active:scale-[0.99]"
        @click="luckyShow = true"
      >
        <svg class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <rect x="3.5" y="3.5" width="17" height="17" rx="4" />
          <circle cx="8.5" cy="8.5" r="1.2" fill="currentColor" stroke="none" />
          <circle cx="15.5" cy="15.5" r="1.2" fill="currentColor" stroke="none" />
          <circle cx="12" cy="12" r="1.2" fill="currentColor" stroke="none" />
        </svg>
        今天吃什么
      </button>
    </div>

    <LuckyBox :show="luckyShow" :canteen-id="canteenId" @close="luckyShow = false" />
  </div>
</template>
