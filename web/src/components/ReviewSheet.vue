<script setup>
import { computed, ref, watch } from 'vue'
import { api } from '../api/client'
import { metaState, tagGroupsFor } from '../stores/meta'
import { authState, goLogin } from '../stores/auth'
import { uploadReviewImage } from '../utils/upload'
import RatingStars from './RatingStars.vue'

const props = defineProps({
  show: { type: Boolean, default: false },
  // 评价主体：canteen、stall 或 dish
  targetType: { type: String, default: 'stall' },
  targetId: { type: Number, required: true },
  targetName: { type: String, default: '' },
  existing: { type: Object, default: null },
})

const emit = defineEmits(['close', 'submitted'])

const rating = ref(0)
const selected = ref([])
const content = ref('')
const images = ref([])
const amountYuan = ref('')
const syncForum = ref(false)
const submitting = ref(false)
const uploading = ref(false)
const error = ref('')

const ratingHint = computed(
  () => ['点亮星星', '不太行', '一般', '还行', '不错', '很棒'][rating.value] || '点亮星星'
)

const isEdit = computed(() => !!props.existing)
const canSubmit = computed(
  () => rating.value > 0 && !submitting.value && !uploading.value
)

// 三级主体的标签维度不同，由服务端按类型下发
const groups = computed(() => tagGroupsFor(props.targetType))

const endpoint = computed(() => {
  if (props.targetType === 'canteen') return `/api/canteens/${props.targetId}/reviews`
  if (props.targetType === 'dish') return `/api/dishes/${props.targetId}/reviews`
  return `/api/stalls/${props.targetId}/reviews`
})

const heading = computed(() => {
  const noun =
    props.targetType === 'canteen' ? '这个食堂' : props.targetType === 'dish' ? '这道菜' : '这个窗口'
  return isEdit.value ? `再评一次${noun}` : `评价${noun}`
})

// 追评链：再次提交不覆盖旧评价，而是在链上追加一条。
// 因此表单每次都是空的，只提示上一次的态度和即将写入的序号。
const previousHint = computed(() => {
  const p = props.existing
  if (!p) return ''
  return `上次 ${p.rating} 星，本次记为第 ${(p.user_seq || 1) + 1} 次评价`
})

const placeholder = computed(() => {
  if (props.targetType === 'canteen') return '座位够不够，卫生怎么样，一句话'
  if (props.targetType === 'dish') return '这道菜值不值，一句话'
  return '一句话说说，可选'
})

watch(
  () => props.show,
  (visible) => {
    if (!visible) return
    error.value = ''
    submitting.value = false
    uploading.value = false
    // 每次都是新增，不复用上一次的内容，避免误以为是修改而覆盖原意
    rating.value = 0
    selected.value = []
    content.value = ''
    images.value = []
    amountYuan.value = ''
    syncForum.value = metaState.forumEnabled
  }
)

function toggleTag(tag) {
  const index = selected.value.indexOf(tag)
  if (index >= 0) {
    selected.value.splice(index, 1)
    return
  }
  if (selected.value.length >= 6) return
  selected.value.push(tag)
}

function close() {
  if (submitting.value) return
  emit('close')
}

async function onPickFiles(event) {
  const files = Array.from(event.target.files || [])
  event.target.value = ''
  if (!files.length) return
  if (!metaState.uploadEnabled) {
    error.value = '图片上传暂未开放'
    return
  }
  const remain = metaState.maxImages - images.value.length
  if (remain <= 0) {
    error.value = `最多上传 ${metaState.maxImages} 张图片`
    return
  }
  error.value = ''
  uploading.value = true
  try {
    for (const file of files.slice(0, remain)) {
      if (!file.type.startsWith('image/')) continue
      const url = await uploadReviewImage(file)
      images.value.push(url)
    }
  } catch (err) {
    error.value = err.message || '图片上传失败'
  } finally {
    uploading.value = false
  }
}

function removeImage(index) {
  images.value.splice(index, 1)
}

