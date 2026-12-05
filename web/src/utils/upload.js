import { api } from '../api/client'
import { compressImage } from './image'

const MAX_BYTES = 8 * 1024 * 1024

/**
 * 完整上传链路：本地压缩 → 取预签名 → 浏览器直传对象存储。
 * 图片不经过应用服务器，带宽与内存占用都不受上传量影响。
 */
export async function uploadReviewImage(file) {
  const blob = await compressImage(file)
  if (blob.size > MAX_BYTES) {
    throw new Error('图片压缩后仍超过 8MB，请换一张')
  }

  const presign = await api('/api/upload/presign', {
    method: 'POST',
    body: { content_type: 'image/jpeg', size: blob.size },
  })

  const res = await fetch(presign.upload_url, {
    method: 'PUT',
    headers: { 'Content-Type': 'image/jpeg' },
    body: blob,
  })
  if (!res.ok) {
    throw new Error('图片上传失败，请重试')
  }
  return presign.public_url
}
