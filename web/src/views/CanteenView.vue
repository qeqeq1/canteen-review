<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api/client'
import { authState } from '../stores/auth'
import RatingStars from '../components/RatingStars.vue'
import TagPill from '../components/TagPill.vue'
import StallCard from '../components/StallCard.vue'
import EmptyState from '../components/EmptyState.vue'
import ReviewSheet from '../components/ReviewSheet.vue'
import PhotoGallery from '../components/PhotoGallery.vue'
import PhotoLightbox from '../components/PhotoLightbox.vue'
import RatingChart from '../components/RatingChart.vue'
import ReviewThread from '../components/ReviewThread.vue'
import { showToast } from '../utils/toast'
import { formatScore, tagTone, timeAgo } from '../utils/format'

const props = defineProps({
  id: { type: String, required: true },
})

const router = useRouter()
const canteenId = computed(() => Number(props.id))

const canteen = ref(null)
const stalls = ref([])
const loading = ref(true)
const notFound = ref(false)
const error = ref('')

const reviews = ref([])
const reviewTotal = ref(0)
const myReview = ref(null)
const loadingReviews = ref(false)

const sheetOpen = ref(false)
const distribution = ref([0, 0, 0, 0, 0, 0])
const imageViewer = ref({ show: false, index: 0, list: [] })

async function loadDetail() {
  loading.value = true
  error.value = ''
  try {
    const data = await api(`/api/canteens/${canteenId.value}`, { auth: false })
    canteen.value = data.canteen
    stalls.value = data.stalls || []
    distribution.value = data.distribution || [0, 0, 0, 0, 0, 0]
    notFound.value = false
  } catch (err) {
    if (err.status === 404) notFound.value = true
    else error.value = err.message || '加载失败'
  } finally {
    loading.value = false
  }
}

async function loadReviews() {
  loadingReviews.value = true
  try {
    const data = await api(`/api/canteens/${canteenId.value}/reviews?page_size=10`, {
      auth: false,
    })
    reviews.value = data.items || []
    reviewTotal.value = data.total || 0
  } catch (err) {
    showToast(err.message || '评价加载失败')
  } finally {
    loadingReviews.value = false
  }
}

async function loadMine() {
  if (!authState.loggedIn) return
  try {
    const data = await api(`/api/canteens/${canteenId.value}/my-review`)
    myReview.value = data.review || null
  } catch {
    myReview.value = null
  }
}

function openReview() {
  if (!authState.loggedIn) {
    router.push('/auth')
    return
  }
  sheetOpen.value = true
}

// 点赞用于让被折叠的历史评价重新露出，因此只影响展示，不影响评分
async function toggleLike(review) {
  if (!authState.loggedIn) {
    router.push('/auth')
    return
  }
  try {
    const data = await api(`/api/reviews/${review.id}/like`, {
      method: review.liked_by_me ? 'DELETE' : 'POST',
    })
    review.liked_by_me = !review.liked_by_me
    review.like_count = data.like_count
  } catch (err) {
    showToast(err.message || '操作失败')
  }
}

