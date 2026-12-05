<script setup>
import { computed, ref, watch } from 'vue'
import { api } from '../api/client'
import { authState, goLogin } from '../stores/auth'
import { metaState } from '../stores/meta'
import { uploadReviewImage } from '../utils/upload'
import { defaultKind, kindLabel, kindsOf } from '../utils/photo'
import PhotoLightbox from './PhotoLightbox.vue'

const props = defineProps({
  targetType: { type: String, required: true },
  targetId: { type: Number, required: true },
  // 横向条模式：只显示一排缩略图，点「全部」展开
  compact: { type: Boolean, default: false },
  // 由外部控制的标题，用于说明这是哪一类图
  title: { type: String, default: '现场' },
})

const expanded = ref(false)
const kind = ref('')
const items = ref([])
const counts = ref({})
const loading = ref(false)
const uploading = ref(false)
const error = ref('')
const reviewImages = ref([])
const lightbox = ref({ show: false, index: 0, list: [] })

const kinds = computed(() => kindsOf(props.targetType))

const total = computed(() =>
  Object.values(counts.value).reduce((sum, n) => sum + n, 0)
)

const tabs = computed(() => {
  const out = [{ key: '', label: '全部', count: total.value }]
  kinds.value.forEach((k) => {
    out.push({ key: k.key, label: k.label, count: counts.value[k.key] || 0 })
  })
  return out
})

const visibleItems = computed(() =>
  props.compact && !expanded.value ? items.value.slice(0, 4) : items.value
)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const qs = new URLSearchParams({
      target_type: props.targetType,
      target_id: String(props.targetId),
    })
    if (kind.value) qs.set('kind', kind.value)
    const data = await api(`/api/photos?${qs.toString()}`, { auth: false })
    items.value = data.items || []
    counts.value = data.counts || {}
  } catch (err) {
    error.value = err.message || '相册加载失败'
  } finally {
    loading.value = false
  }
}

async function loadReviewImages() {
  if (!expanded.value) return
  try {
    const data = await api(
      `/api/photos/review-images?target_type=${props.targetType}&target_id=${props.targetId}`,
      { auth: false }
    )
    reviewImages.value = data.items || []
  } catch {
    reviewImages.value = []
  }
}

function chooseTab(key) {
  kind.value = key
  load()
}

function openLightbox(list, index) {
  lightbox.value = { show: true, index, list }
}

function openAll() {
  expanded.value = true
  loadReviewImages()
}

