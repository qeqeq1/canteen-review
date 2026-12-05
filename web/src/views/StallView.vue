<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api/client'
import { authState, goLogin } from '../stores/auth'
import { metaState } from '../stores/meta'
import RatingStars from '../components/RatingStars.vue'
import TagPill from '../components/TagPill.vue'
import EmptyState from '../components/EmptyState.vue'
import ReviewSheet from '../components/ReviewSheet.vue'
import CorrectionSheet from '../components/CorrectionSheet.vue'
import AddDishSheet from '../components/AddDishSheet.vue'
import PhotoGallery from '../components/PhotoGallery.vue'
import PhotoLightbox from '../components/PhotoLightbox.vue'
import RatingChart from '../components/RatingChart.vue'
import { showToast } from '../utils/toast'
import {
  floorWindow,
  tagTone,
  formatPrice,
  formatScore,
  needsStatusBanner,
  statusLabel,
  timeAgo,
} from '../utils/format'

const props = defineProps({
  id: { type: String, required: true },
})

const router = useRouter()

const stallId = computed(() => Number(props.id))

const stall = ref(null)
const dishes = ref([])
const myReview = ref(null)
const myVotes = ref({})
const loading = ref(true)
const notFound = ref(false)
const error = ref('')

const reviews = ref([])
const reviewTotal = ref(0)
const reviewPage = ref(1)
const filter = ref('latest')
const loadingReviews = ref(false)

const sheetOpen = ref(false)
const correctionOpen = ref(false)
const dishSheetOpen = ref(false)
const addDishOpen = ref(false)
const dishTarget = ref(null)
const dishExisting = ref(null)
const distribution = ref([0, 0, 0, 0, 0, 0])
const imageViewer = ref({ show: false, index: 0, list: [] })

const filters = [
  { key: 'latest', label: '最新' },
  { key: 'best', label: '最高分' },
  { key: 'worst', label: '避雷' },
  { key: 'with_image', label: '有图' },
]

const locationText = computed(() => (stall.value ? floorWindow(stall.value) : ''))
const banner = computed(() => (stall.value ? needsStatusBanner(stall.value) : false))
// 红黑榜优先按星级排序，没有星级评价时才退回推荐票数。
// 只看票数会出现「20 条 1 星评价但没人投票」的菜留在推荐榜。
const recommendDishes = computed(() =>
  [...dishes.value]
    .filter((d) => (d.review_count > 0 ? d.rating_score >= 3.8 : d.recommend_count >= 2))
    .sort((a, b) => {
      if (a.review_count > 0 && b.review_count > 0) return b.rating_score - a.rating_score
      if (a.review_count > 0) return -1
      if (b.review_count > 0) return 1
      return b.recommend_count - a.recommend_count
    })
    .slice(0, 8)
)
const avoidDishes = computed(() =>
  [...dishes.value]
    .filter((d) => (d.review_count > 0 ? d.rating_score <= 2.5 : d.avoid_count >= 2))
    .sort((a, b) => {
      if (a.review_count > 0 && b.review_count > 0) return a.rating_score - b.rating_score
      if (a.review_count > 0) return -1
      if (b.review_count > 0) return 1
      return b.avoid_count - a.avoid_count
    })
    .slice(0, 8)
)

async function loadDetail() {
  loading.value = true
  error.value = ''
  try {
    const data = await api(`/api/stalls/${stallId.value}`)
    stall.value = data.stall
    dishes.value = data.dishes || []
    myReview.value = data.my_review || null
    myVotes.value = data.my_votes || {}
    distribution.value = data.distribution || [0, 0, 0, 0, 0, 0]
    notFound.value = false
  } catch (err) {
    if (err.status === 404) notFound.value = true
    else error.value = err.message || '加载失败'
  } finally {
    loading.value = false
  }
}

async function loadReviews(reset) {
  const target = reset ? 1 : reviewPage.value + 1
  loadingReviews.value = true
  try {
    const qs = new URLSearchParams()
    qs.set('filter', filter.value)
    qs.set('page', String(target))
    qs.set('page_size', '10')
    const data = await api(`/api/stalls/${stallId.value}/reviews?${qs.toString()}`)
    if (reset) {
      reviews.value = data.items || []
      reviewPage.value = 1
    } else {
      reviews.value = reviews.value.concat(data.items || [])
      reviewPage.value = target
    }
    reviewTotal.value = data.total || 0
  } catch (err) {
    showToast(err.message || '评价加载失败')
  } finally {
    loadingReviews.value = false
  }
}

