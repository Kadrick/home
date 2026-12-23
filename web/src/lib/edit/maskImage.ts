// 배경 마스크와 PNG 사이의 변환, 화면에 비춰 볼 그림

import { emptyMask, type Mask } from './background'
import { loadedCanvas, loadImage, type LoadedCanvas } from './render'

/** 마스크의 긴 변. 서버가 인물을 찾는 크기와 같습니다. */
const MASK_MAX = 1024

/** 사진 크기에 맞는 마스크 크기 */
export function maskSize(w: number, h: number) {
  const scale = Math.min(1, MASK_MAX / Math.max(w, h))
  return { w: Math.max(1, Math.round(w * scale)), h: Math.max(1, Math.round(h * scale)) }
}

/** 서버가 준 흑백 PNG(흰색 = 인물)를 w x h 마스크로 읽습니다. */
export async function readSubject(png: Blob, w: number, h: number): Promise<Mask> {
  const url = URL.createObjectURL(png)
  try {
    const image = await loadImage(url)
    const ctx = loadedCanvas(w, h).getContext('2d', { willReadFrequently: true })
    if (!ctx) throw new Error('canvas unavailable')
    ctx.imageSmoothingQuality = 'high'
    ctx.drawImage(image, 0, 0, w, h)
    const from = ctx.getImageData(0, 0, w, h).data
    const mask = emptyMask(w, h)
    for (let i = 0; i < from.length; i += 4) mask.data[i] = from[i]
    return mask
  } finally {
    URL.revokeObjectURL(url)
  }
}

/** 저장할 때 보낼 PNG (base64) */
export async function encodeMask({ data, w, h }: Mask): Promise<string> {
  const canvas = loadedCanvas(w, h)
  canvas.getContext('2d')?.putImageData(new ImageData(new Uint8ClampedArray(data), w, h), 0, 0)
  const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/png'))
  if (!blob) throw new Error('mask encoding failed')
  const bytes = new Uint8Array(await blob.arrayBuffer())
  let text = ''
  for (let i = 0; i < bytes.length; i += 0x8000) {
    text += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  }
  return btoa(text)
}

/** encodeMask 로 만든 PNG 를 다시 마스크로 (목업 서버용) */
export async function decodeMask(base64: string): Promise<Mask> {
  const image = await loadImage(`data:image/png;base64,${base64}`)
  const canvas = loadedCanvas(image.naturalWidth, image.naturalHeight)
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas unavailable')
  ctx.drawImage(image, 0, 0)
  const { width: w, height: h } = canvas
  return { data: ctx.getImageData(0, 0, w, h).data, w, h }
}

/** 인물은 파랗게, 지울 자리는 빨갛게 비춘 그림 */
export function tintMask({ data, w, h }: Mask): LoadedCanvas {
  const canvas = loadedCanvas(w, h)
  const ctx = canvas.getContext('2d')
  if (!ctx) return canvas
  const image = ctx.createImageData(w, h)
  for (let o = 0; o < data.length; o += 4) {
    const erase = data[o + 1] > data[o]
    image.data.set(erase ? [255, 70, 70] : [70, 140, 255], o)
    image.data[o + 3] = 0.55 * Math.max(data[o], data[o + 1])
  }
  ctx.putImageData(image, 0, 0)
  return canvas
}