function onPickFiles(event) {
  const files = Array.from(event.target.files || [])
  event.target.value = ''
  if (!files.length) return

  if (!authState.loggedIn) {
    goLogin(location.hash.replace(/^#/, '') || '/')
    return
  }
  if (!metaState.uploadEnabled) {
    error.value = '图片上传暂未开放'
    return
  }
  upload(files)
}

async function upload(files) {
  uploading.value = true
  error.value = ''
  const target = kind.value || defaultKind(props.targetType)
  try {
    for (const file of files.slice(0, 6)) {
      if (!file.type.startsWith('image/')) continue
      const url = await uploadReviewImage(file)
      await api('/api/photos', {
        method: 'POST',
        body: {
          target_type: props.targetType,
          target_id: props.targetId,
          kind: target,
          url,
          width: 0,
          height: 0,
        },
      })
    }
    await load()
    await loadReviewImages()
  } catch (err) {
    error.value = err.message || '上传失败'
  } finally {
    uploading.value = false
  }
}

watch(
  () => [props.targetType, props.targetId],
  () => {
    kind.value = ''
    items.value = []
    counts.value = {}
    reviewImages.value = []
    load()
  },
  { immediate: true }
)
</script>

<template>
  <div>
    <!-- 横向条模式 -->
    <div v-if="compact && !expanded">
      <div class="flex items-center justify-between px-4">
        <h3 class="text-[14px] font-medium text-slate-700">{{ title }}</h3>
        <button
          v-if="total > 0"
          type="button"
          class="text-[12px] text-brand"
          @click="openAll"
        >
          查看全部 {{ total }}
        </button>
      </div>

      <div v-if="items.length" class="no-scrollbar mt-2 flex gap-2 overflow-x-auto px-4 pb-1">
        <button
          v-for="(photo, i) in visibleItems"
          :key="photo.id"
          type="button"
          class="relative h-[104px] w-[140px] shrink-0 overflow-hidden rounded-xl bg-canvas"
          @click="openLightbox(items.map((p) => ({ url: p.url, caption: kindLabel(targetType, p.kind) })), i)"
        >
          <img :src="photo.url" alt="现场图片" loading="lazy" class="h-full w-full object-cover" />
          <span
            class="absolute bottom-1 left-1 rounded bg-slate-900/55 px-1.5 py-0.5 text-[10px] text-white"
          >
            {{ kindLabel(targetType, photo.kind) }}
          </span>
        </button>

        <button
          v-if="total > items.length"
          type="button"
          class="flex h-[104px] w-[72px] shrink-0 flex-col items-center justify-center gap-1
                 rounded-xl border border-line bg-card text-[11px] text-slate-400"
          @click="openAll"
        >
          <span>更多</span>
          <span>{{ total }}</span>
        </button>
      </div>

      <div v-else-if="!loading" class="mt-2 px-4">
        <label class="flex cursor-pointer items-center justify-center rounded-xl border border-dashed border-line py-4 text-[12px] text-slate-400">
          <input type="file" accept="image/*" multiple class="hidden" @change="onPickFiles" />
          {{ uploading ? '上传中' : `传一张${title}` }}
        </label>
      </div>
    </div>

    <!-- 展开：全屏图库 -->
    <Teleport to="body">
      <Transition name="fade">
        <div v-if="compact && expanded" class="fixed inset-0 z-[65] bg-canvas">
          <div class="flex h-full flex-col">
            <div class="shell flex items-center justify-between px-4 py-3 safe-top">
              <button
                type="button"
                class="-ml-1.5 rounded-full p-1.5 text-slate-600 active:bg-slate-100"
                aria-label="关闭"
                @click="expanded = false"
              >
                <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
                </svg>
              </button>
              <h2 class="text-[15px] font-medium text-slate-700">现场图片</h2>
              <span class="w-8" />
            </div>

            <div class="no-scrollbar flex gap-2 overflow-x-auto px-4 pb-2">
              <button
                v-for="tab in tabs"
                :key="tab.key"
                type="button"
                class="whitespace-nowrap rounded-full px-3 py-1.5 text-[12px] transition-colors"
                :class="
                  kind === tab.key
                    ? 'bg-slate-800 text-white'
                    : 'border border-line bg-card text-slate-500'
                "
                @click="chooseTab(tab.key)"
              >
                {{ tab.label }}{{ tab.count ? ` ${tab.count}` : '' }}
              </button>
            </div>

            <div class="min-h-0 flex-1 overflow-y-auto px-4 pb-24">
              <div v-if="loading" class="grid grid-cols-3 gap-1.5">
                <div v-for="n in 6" :key="n" class="aspect-square animate-pulse rounded-lg bg-slate-100" />
              </div>

              <div v-else-if="items.length" class="grid grid-cols-3 gap-1.5">
                <button
                  v-for="(photo, i) in items"
                  :key="photo.id"
                  type="button"
                  class="relative h-[112px] overflow-hidden rounded-lg bg-canvas"
                  @click="openLightbox(items.map((p) => ({ url: p.url, caption: kindLabel(targetType, p.kind) })), i)"
                >
                  <img
                    :src="photo.url"
                    alt="现场图片"
                    loading="lazy"
                    class="absolute inset-0 h-full w-full object-cover"
                  />
                </button>
              </div>

              <p v-else class="py-10 text-center text-[13px] text-slate-400">
                这个分类还没有图片
              </p>

              <!-- 学生实拍：聚合所有评价图片，不复制数据 -->
              <div v-if="reviewImages.length" class="mt-6">
                <h3 class="text-[13px] font-medium text-slate-600">评价里的实拍</h3>
                <div class="mt-2 grid grid-cols-3 gap-1.5">
                  <button
                    v-for="(img, i) in reviewImages"
                    :key="img.url"
                    type="button"
                    class="relative h-[112px] overflow-hidden rounded-lg bg-canvas"
                    @click="openLightbox(reviewImages.map((x) => ({ url: x.url, caption: `${x.nickname} 的评价` })), i)"
                  >
                    <img
                      :src="img.url"
                      alt="评价图片"
                      loading="lazy"
                      class="absolute inset-0 h-full w-full object-cover"
                    />
                  </button>
                </div>
              </div>
            </div>

            <div class="border-t border-line bg-card px-4 py-3 safe-bottom">
              <label class="btn-primary block w-full text-center">
                <input type="file" accept="image/*" multiple class="hidden" @change="onPickFiles" />
                {{ uploading ? '上传中' : `上传${kind ? kindLabel(targetType, kind) : '图片'}` }}
              </label>
              <p v-if="error" class="mt-2 text-center text-[12px] text-warn">{{ error }}</p>
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>

    <PhotoLightbox
      v-model:index="lightbox.index"
      :show="lightbox.show"
      :images="lightbox.list"
      @close="lightbox.show = false"
      @update:index="lightbox.index = $event"
    />
  </div>
</template>
