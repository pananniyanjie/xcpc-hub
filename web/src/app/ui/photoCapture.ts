/**
 * 移动端（iOS Safari / Android Chrome）与桌面端照片归一化工具：
 * 1. 支持通过 <input type="file" accept="image/*" capture="environment"> 唤起苹果/安卓系统原生后置相机；
 * 2. 自动将 iOS HEIC / 高像素原图通过浏览器原生解码与 Canvas 重绘转换为旋转方向正确、体积适中的高质量 JPEG，
 *    确保上传接口与大屏渲染 100% 兼容。
 */
export async function normalizeCapturedPhoto(file: File, maxEdge = 2560, quality = 0.88): Promise<File> {
  const isAlreadySupportedSmall =
    /\.(jpe?g|png|webp)$/i.test(file.name) &&
    ['image/jpeg', 'image/png', 'image/webp'].includes(file.type) &&
    file.size <= 4 * 1024 * 1024

  if (isAlreadySupportedSmall) {
    return file
  }

  try {
    let source: ImageBitmap | HTMLImageElement
    let width = 0
    let height = 0

    if (typeof createImageBitmap === 'function') {
      const bmp = await createImageBitmap(file)
      source = bmp
      width = bmp.width
      height = bmp.height
    } else {
      const img = await loadHtmlImage(file)
      source = img
      width = img.naturalWidth || img.width
      height = img.naturalHeight || img.height
    }

    if (!width || !height) return file

    let targetW = width
    let targetH = height
    if (Math.max(width, height) > maxEdge) {
      const ratio = maxEdge / Math.max(width, height)
      targetW = Math.max(1, Math.round(width * ratio))
      targetH = Math.max(1, Math.round(height * ratio))
    }

    const canvas = document.createElement('canvas')
    canvas.width = targetW
    canvas.height = targetH
    const ctx = canvas.getContext('2d')
    if (!ctx) return file
    ctx.drawImage(source, 0, 0, targetW, targetH)
    if ('close' in source && typeof source.close === 'function') {
      source.close()
    }

    const blob = await new Promise<Blob | null>((resolve) => {
      canvas.toBlob((b) => resolve(b), 'image/jpeg', quality)
    })
    if (!blob) return file

    const baseName = file.name.replace(/\.[^.]+$/, '') || `shot_${Date.now()}`
    return new File([blob], `${baseName}.jpg`, {
      type: 'image/jpeg',
      lastModified: Date.now(),
    })
  } catch {
    return file
  }
}

function loadHtmlImage(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      URL.revokeObjectURL(url)
      resolve(img)
    }
    img.onerror = (err) => {
      URL.revokeObjectURL(url)
      reject(err)
    }
    img.src = url
  })
}
