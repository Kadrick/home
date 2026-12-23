// 회전·반전·자르기를 canvas 에 그립니다. 색 보정은 미리보기에서는 SVG 필터로,
// 목업 저장에서는 applyToPixels 로 따로 적용합니다.

import type { EditCrop } from '../../api/types'
import { rotatedSize } from './geometry'

/** 사진처럼 그릴 수 있는 것. 크기는 EXIF 방향까지 세운 크기입니다. */
export type Loaded = CanvasImageSource & { naturalWidth: number; naturalHeight: number }
export type LoadedCanvas = HTMLCanvasElement & Loaded

/** drawEdited 가 사진처럼 다룰 수 있게 크기를 붙인 빈 캔버스 */
export function loadedCanvas(width: number, height: number): LoadedCanvas {
  const canvas = document.createElement('canvas') as LoadedCanvas
  canvas.width = canvas.naturalWidth = Math.max(1, Math.round(width))
  canvas.height = canvas.naturalHeight = Math.max(1, Math.round(height))
  return canvas
}

export interface DrawOptions {
  rotate: number
  flipH: boolean
  /** null 이면 자르지 않고 전체를 그립니다 (자르기 중 화면). */
  crop: EditCrop | null
  /** 결과 캔버스의 긴 변 최대 길이 */
  maxSize: number
}

/** 그릴 캔버스 크기와 배율 */
export function drawSize(naturalW: number, naturalH: number, o: DrawOptions) {
  const full = rotatedSize(naturalW, naturalH, o.rotate)
  const c = o.crop ?? { x: 0, y: 0, width: 1, height: 1 }
  const outW = full.width * c.width
  const outH = full.height * c.height
  const scale = Math.min(1, o.maxSize / Math.max(outW, outH))
  return {
    width: Math.max(1, Math.round(outW * scale)),
    height: Math.max(1, Math.round(outH * scale)),
    scale,
    full,
  }
}

/**
 * img 를 canvas 에 그립니다. 브라우저는 drawImage 때 EXIF 방향을 이미 적용하므로
 * (naturalWidth/Height 도 똑바로 세운 크기) 서버의 "EXIF 방향 → 회전 → 반전 → 자르기" 순서와 같습니다.
 * canvas 를 쓸 수 없는 환경(jsdom)에서는 false 를 돌려줍니다.
 */
export function drawEdited(canvas: HTMLCanvasElement, img: Loaded, o: DrawOptions): boolean {
  const W = img.naturalWidth
  const H = img.naturalHeight
  if (!W || !H) return false
  const { width, height, scale, full } = drawSize(W, H, o)
  canvas.width = width
  canvas.height = height
  let ctx: CanvasRenderingContext2D | null = null
  try {
    ctx = canvas.getContext('2d')
  } catch {
    return false
  }
  if (!ctx) return false

  const c = o.crop ?? { x: 0, y: 0, width: 1, height: 1 }
  const RW = full.width
  const RH = full.height
  ctx.save()
  ctx.imageSmoothingQuality = 'high'
  ctx.scale(scale, scale)
  // 자르기: 회전·반전한 좌표계에서 영역의 왼쪽 위를 원점으로
  ctx.translate(-c.x * RW, -c.y * RH)
  // 반전(회전 뒤에 적용되므로 바깥쪽에서 먼저 호출)
  if (o.flipH) {
    ctx.translate(RW, 0)
    ctx.scale(-1, 1)
  }
  // 시계 방향 회전
  switch (o.rotate) {
    case 90:
      ctx.translate(RW, 0)
      ctx.rotate(Math.PI / 2)
      break
    case 180:
      ctx.translate(RW, RH)
      ctx.rotate(Math.PI)
      break
    case 270:
      ctx.translate(0, RH)
      ctx.rotate(-Math.PI / 2)
      break
  }
  ctx.drawImage(img, 0, 0, W, H)
  ctx.restore()
  return true
}

export function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.decoding = 'async'
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('image load failed'))
    img.src = src
  })
}