function chooseFilter(key) {
  if (filter.value === key) return
  filter.value = key
  loadReviews(true)
}

async function voteDish(dish, direction) {
  if (!authState.loggedIn) {
    goLogin(`/stall/${stallId.value}`)
    return
  }
  try {
    await api(`/api/dishes/${dish.id}/vote`, {
      method: 'POST',
      body: { vote: direction },
    })
    const data = await api(`/api/stalls/${stallId.value}`)
    dishes.value = data.dishes || []
    myVotes.value = data.my_votes || {}
  } catch (err) {
    showToast(err.message || '操作失败')
  }
}

function openReview() {
  if (!authState.loggedIn) {
    goLogin(`/stall/${stallId.value}`)
    return
  }
  sheetOpen.value = true
}

function openDishReview(dish) {
  if (!authState.loggedIn) {
    goLogin(`/stall/${stallId.value}`)
    return
  }
  dishTarget.value = dish
  dishExisting.value = null
  dishSheetOpen.value = true
  // 已经评价过就预填，否则用户会以为没评过，重复提交覆盖旧内容
  api(`/api/dishes/${dish.id}/my-review`)
    .then((data) => {
      if (dishTarget.value && dishTarget.value.id === dish.id) {
        dishExisting.value = data.review || null
      }
    })
    .catch(() => {})
}

function onDishSubmitted(data) {
  dishSheetOpen.value = false
  showToast(data.pending ? '已提交，审核通过后展示' : '已评价这道菜')
  loadDetail()
}

function onDishAdded() {
  addDishOpen.value = false
  showToast('已添加，可以给它打分了')
  loadDetail()
}

function onReviewSubmitted(data) {
  sheetOpen.value = false
  showToast(data.pending ? '已提交，审核通过后展示' : '评价已发布')
  loadDetail()
  loadReviews(true)
}

function openReviewImages(review, index) {
  imageViewer.value = {
    show: true,
    index,
    list: (review.images || []).map((url) => ({
      url,
      caption: `${review.nickname} 的评价`,
    })),
  }
}

function dishVoteOf(dish) {
  return myVotes.value[String(dish.id)] || ''
}

watch(
  () => props.id,
  () => {
    reviews.value = []
    loadDetail()
    loadReviews(true)
  }
)

onMounted(() => {
  loadDetail()
  loadReviews(true)
})
</script>

