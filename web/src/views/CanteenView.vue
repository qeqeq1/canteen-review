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
        <h1 class="text-[15px] font-medium text-slate-700">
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
              <div class="text-[12px] text-slate-400">{{ canteen.campus }}</div>
              <h2 class="mt-1 text-[20px] font-semibold text-slate-800">{{ canteen.name }}</h2>
              <div class="mt-1 text-[12px] text-slate-400">
                {{ canteen.stall_count }} 个窗口
              </div>
            </div>
            <div class="shrink-0 text-right">
              <div
                class="text-[26px] font-semibold leading-none"
                :class="canteen.rating_score > 0 ? 'text-star' : 'text-slate-300'"
              >
                {{ formatScore(canteen.rating_score) }}
              </div>
              <div class="mt-1 text-[11px] text-slate-400">
                {{ canteen.review_count }} 条评价
              </div>
            </div>
          </div>

          <div class="mt-3 flex items-center gap-2">
            <RatingStars :model-value="canteen.rating_score" readonly :size="15" />
            <span class="text-[12px] text-slate-400">评的是环境、拥挤与管理</span>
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
            {{ myReview ? '修改我对食堂的评价' : '评价食堂环境' }}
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
          <h3 class="text-[14px] font-medium text-slate-700">这里的窗口</h3>
          <span class="text-[11px] text-slate-400">{{ stalls.length }} 个</span>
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
          <h3 class="text-[14px] font-medium text-slate-700">
            食堂评价 {{ reviewTotal > 0 ? reviewTotal : '' }}
          </h3>
        </div>

        <div class="shell mt-2 space-y-2.5 px-4">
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
                <span
                  v-if="review.is_mine"
                  class="rounded bg-brand-light px-1.5 py-0.5 text-[10px] text-brand-dark"
                >
                  我的
                </span>
              </div>
              <span class="text-[11px] text-slate-300">{{ timeAgo(review.created_at) }}</span>
            </div>

            <div class="mt-2">
              <RatingStars :model-value="review.rating" readonly :size="13" />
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