async function submit() {
  if (!authState.loggedIn) {
    goLogin(location.hash.replace(/^#/, '') || '/')
    return
  }
  if (rating.value < 1) {
    error.value = '请先点亮星级'
    return
  }
  submitting.value = true
  error.value = ''
  try {
    const yuan = Number(amountYuan.value || 0)
    const amount = Number.isFinite(yuan) && yuan >= 1 ? Math.round(yuan * 100) : 0

    const data = await api(endpoint.value, {
      method: 'POST',
      body: {
        rating: rating.value,
        tags: selected.value,
        content: content.value.trim(),
        images: images.value,
        amount,
        sync_to_forum: syncForum.value,
      },
    })
    emit('submitted', data)
  } catch (err) {
    error.value = err.message || '提交失败'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="show" class="fixed inset-0 z-50 bg-slate-900/40" @click="close" />
    </Transition>

    <Transition name="sheet">
      <div v-if="show" class="fixed inset-x-0 bottom-0 z-50 mx-auto w-full max-w-shell">
        <div
          class="max-h-[88vh] overflow-y-auto rounded-t-3xl bg-card px-5 pb-6 pt-2.5 shadow-sheet safe-bottom"
          @click.stop
        >
          <div class="flex justify-center pb-2">
            <span class="h-1 w-9 rounded-full bg-slate-200" />
          </div>

          <div class="flex items-start justify-between">
            <div>
              <h3 class="text-lg font-semibold text-slate-800">{{ heading }}</h3>
              <p v-if="targetName" class="mt-0.5 text-sm text-slate-400">
                {{ targetName }}
              </p>
              <p v-if="previousHint" class="mt-0.5 text-xs text-slate-400">
                {{ previousHint }}
              </p>
            </div>
            <button
              type="button"
              class="rounded-full p-1.5 text-slate-400 active:bg-canvas"
              aria-label="关闭"
              @click="close"
            >
              <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
              </svg>
            </button>
          </div>

          <div class="mt-5 flex flex-col items-center">
            <RatingStars v-model="rating" :size="38" />
            <span class="mt-2 text-base text-slate-400">{{ ratingHint }}</span>
          </div>

          <div class="mt-5 space-y-3">
            <div v-for="group in groups" :key="group.key">
              <div class="mb-1.5 text-sm text-slate-400">{{ group.label }}</div>
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="tag in group.tags"
                  :key="tag"
                  type="button"
                  class="rounded-lg px-2.5 py-1.5 text-base transition-colors"
                  :class="
                    selected.includes(tag)
                      ? 'bg-brand-light text-brand-dark ring-1 ring-brand/30'
                      : 'bg-canvas text-slate-500'
                  "
                  @click="toggleTag(tag)"
                >
                  {{ tag }}
                </button>
              </div>
            </div>
          </div>

          <div v-if="targetType !== 'canteen'" class="mt-4">
            <div class="mb-1.5 text-sm text-slate-400">这顿花了多少（可选）</div>
            <div class="flex items-center gap-2">
              <input
                v-model="amountYuan"
                type="number"
                inputmode="decimal"
                min="0"
                step="0.5"
                placeholder="元"
                class="w-28 rounded-lg border border-line bg-canvas px-3 py-2 text-base outline-none focus:border-brand/50"
              />
              <span class="text-sm text-slate-400">匿名汇总成人均，不用很准</span>
            </div>
          </div>

          <div class="mt-5">
            <textarea
              v-model="content"
              :maxlength="metaState.maxContentRunes"
              rows="3"
              :placeholder="placeholder"
              class="w-full resize-none rounded-xl border border-line bg-canvas px-3.5 py-3
                     text-md leading-relaxed text-slate-700 outline-none
                     placeholder:text-slate-400 focus:border-brand/50"
            />
            <div class="mt-1 text-right text-xs text-slate-300">
              {{ content.length }} / {{ metaState.maxContentRunes }}
            </div>
          </div>

          <div v-if="metaState.uploadEnabled" class="mt-2 flex flex-wrap gap-2">
            <div
              v-for="(img, index) in images"
              :key="img"
              class="relative h-20 w-20 overflow-hidden rounded-xl bg-canvas"
            >
              <img :src="img" alt="评价图片" class="h-full w-full object-cover" />
              <button
                type="button"
                class="absolute right-1 top-1 flex h-5 w-5 items-center justify-center
                       rounded-full bg-slate-900/60 text-base leading-none text-white"
                aria-label="移除图片"
                @click="removeImage(index)"
              >
                x
              </button>
            </div>

            <label
              v-if="images.length < metaState.maxImages"
              class="flex h-20 w-20 cursor-pointer items-center justify-center rounded-xl border border-dashed border-line text-slate-300"
            >
              <input type="file" accept="image/*" multiple class="hidden" @change="onPickFiles" />
              <svg
                v-if="!uploading"
                class="h-6 w-6"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
              >
                <path d="M12 6v12M6 12h12" stroke-linecap="round" />
              </svg>
              <span
                v-else
                class="h-5 w-5 animate-spin rounded-full border-2 border-slate-200 border-t-brand"
              />
            </label>
          </div>

          <label
            v-if="metaState.forumEnabled && !isEdit"
            class="mt-4 flex items-start gap-2.5 rounded-xl bg-canvas px-3.5 py-3"
          >
            <input
              v-model="syncForum"
              type="checkbox"
              class="mt-0.5 h-4 w-4 shrink-0 rounded border-line accent-brand"
            />
            <span class="text-base leading-snug text-slate-600">
              同步分享到校园论坛美食版
              <span class="block text-xs text-slate-400">
                会以匿名昵称发帖，并附带对应窗口的最新评分卡片
              </span>
            </span>
          </label>

          <p v-if="error" class="mt-3 text-base text-warn">{{ error }}</p>

          <!-- 提交区吸底：内容多时不必滚到底才能提交 -->
          <div class="sticky bottom-0 -mx-5 mt-5 border-t border-line bg-card px-5 pb-1 pt-3">
            <button type="button" class="btn-primary w-full" :disabled="!canSubmit" @click="submit">
              <span
                v-if="submitting"
                class="mr-2 h-4 w-4 animate-spin rounded-full border-2 border-white/40 border-t-white"
              />
              {{ submitting ? '提交中' : authState.loggedIn ? '提交评价' : '登录后提交' }}
            </button>
            <p class="mt-2 text-center text-xs text-slate-400">
              新评价计入评分，先前的记录保留在下方
            </p>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
