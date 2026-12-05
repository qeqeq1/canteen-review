import { reactive } from 'vue'
import { api } from '../api/client'

export const metaState = reactive({
  loaded: false,
  error: '',
  campuses: [],
  canteens: [],
  // 按评价主体分组：canteen / stall / dish
  tagGroups: {},
  uploadEnabled: false,
  forumEnabled: false,
  oauthEnabled: false,
  maxImages: 3,
  maxContentRunes: 200,
})

let inflight = null

export async function loadMeta(force = false) {
  if (metaState.loaded && !force) return metaState
  if (inflight) return inflight

  inflight = (async () => {
    try {
      const data = await api('/api/meta', { auth: false })
      metaState.campuses = data.campuses || []
      metaState.canteens = data.canteens || []
      metaState.tagGroups = data.tag_groups || {}
      metaState.uploadEnabled = !!data.upload_enabled
      metaState.forumEnabled = !!data.forum_enabled
      metaState.oauthEnabled = !!data.oauth_enabled
      metaState.maxImages = data.max_images || 3
      metaState.maxContentRunes = data.max_content_runes || 200
      metaState.error = ''
      metaState.loaded = true
    } catch (err) {
      metaState.error = err.message || '加载失败'
    } finally {
      inflight = null
    }
    return metaState
  })()

  return inflight
}

// tagGroupsFor 返回指定评价主体的快捷标签分组。
export function tagGroupsFor(targetType) {
  const groups = metaState.tagGroups || {}
  return groups[targetType] || []
}

export function canteensOf(campus) {
  if (!campus) return metaState.canteens
  return metaState.canteens.filter((c) => c.campus === campus)
}