function onSubmitted(data) {
  sheetOpen.value = false
  showToast(data.pending ? '已提交，审核通过后展示' : '评价已发布')
  loadDetail()
  loadReviews()
  loadMine()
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

watch(
  () => props.id,
  () => {
    reviews.value = []
    myReview.value = null
    loadDetail()
    loadReviews()
  }
)

onMounted(() => {
  loadDetail()
  loadReviews()
  loadMine()
})
</script>

<template>
  <div class="min-h-screen pb-28">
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
        <h1 class="text-md font-medium text-slate-700">
          {{ canteen ? canteen.name : '食堂' }}
        </h1>
        <span class="w-8" />
      </div>
    </div>

    <div v-if="loading && !canteen" class="shell space-y-3 px-4 pt-2">
      <div class="card h-[130px] animate-pulse" />
      <div class="card h-[80px] animate-pulse" />
    </div>

    <div v-else-if="notFound" class="shell px-4 pt-10">
      <EmptyState title="食堂不存在" desc="返回首页看看别的">
        <button type="button" class="btn-primary mt-4" @click="router.replace('/')">返回首页</button>
      </EmptyState>
    </div>

    <div v-else-if="error" class="shell px-4 pt-10">
      <EmptyState title="加载失败" :desc="error">
        <button type="button" class="btn-primary mt-4" @click="loadDetail">重试</button>
      </EmptyState>
    </div>

    <template v-else-if="canteen">
      <!-- 食堂评分 -->
      <section class="shell px-4 pt-2">
        <div class="card p-4">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="text-sm text-slate-400">{{ canteen.campus }}</div>
              <h2 class="mt-1 text-xl font-semibold text-slate-800">{{ canteen.name }}</h2>
              <div class="mt-1 text-sm text-slate-400">
                {{ canteen.stall_count }} 个窗口
              </div>
            </div>
            <div class="shrink-0 text-right">
              <div
                class="text-3xl font-semibold leading-none"
                :class="canteen.rating_score > 0 ? 'text-star' : 'text-slate-300'"
              >
                {{ formatScore(canteen.rating_score) }}
              </div>
              <div class="mt-1 text-xs text-slate-400">
                {{ canteen.review_count }} 人评价
              </div>
            </div>
          </div>

          <div class="mt-3 flex items-center gap-2">
            <RatingStars :model-value="canteen.rating_score" readonly :size="15" />
            <span class="text-sm text-slate-400">评的是环境、拥挤与管理</span>
          </div>

          <div v-if="canteen.top_tags.length" class="mt-3 flex flex-wrap gap-2">
            <TagPill
              v-for="tag in canteen.top_tags"
              :key="tag"
              :text="tag"
              :tone="tagTone(tag, canteen.rating_score)"
            />
          </div>

          <div v-if="canteen.review_count > 0" class="mt-4 border-t border-line pt-3">
            <RatingChart :distribution="distribution" />
          </div>

          <button type="button" class="btn-ghost mt-4 w-full" @click="openReview">
            {{ myReview ? '再评一次食堂' : '评价食堂环境' }}
          </button>
        </div>
      </section>

      <!-- 食堂图片：平面图、环境、位置、出品 -->
      <section class="mt-4">
        <PhotoGallery target-type="canteen" :target-id="canteen.id" compact title="食堂图片" />
      </section>

      <!-- 窗口列表 -->
      <section class="mt-4">
        <div class="shell flex items-center justify-between px-4">
          <h3 class="text-md font-medium text-slate-700">这里的窗口</h3>
          <span class="text-xs text-slate-400">{{ stalls.length }} 个</span>
        </div>
        <div class="shell mt-2 space-y-3 px-4">
          <StallCard v-for="stall in stalls" :key="stall.id" :stall="stall" />
          <EmptyState
            v-if="!stalls.length"
            title="还没有窗口"
            desc="可以从窗口详情页提交新建申请"
          />
        </div>
      </section>

      <!-- 食堂评价 -->
      <section class="mt-5">
        <div class="shell flex items-center justify-between px-4">
          <h3 class="text-md font-medium text-slate-700">
            食堂评价 {{ reviewTotal > 0 ? reviewTotal + ' 人' : '' }}
          </h3>
        </div>

        <div class="shell mt-2 space-y-2.5 px-4">
          <ReviewThread
            v-for="thread in reviews"
            :key="thread.items[0].id"
            :thread="thread"
            :can-like="authState.loggedIn"
            @like="toggleLike"
            @open-images="openReviewImages"
          />

          <div v-if="loadingReviews" class="card h-20 animate-pulse" />

          <EmptyState
            v-if="!loadingReviews && reviews.length === 0"
            title="还没有人评价这个食堂"
            desc="座位够不够，卫生怎么样，说一句"
          />
        </div>
      </section>
    </template>

    <PhotoLightbox
      :show="imageViewer.show"
      :images="imageViewer.list"
      :index="imageViewer.index"
      @close="imageViewer.show = false"
      @update:index="imageViewer.index = $event"
    />

    <ReviewSheet
      v-if="canteen"
      :show="sheetOpen"
      target-type="canteen"
      :target-id="canteen.id"
      :target-name="canteen.name"
      :existing="myReview"
      @close="sheetOpen = false"
      @submitted="onSubmitted"
    />
  </div>
</template>