<template>
  <div class="min-h-screen pb-32">
    <!-- 顶部导航 -->
    <div class="shell sticky top-0 z-20 bg-canvas/90 px-4 py-3 backdrop-blur safe-top">
      <div class="flex items-center justify-between">
        <button
          type="button"
          class="-ml-1.5 rounded-full p-1.5 text-slate-600 active:bg-slate-100"
          aria-label="返回"
          @click="router.back()"
        >
          <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M15 5l-7 7 7 7" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <h1 class="text-[15px] font-medium text-slate-700">
          {{ stall ? stall.name : '窗口详情' }}
        </h1>
        <button
          type="button"
          class="-mr-1.5 rounded-full px-2 py-1.5 text-[12px] text-slate-500 active:bg-slate-100"
          @click="correctionOpen = true"
        >
          报错
        </button>
      </div>
    </div>

    <div v-if="loading && !stall" class="shell space-y-3 px-4 pt-2">
      <div class="card h-[120px] animate-pulse" />
      <div class="card h-[80px] animate-pulse" />
    </div>

    <div v-else-if="notFound" class="shell px-4 pt-10">
      <EmptyState title="窗口不存在" desc="可能已被撤档，返回首页看看别的">
        <button type="button" class="btn-primary mt-4" @click="router.replace('/')">返回首页</button>
      </EmptyState>
    </div>

    <div v-else-if="error" class="shell px-4 pt-10">
      <EmptyState title="加载失败" :desc="error">
        <button type="button" class="btn-primary mt-4" @click="loadDetail">重试</button>
      </EmptyState>
    </div>

    <template v-else-if="stall">
      <!-- 状态横幅 -->
      <div v-if="banner" class="shell px-4 pt-1">
        <div class="flex items-start gap-2 rounded-xl bg-warn-light px-3.5 py-2.5">
          <svg
            class="mt-0.5 h-4 w-4 shrink-0 text-warn"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
          >
            <circle cx="12" cy="12" r="8.5" />
            <path d="M12 8v5M12 16.2v.2" stroke-linecap="round" />
          </svg>
          <div class="text-[12px] leading-snug text-warn">
            <span class="font-medium">{{ statusLabel(stall.status) }}</span>
            <span v-if="stall.status_note" class="ml-1">{{ stall.status_note }}</span>
          </div>
        </div>
      </div>

      <!-- 基本信息 -->
      <section class="shell px-4 pt-2">
        <div class="card p-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-slate-400">
                <RouterLink
                  :to="`/canteen/${stall.canteen_id}`"
                  class="underline decoration-line underline-offset-2"
                >
                  {{ stall.canteen_name }}
                </RouterLink>
                <span v-if="locationText">{{ locationText }}</span>
              </div>
              <h2 class="mt-1 text-[20px] font-semibold text-slate-800">
                {{ stall.name }}
              </h2>
            </div>
            <div class="shrink-0 text-right">
              <div
                class="text-[26px] font-semibold leading-none"
                :class="stall.rating_score > 0 ? 'text-star' : 'text-slate-300'"
              >
                {{ formatScore(stall.rating_score) }}
              </div>
              <div class="mt-1 text-[11px] text-slate-400">
                {{ stall.review_count }} 条评价
              </div>
            </div>
          </div>

          <div class="mt-3 flex items-center gap-2">
            <RatingStars :model-value="stall.rating_score" readonly :size="15" />
            <span class="text-[13px] text-slate-500">{{ formatPrice(stall.avg_price) }}</span>
            <span v-if="stall.avg_price_sample > 0" class="text-[11px] text-slate-300">
              {{ stall.avg_price_sample }} 人上报
            </span>
          </div>

          <div v-if="stall.top_tags.length" class="mt-3 flex flex-wrap gap-2">
            <TagPill
              v-for="tag in stall.top_tags"
              :key="tag"
              :text="tag"
              :tone="tagTone(tag, stall.rating_score)"
            />
          </div>

          <div v-if="stall.review_count > 0" class="mt-4 border-t border-line pt-3">
            <RatingChart :distribution="distribution" />
          </div>
        </div>
      </section>

      <!-- 现场相册 -->
      <section class="mt-4">
        <PhotoGallery target-type="stall" :target-id="stall.id" compact title="现场" />
      </section>

      <!-- 菜品红黑榜 -->
      <section class="mt-4">
        <div class="shell flex items-center justify-between px-4">
          <h3 class="text-[14px] font-medium text-slate-700">菜品红黑榜</h3>
          <span class="text-[11px] text-slate-400">一人一菜一票</span>
        </div>

        <div
          v-if="!recommendDishes.length && !avoidDishes.length"
          class="shell mt-2 px-4"
        >
          <div class="card px-4 py-3 text-[12px] leading-snug text-slate-400">
            <template v-if="dishes.length === 0">
              还没有菜品记录，加一道就能给它打分。
            </template>
            <template v-else>
              菜品还没有人投票，做第一个下判断的人。
            </template>
            <button
              type="button"
              class="mt-2 rounded-lg bg-canvas px-3 py-1.5 text-[12px] text-slate-500"
              @click="addDishOpen = true"
            >
              补充一道菜
            </button>
          </div>
        </div>

        <div v-if="recommendDishes.length" class="mt-2">
          <div class="shell px-4 text-[11px] text-brand-dark">推荐</div>
          <div class="no-scrollbar mt-1.5 flex gap-2.5 overflow-x-auto px-4 pb-1">
            <div
              v-for="dish in recommendDishes"
              :key="dish.id"
              class="card w-[168px] shrink-0 p-3"
            >
              <div class="mb-2 flex h-[82px] w-full items-center justify-center overflow-hidden rounded-lg bg-canvas">
                <img
                  v-if="dish.image_url"
                  :src="dish.image_url"
                  alt=""
                  loading="lazy"
                  class="h-full w-full object-cover"
                />
                <svg v-else class="h-6 w-6 text-slate-200" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.4">
                  <path d="M4 10h16M6 10a6 6 0 0112 0M5 10v6a2 2 0 002 2h10a2 2 0 002-2v-6" stroke-linecap="round" />
                </svg>
              </div>
              <div class="truncate text-[14px] font-medium text-slate-800">{{ dish.name }}</div>
              <div class="mt-0.5 flex items-center gap-1.5">
                <span class="text-[12px] text-slate-400">{{ formatPrice(dish.price) }}</span>
                <template v-if="dish.review_count > 0">
                  <RatingStars :model-value="dish.rating_score" readonly :size="10" />
                  <span class="text-[11px] text-star">{{ formatScore(dish.rating_score) }}</span>
                </template>
                <span v-else class="text-[11px] text-slate-300">未评分</span>
              </div>
              <div class="mt-2 flex items-center gap-1.5">
                <button
                  type="button"
                  class="flex-1 rounded-lg py-1.5 text-[12px] transition-colors"
                  :class="
                    dishVoteOf(dish) === 'up'
                      ? 'bg-brand text-white'
                      : 'bg-brand-light text-brand-dark'
                  "
                  @click="voteDish(dish, 'up')"
                >
                  推荐 {{ dish.recommend_count }}
                </button>
                <button
                  type="button"
                  class="rounded-lg bg-canvas px-2 py-1.5 text-[12px] text-slate-400"
                  @click="voteDish(dish, 'down')"
                >
                  {{ dish.avoid_count }}
                </button>
              </div>
              <button
                type="button"
                class="mt-1.5 w-full rounded-lg py-1 text-[11px] text-slate-400 active:bg-canvas"
                @click="openDishReview(dish)"
              >
                评这道菜
              </button>
            </div>
          </div>
        </div>

        <div v-if="avoidDishes.length" class="mt-3">
          <div class="shell px-4 text-[11px] text-warn">避雷</div>
          <div class="no-scrollbar mt-1.5 flex gap-2.5 overflow-x-auto px-4 pb-1">
            <div
              v-for="dish in avoidDishes"
              :key="dish.id"
              class="card w-[168px] shrink-0 p-3"
            >
              <div class="mb-2 flex h-[82px] w-full items-center justify-center overflow-hidden rounded-lg bg-canvas">
                <img
                  v-if="dish.image_url"
                  :src="dish.image_url"
                  alt=""
                  loading="lazy"
                  class="h-full w-full object-cover"
                />
                <svg v-else class="h-6 w-6 text-slate-200" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.4">
                  <path d="M4 10h16M6 10a6 6 0 0112 0M5 10v6a2 2 0 002 2h10a2 2 0 002-2v-6" stroke-linecap="round" />
                </svg>
              </div>
              <div class="truncate text-[14px] font-medium text-slate-800">{{ dish.name }}</div>
              <div class="mt-0.5 flex items-center gap-1.5">
                <span class="text-[12px] text-slate-400">{{ formatPrice(dish.price) }}</span>
                <template v-if="dish.review_count > 0">
                  <RatingStars :model-value="dish.rating_score" readonly :size="10" />
                  <span class="text-[11px] text-star">{{ formatScore(dish.rating_score) }}</span>
                </template>
                <span v-else class="text-[11px] text-slate-300">未评分</span>
              </div>
              <div class="mt-2 flex items-center gap-1.5">
                <button
                  type="button"
                  class="flex-1 rounded-lg py-1.5 text-[12px] transition-colors"
                  :class="
                    dishVoteOf(dish) === 'down'
                      ? 'bg-warn text-white'
                      : 'bg-warn-light text-warn'
                  "
                  @click="voteDish(dish, 'down')"
                >
                  避雷 {{ dish.avoid_count }}
                </button>
                <button
                  type="button"
                  class="rounded-lg bg-canvas px-2 py-1.5 text-[12px] text-slate-400"
                  @click="voteDish(dish, 'up')"
                >
                  {{ dish.recommend_count }}
                </button>
              </div>
              <button
                type="button"
                class="mt-1.5 w-full rounded-lg py-1 text-[11px] text-slate-400 active:bg-canvas"
                @click="openDishReview(dish)"
              >
                评这道菜
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 评价 -->
      <section class="mt-5">
        <div class="shell flex items-center justify-between px-4">
          <h3 class="text-[14px] font-medium text-slate-700">
            评价 {{ reviewTotal > 0 ? reviewTotal : '' }}
          </h3>
        </div>

        <div class="no-scrollbar mt-2 flex gap-2 overflow-x-auto px-4">
          <button
            v-for="f in filters"
            :key="f.key"
            type="button"
            class="whitespace-nowrap rounded-full px-3 py-1.5 text-[12px] transition-colors"
            :class="
              filter === f.key
                ? 'bg-slate-800 text-white'
                : 'border border-line bg-card text-slate-500'
            "
            @click="chooseFilter(f.key)"
          >
            {{ f.label }}
          </button>
        </div>

        <div class="shell mt-3 space-y-2.5 px-4">
          <div
            v-for="review in reviews"
            :key="review.id"
            class="card p-3.5"
            :class="review.is_current ? '' : 'opacity-70'"
          >
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-2">
                <div
                  class="flex h-7 w-7 items-center justify-center rounded-full bg-canvas text-[11px] text-slate-500"
                >
                  <svg v-if="/^\d/.test(review.nickname || '')" class="h-3.5 w-3.5 text-slate-400" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="8.5" r="3.8" /><path d="M5 19.5c1.6-3.3 4.2-5 7-5s5.4 1.7 7 5" stroke-linecap="round" /></svg><template v-else>{{ (review.nickname || '同学').slice(0, 1) }}</template>
                </div>
                <span class="text-[13px] text-slate-600">{{ review.nickname }}</span>
                <span v-if="!review.is_current" class="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-400">
                  追评前的记录
                </span>
                <span v-if="review.is_mine" class="rounded bg-brand-light px-1.5 py-0.5 text-[10px] text-brand-dark">
                  我的
                </span>
              </div>
              <span class="text-[11px] text-slate-300">{{ timeAgo(review.created_at) }}</span>
            </div>

            <div class="mt-2 flex items-center gap-2">
              <RatingStars :model-value="review.rating" readonly :size="13" />
              <span v-if="review.dish_name" class="text-[11px] text-slate-400">
                {{ review.dish_name }}
              </span>
            </div>

            <p v-if="review.content" class="mt-2 text-[13.5px] leading-relaxed text-slate-700">
              {{ review.content }}
            </p>

            <div v-if="review.tags.length" class="mt-2 flex flex-wrap gap-1.5">
              <TagPill
                v-for="tag in review.tags"
                :key="tag"
                :text="tag"
                size="xs"
                :tone="review.rating >= 4 ? 'good' : 'warn'"
              />
            </div>

            <div
              v-if="review.images.length"
              class="mt-2.5 grid grid-cols-3 gap-1.5"
              :class="review.images.length === 1 ? 'max-w-[45%]' : ''"
            >
              <button
                v-for="(img, i) in review.images"
                :key="i"
                type="button"
                class="relative h-[104px] overflow-hidden rounded-lg bg-canvas"
                @click="openReviewImages(review, i)"
              >
                <img
                  :src="img"
                  alt="评价图片"
                  loading="lazy"
                  class="absolute inset-0 h-full w-full object-cover"
                />
              </button>
            </div>
          </div>

          <div v-if="loadingReviews" class="card h-20 animate-pulse" />

          <EmptyState
            v-if="!loadingReviews && reviews.length === 0"
            title="还没有评价"
            desc="做第一个吃过的人"
          />

          <button
            v-if="reviews.length > 0 && reviews.length < reviewTotal"
            type="button"
            class="w-full py-3 text-[13px] text-slate-400"
            :disabled="loadingReviews"
            @click="loadReviews(false)"
          >
            {{ loadingReviews ? '加载中' : '查看更多评价' }}
          </button>
        </div>
      </section>
    </template>

    <!-- 吸底操作 -->
    <div
      v-if="stall && metaState.loaded"
      class="fixed inset-x-0 bottom-0 z-30 border-t border-line bg-card/95 backdrop-blur safe-bottom"
    >
      <div class="shell flex items-center gap-3 px-4 py-3">
        <div class="min-w-0 flex-1">
          <div class="truncate text-[12px] text-slate-400">
            {{ myReview ? '你已经评价过这个窗口' : '吃过就来说一句' }}
          </div>
        </div>
        <button type="button" class="btn-primary px-6 py-2.5" @click="openReview">
          {{ myReview ? '修改评价' : '去评价' }}
        </button>
      </div>
    </div>

    <ReviewSheet
      v-if="stall"
      :show="sheetOpen"
      target-type="stall"
      :target-id="stall.id"
      :target-name="stall.name"
      :existing="myReview"
      @close="sheetOpen = false"
      @submitted="onReviewSubmitted"
    />

    <ReviewSheet
      v-if="dishTarget"
      :show="dishSheetOpen"
      target-type="dish"
      :target-id="dishTarget.id"
      :target-name="dishTarget.name"
      :existing="dishExisting"
      @close="dishSheetOpen = false"
      @submitted="onDishSubmitted"
    />

    <PhotoLightbox
      :show="imageViewer.show"
      :images="imageViewer.list"
      :index="imageViewer.index"
      @close="imageViewer.show = false"
      @update:index="imageViewer.index = $event"
    />

    <AddDishSheet
      v-if="stall"
      :show="addDishOpen"
      :stall-id="stall.id"
      @close="addDishOpen = false"
      @added="onDishAdded"
    />

    <CorrectionSheet
      :show="correctionOpen"
      :stall="stall"
      @close="correctionOpen = false"
      @submitted="correctionOpen = false"
    />
  </div>
</template>
