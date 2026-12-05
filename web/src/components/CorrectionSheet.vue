<script setup>
import { computed, ref, watch } from 'vue'
import { api } from '../api/client'
import { metaState } from '../stores/meta'

const props = defineProps({
  show: { type: Boolean, default: false },
  stall: { type: Object, default: null },
})

const emit = defineEmits(['close', 'submitted'])

const actions = [
  { key: 'price_change', label: '涨价了' },
  { key: 'closed', label: '已关门' },
  { key: 'boss_changed', label: '换老板了' },
  { key: 'create', label: '补充新窗口' },
]

const action = ref('price_change')
const priceYuan = ref('')
const note = ref('')
const newName = ref('')
const newFloor = ref('')
const newWindowNo = ref('')
const newPriceYuan = ref('')
const submitting = ref(false)
const error = ref('')
const done = ref(false)

const canteenName = computed(() => (props.stall ? props.stall.canteen_name : ''))

watch(
  () => props.show,
  (visible) => {
    if (!visible) return
    action.value = props.stall ? 'price_change' : 'create'
    priceYuan.value = props.stall ? String((props.stall.avg_price || 0) / 100) : ''
    note.value = ''
    newName.value = ''
    newFloor.value = ''
    newWindowNo.value = ''
    newPriceYuan.value = ''
    error.value = ''
    done.value = false
    submitting.value = false
  }
)

function close() {
  if (submitting.value) return
  emit('close')
}

function toCents(text) {
  const n = Number(text)
  if (!Number.isFinite(n) || n <= 0) return 0
  return Math.round(n * 100)
}

async function submit() {
  error.value = ''
  if (action.value === 'create' && !newName.value.trim()) {
    error.value = '请填写窗口名称'
    return
  }
  if (action.value === 'price_change' && toCents(priceYuan.value) <= 0) {
    error.value = '请填写有效价格'
    return
  }

  let body
  if (action.value === 'create') {
    body = {
      target_type: 'stall',
      target_id: 0,
      action_type: 'create',
      payload: {
        canteen_id: props.stall ? props.stall.canteen_id : 0,
        floor: newFloor.value.trim(),
        window_no: newWindowNo.value.trim(),
        name: newName.value.trim(),
        avg_price: toCents(newPriceYuan.value),
      },
    }
  } else if (action.value === 'price_change') {
    body = {
      target_type: 'stall',
      target_id: props.stall.id,
      action_type: 'price_change',
      payload: { price: toCents(priceYuan.value) },
    }
  } else {
    body = {
      target_type: 'stall',
      target_id: props.stall.id,
      action_type: action.value,
      payload: { note: note.value.trim() },
    }
  }

  submitting.value = true
  try {
    const data = await api('/api/corrections', { method: 'POST', body })
    done.value = true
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
      <div
        v-if="show"
        class="fixed inset-x-0 bottom-0 z-50 mx-auto w-full max-w-shell"
      >
        <div
          class="max-h-[85vh] overflow-y-auto rounded-t-3xl bg-card px-5 pb-6 pt-2.5 shadow-sheet safe-bottom"
          @click.stop
        >
          <div class="flex justify-center pb-2">
            <span class="h-1 w-9 rounded-full bg-slate-200" />
          </div>

          <div class="flex items-start justify-between">
            <div>
              <h3 class="text-[16px] font-semibold text-slate-800">报错与补充</h3>
              <p class="mt-0.5 text-[12px] text-slate-400">
                提交后由管理员审核，通过才生效
              </p>
            </div>
            <button
              type="button"
              class="rounded-full p-1.5 text-slate-400 active:bg-canvas"
              aria-label="关闭"
              @click="close"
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

          <div v-if="done" class="py-10 text-center">
            <p class="text-[15px] font-medium text-slate-700">已提交</p>
            <p class="mt-1 text-[12px] text-slate-400">审核通过后会自动更新</p>
            <button type="button" class="btn-primary mt-5 w-full" @click="close">
              知道了
            </button>
          </div>

          <template v-else>
            <div class="mt-4 grid grid-cols-2 gap-2">
              <button
                v-for="item in actions"
                :key="item.key"
                type="button"
                class="rounded-xl border px-3 py-2.5 text-[13px] transition-colors"
                :class="
                  action === item.key
                    ? 'border-brand bg-brand-light text-brand-dark'
                    : 'border-line bg-card text-slate-500'
                "
                @click="action = item.key"
              >
                {{ item.label }}
              </button>
            </div>

            <div class="mt-4 space-y-3">
              <div v-if="action === 'price_change'">
                <label class="mb-1 block text-[12px] text-slate-400">
                  当前人均
                </label>
                <div class="flex items-center gap-2">
                  <input
                    v-model="priceYuan"
                    type="number"
                    inputmode="decimal"
                    min="0"
                    step="0.5"
                    class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[15px] outline-none focus:border-brand/50"
                  />
                  <span class="text-[13px] text-slate-400">元</span>
                </div>
              </div>

              <div v-else-if="action === 'closed' || action === 'boss_changed'">
                <label class="mb-1 block text-[12px] text-slate-400">说明（可选）</label>
                <input
                  v-model="note"
                  type="text"
                  maxlength="60"
                  placeholder="例如：暑期停业装修"
                  class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
                />
              </div>

              <template v-else>
                <div class="rounded-xl bg-canvas px-3.5 py-2.5 text-[12px] text-slate-500">
                  归属食堂 {{ canteenName || '请先进入某个食堂的窗口页' }}
                </div>
                <input
                  v-model="newName"
                  type="text"
                  maxlength="30"
                  placeholder="窗口招牌名"
                  class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
                />
                <div class="flex gap-2">
                  <input
                    v-model="newFloor"
                    type="text"
                    maxlength="8"
                    placeholder="楼层，如 2F"
                    class="w-1/2 rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
                  />
                  <input
                    v-model="newWindowNo"
                    type="text"
                    maxlength="8"
                    placeholder="窗口号"
                    class="w-1/2 rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
                  />
                </div>
                <input
                  v-model="newPriceYuan"
                  type="number"
                  inputmode="decimal"
                  min="0"
                  step="0.5"
                  placeholder="人均价格，元"
                  class="w-full rounded-xl border border-line bg-canvas px-3.5 py-2.5 text-[14px] outline-none focus:border-brand/50"
                />
              </template>
            </div>

            <p v-if="error" class="mt-3 text-[13px] text-warn">{{ error }}</p>

            <button
              type="button"
              class="btn-primary mt-5 w-full"
              :disabled="submitting"
              @click="submit"
            >
              {{ submitting ? '提交中' : '提交' }}
            </button>
          </template>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
