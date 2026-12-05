const MAX_EDGE = 1440
const QUALITY = 0.82

/**
 * 前端压缩：长边限制 1440 像素，输出 JPEG。
 * 这样手机直出的 4MB 照片通常能压到 200KB 到 400KB，
 * 直传时对校园网络的占用可控。
 */
export async function compressImage(file) {
  const bitmap = await loadBitmap(file)
  const maxSide = Math.max(bitmap.width, bitmap.height)
  const scale = Math.min(1, MAX_EDGE / maxSide)
  const width = Math.max(1, Math.round(bitmap.width * scale))
  const height = Math.max(1, Math.round(bitmap.height * scale))

  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  ctx.fillStyle = '#FFFFFF'
  ctx.fillRect(0, 0, width, height)
  ctx.drawImage(bitmap, 0, 0, width, height)
  if (bitmap.close) bitmap.close()

  const blob = await new Promise((resolve) =>
    canvas.toBlob((b) => resolve(b), 'image/jpeg', QUALITY)
  )
  if (!blob) throw new Error('图片处理失败')
  return blob
}

async function loadBitmap(file) {
  if (typeof createImageBitmap === 'function') {
    try {
      return await createImageBitmap(file)
    } catch {
      // 部分旧 WebView 不支持，走 Image 兜底
    }
  }
  const url = URL.createObjectURL(file)
  try {
    const img = await new Promise((resolve, reject) => {
      const el = new Image()
      el.onload = () => resolve(el)
      el.onerror = () => reject(new Error('图片读取失败'))
      el.src = url
    })
    return img
  } finally {
    // 注意：Image 兜底路径下需在绘制完成后再释放，
    // 这里延迟释放避免绘制时 URL 已被回收
    setTimeout(() => URL.revokeObjectURL(url), 5000)
  }
}
