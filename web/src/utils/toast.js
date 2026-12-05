import { reactive } from 'vue'

// 全站共用一个提示条。各页面不再各自维护 toast 状态与定时器，
// 避免样式和时长不一致。
export const toastState = reactive({
  text: '',
  visible: false,
})

let timer = null

export function showToast(text, duration = 2400) {
  toastState.text = text
  toastState.visible = true
  clearTimeout(timer)
  timer = setTimeout(() => {
    toastState.visible = false
  }, duration)
}

export function hideToast() {
  clearTimeout(timer)
  toastState.visible = false
}
