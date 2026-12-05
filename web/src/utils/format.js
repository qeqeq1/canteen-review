/** 价格以分为单位存储，展示时换算为元并去掉多余的零。 */
export function formatPrice(cents) {
  const n = Number(cents) || 0
  if (n <= 0) return '价格待补充'
  const yuan = n / 100
  if (Number.isInteger(yuan)) return `¥${yuan}`
  return `¥${yuan.toFixed(1).replace(/\.0$/, '')}`
}

export function formatScore(score) {
  const n = Number(score) || 0
  if (n <= 0) return '暂无评分'
  return n.toFixed(1)
}

/** 只读展示用的整数星数，四舍五入到整星。 */
export function roundedStars(score) {
  const n = Number(score) || 0
  return Math.max(0, Math.min(5, Math.round(n)))
}

export function timeAgo(iso) {
  if (!iso) return ''
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return ''
  const diff = Date.now() - t
  const minute = 60 * 1000
  const hour = 60 * minute
  const day = 24 * hour

  if (diff < minute) return '刚刚'
  if (diff < hour) return `${Math.floor(diff / minute)} 分钟前`
  if (diff < day) return `${Math.floor(diff / hour)} 小时前`
  if (diff < 30 * day) return `${Math.floor(diff / day)} 天前`
  const d = new Date(t)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(
    d.getDate()
  ).padStart(2, '0')}`
}

/** 状态文案统一在这里，避免各页面写不同说法。 */
export function statusLabel(status) {
  switch (status) {
    case 'renovating':
      return '装修中'
    case 'closed':
      return '已撤档'
    default:
      return '营业中'
  }
}

/** 涨停提示：状态有备注，或状态非营业中时才展示横幅。 */
export function needsStatusBanner(stall) {
  if (!stall) return false
  if (stall.status !== 'active') return true
  return !!stall.status_note
}

export function floorWindow(stall) {
  const parts = []
  if (stall.floor) parts.push(stall.floor)
  if (stall.window_no) parts.push(stall.window_no)
  return parts.join(' ')
}

// 负面标签单独着色。聚合出来的 top_tags 不带情感极性，
// 如果一律用绿色，"偏咸"会和"好吃"看起来一样。
const NEGATIVE_TAGS = new Set([
  '偏咸', '偏辣', '偏油', '太清淡', '分量少', '偏贵', '排队久', '难吃',
  '一般', '有点吵', '桌面油腻', '通风差', '找不到座', '太贵', '很少',
  '不会再来', '态度差', '肉给得少',
])

export function tagTone(text, score) {
  if (NEGATIVE_TAGS.has(text)) return 'warn'
  if (Number(score) >= 3.6) return 'good'
  return 'neutral'
}
