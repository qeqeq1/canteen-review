import { computed } from 'vue'

// 各主体可用的相册分类，与服务端 kindByTarget 保持一致
export const PHOTO_KINDS = {
  canteen: [
    { key: 'floorplan', label: '平面图' },
    { key: 'env', label: '环境' },
    { key: 'location', label: '位置' },
    { key: 'dish', label: '出品' },
  ],
  stall: [
    { key: 'menu', label: '菜单' },
    { key: 'location', label: '位置' },
    { key: 'env', label: '环境' },
    { key: 'dish', label: '出品' },
  ],
  dish: [{ key: 'dish', label: '实拍' }],
}

// 在「全部」页签下上传时，用主体的默认分类
const DEFAULT_KIND = { canteen: 'env', stall: 'dish', dish: 'dish' }

export function kindsOf(targetType) {
  return PHOTO_KINDS[targetType] || []
}

export function defaultKind(targetType) {
  return DEFAULT_KIND[targetType] || 'dish'
}

export function kindLabel(targetType, key) {
  const hit = kindsOf(targetType).find((k) => k.key === key)
  return hit ? hit.label : '图片'
}

export function usePhotoKinds(targetType) {
  return computed(() => kindsOf(targetType))
}
