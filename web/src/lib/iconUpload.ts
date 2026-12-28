export const ICON_FILE_ACCEPT =
  'image/png,image/jpeg,image/webp,image/gif,image/avif,image/svg+xml,image/x-icon,.ico'

export const MAX_ICON_UPLOAD_BYTES = 5 * 1024 * 1024
export const MAX_ICON_DIMENSION = 512
const MAX_RAW_INPUT_BYTES = 15 * 1024 * 1024
const VECTOR_RASTER_SIZE = MAX_ICON_DIMENSION

const RASTER_MIME_SET = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
  'image/avif',
])

const RASTER_EXT_RE = /\.(png|jpe?g|webp|gif|avif)$/i
const VECTOR_OR_ICO_EXT_RE = /\.(svg|ico)$/i

function isSvgOrIco(file: File): boolean {
  const type = (file.type || '').toLowerCase()
  if (
    type === 'image/svg+xml' ||
    type === 'image/x-icon' ||
    type === 'image/vnd.microsoft.icon'
  ) {
    return true
  }
  return VECTOR_OR_ICO_EXT_RE.test(file.name)
}

function isSupportedRaster(file: File): boolean {
  const type = (file.type || '').toLowerCase()
  if (RASTER_MIME_SET.has(type)) return true
  return RASTER_EXT_RE.test(file.name)
}

function replaceExtension(filename: string, ext: string): string {
  const trimmed = filename.trim() || 'icon'
  const dot = trimmed.lastIndexOf('.')
  const base = dot > 0 ? trimmed.slice(0, dot) : trimmed
  return `${base}${ext}`
}

function loadImageFromFile(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const objectUrl = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      URL.revokeObjectURL(objectUrl)
      resolve(img)
    }
    img.onerror = () => {
      URL.revokeObjectURL(objectUrl)
      reject(new Error('Could not decode this image file.'))
    }
    img.src = objectUrl
  })
}

function canvasToBlob(
  canvas: HTMLCanvasElement,
  mimeType: string,
  quality?: number,
): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob(
      (blob) => {
        if (!blob) {
          reject(new Error('Could not process this image file.'))
          return
        }
        resolve(blob)
      },
      mimeType,
      quality,
    )
  })
}

/**
 * Prepares a user-selected image file for upload as a custom page/workspace icon:
 * - Preserves animated GIFs as-is (up to 512×512 and 5 MB).
 * - Safely rasterizes SVG and ICO files onto a transparent 512×512 PNG canvas
 *   (browsers disable script execution for SVGs loaded inside Image/<img>).
 * - Downscales oversized static raster images (> 512×512) to fit within 512×512
 *   while uploading PNG/JPG/WebP/AVIF icons within 512×512 untouched.
 */
export async function prepareIconFileForUpload(file: File): Promise<File> {
  if (!file || file.size === 0) {
    throw new Error('Selected file is empty.')
  }
  if (file.size > MAX_RAW_INPUT_BYTES) {
    throw new Error('Image is too large. Please choose an image under 15 MB.')
  }

  const lowerType = (file.type || '').toLowerCase()
  const isGif = lowerType === 'image/gif' || /\.gif$/i.test(file.name)
  if (isGif) {
    if (file.size > MAX_ICON_UPLOAD_BYTES) {
      throw new Error('GIF icons must be 5 MB or smaller.')
    }
    const img = await loadImageFromFile(file)
    if (img.naturalWidth > MAX_ICON_DIMENSION || img.naturalHeight > MAX_ICON_DIMENSION) {
      throw new Error(`GIF icons must be ${MAX_ICON_DIMENSION}×${MAX_ICON_DIMENSION} or smaller.`)
    }
    return file
  }

  const vectorOrIco = isSvgOrIco(file)
  if (!vectorOrIco && !isSupportedRaster(file)) {
    throw new Error('Please choose a PNG, JPG, WebP, GIF, AVIF, SVG, or ICO image.')
  }

  if (vectorOrIco) {
    const img = await loadImageFromFile(file)
    const naturalW = img.naturalWidth || VECTOR_RASTER_SIZE
    const naturalH = img.naturalHeight || VECTOR_RASTER_SIZE
    const scale = Math.min(VECTOR_RASTER_SIZE / naturalW, VECTOR_RASTER_SIZE / naturalH)
    const drawW = Math.max(1, Math.round(naturalW * scale))
    const drawH = Math.max(1, Math.round(naturalH * scale))
    const offsetX = Math.floor((VECTOR_RASTER_SIZE - drawW) / 2)
    const offsetY = Math.floor((VECTOR_RASTER_SIZE - drawH) / 2)

    const canvas = document.createElement('canvas')
    canvas.width = VECTOR_RASTER_SIZE
    canvas.height = VECTOR_RASTER_SIZE
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      throw new Error('Could not process this image in the browser.')
    }
    ctx.clearRect(0, 0, VECTOR_RASTER_SIZE, VECTOR_RASTER_SIZE)
    ctx.drawImage(img, offsetX, offsetY, drawW, drawH)

    const blob = await canvasToBlob(canvas, 'image/png')
    if (blob.size > MAX_ICON_UPLOAD_BYTES) {
      throw new Error('Processed icon exceeds the 5 MB limit.')
    }
    return new File([blob], replaceExtension(file.name, '.png'), { type: 'image/png' })
  }

  // Static raster image (PNG, JPEG, WebP, AVIF).
  try {
    const img = await loadImageFromFile(file)
    const naturalW = img.naturalWidth
    const naturalH = img.naturalHeight
    const needsResize =
      naturalW > MAX_ICON_DIMENSION ||
      naturalH > MAX_ICON_DIMENSION ||
      file.size > MAX_ICON_UPLOAD_BYTES

    if (!needsResize) {
      return file
    }

    const scale = Math.min(
      1,
      MAX_ICON_DIMENSION / Math.max(1, naturalW),
      MAX_ICON_DIMENSION / Math.max(1, naturalH),
    )
    const targetW = Math.max(1, Math.round(naturalW * scale))
    const targetH = Math.max(1, Math.round(naturalH * scale))

    const canvas = document.createElement('canvas')
    canvas.width = targetW
    canvas.height = targetH
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      if (file.size <= MAX_ICON_UPLOAD_BYTES) return file
      throw new Error('Icon image must be 5 MB or smaller.')
    }
    ctx.imageSmoothingEnabled = true
    ctx.imageSmoothingQuality = 'high'
    ctx.drawImage(img, 0, 0, targetW, targetH)

    const isJpeg = lowerType === 'image/jpeg' || /\.jpe?g$/i.test(file.name)
    const outType = isJpeg ? 'image/jpeg' : 'image/png'
    const outExt = isJpeg ? '.jpg' : '.png'
    const blob = await canvasToBlob(canvas, outType, isJpeg ? 0.9 : undefined)
    if (blob.size > MAX_ICON_UPLOAD_BYTES) {
      throw new Error('Icon image must be 5 MB or smaller.')
    }
    return new File([blob], replaceExtension(file.name, outExt), { type: outType })
  } catch (err) {
    if (file.size <= MAX_ICON_UPLOAD_BYTES) {
      // If browser failed to decode (e.g. uncommon AVIF profile) but size is fine, let the server validate magic bytes.
      return file
    }
    throw err instanceof Error ? err : new Error('Icon image must be 5 MB or smaller.')
  }
}
