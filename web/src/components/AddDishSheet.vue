<script setup>
import { ref, watch } from 'vue'
import { api } from '../api/client'

const props = defineProps({
  show: { type: Boolean, default: false },
  stallId: { type: Number, required: true },
})

const emit = defineEmits(['close', 'added'])

const name = ref('')
const price = ref('')
const submitting = ref(false)
const error = ref('')

watch(
  () => props.show,
  (visible) => {
    if (!visible) return
    name.value = ''
    price.value = ''
    error.value = ''
    submitting.value = false
  }
)

function close() {
  if (submitting.value) return
  emit('close')
}

async function submit() {
  const trimmed = name.value.trim()
  if (!trimmed) {
    error.value = '请填写菜名'
    return
  }
  const yuan = Number(price.value || 0)
  const cents = Number.isFinite(yuan) && yuan > 0 ? Math.round(yuan * 100) : 0

  submitting.value = true
  error.value = ''
  try {
    const data = await api(`/api/stalls/${props.stallId}/dishes`, {
      method: 'POST',
      body: { name: trimmed, price: cents },
    })
    emit('added', data.dish)
  } catch (err) {
    error.value =
      err.status === 409 ? '这个窗口已经有同名菜品了' : err.message || '添加失败'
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
          class="rounded-t-3xl bg-card px-5 pb-6 pt-2.5 shadow-sheet safe-bottom"
          @click.stop
        >
          <div class="flex justify-center pb-2">
            <span class="h-1 w-9 rounded-full bg-slate-200" />
          </div>

          <div class="flex items-start justify-between">
            <div>
              <h3 class="text-[16px] font-semibold text-slate-800">补充一道菜</h3>
              <p class="mt-0.5 text-[12px] text-slate-400">
                加了之后别人就能给它打分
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

          <div class="mt-4 space-y-3">
            <input
              v-model="name"
              type="text"
              maxlength="20"
              placeholder="菜名，如 水煮肉片"
              class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
            />
            <div class="flex items-center gap-2">
              <input
                v-model="price"
                type="number"
                inputmode="decimal"
                min="0"
                step="0.5"
                placeholder="价格"
                class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
              />
              <span class="shrink-0 text-[13px] text-slate-400">元</span>
            </div>
          </div>

          <p v-if="error" class="mt-3 text-[13px] text-warn">{{ error }}</p>

          <button
            type="button"
            class="btn-primary mt-5 w-full"
            :disabled="submitting"
            @click="submit"
          >
            {{ submitting ? '添加中' : '添加' }}
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
