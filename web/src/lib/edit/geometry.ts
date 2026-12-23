// 자르기 영역 계산. 좌표는 회전·반전까지 적용한 이미지 기준 0~1 비율입니다 (서버와 같음).

import type { EditCrop, EditRecipe } from '../../api/types'
import { frameText } from './frame'
import { cleanGrade } from './grade'

export const FULL_CROP: EditCrop = { x: 0, y: 0, width: 1, height: 1 }

/** 자르기 영역이 너무 작아지지 않게 (비율) */
export const MIN_CROP = 0.05

export type Corner = 'nw' | 'ne' | 'sw' | 'se'

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

export function isFullCrop(c: EditCrop) {
  const e = 1e-6
  return c.x <= e && c.y <= e && c.width >= 1 - e && c.height >= 1 - e
}

/** 회전한 뒤의 가로 x 세로 */
export function rotatedSize(width: number, height: number, rotate: number) {
  return rotate % 180 === 0 ? { width, height } : { width: height, height: width }
}

/** 시계 방향 90° 회전할 때 자르기 영역도 같이 돌립니다. */
export function rotateCropCW(c: EditCrop): EditCrop {
  return { x: 1 - (c.y + c.height), y: c.x, width: c.height, height: c.width }
}

export function rotateCropCCW(c: EditCrop): EditCrop {
  return { x: c.y, y: 1 - (c.x + c.width), width: c.height, height: c.width }
}

export function flipCropH(c: EditCrop): EditCrop {
  return { ...c, x: 1 - (c.x + c.width) }
}

/** 영역을 옮깁니다. 이미지 밖으로 나가지 않습니다. */
export function moveCrop(c: EditCrop, dx: number, dy: number): EditCrop {
  return {
    ...c,
    x: clamp(c.x + dx, 0, 1 - c.width),
    y: clamp(c.y + dy, 0, 1 - c.height),
  }
}

/**
 * 모서리를 끌어 크기를 바꿉니다. 반대쪽 모서리는 고정됩니다.
 * aspect 는 픽셀 기준 가로/세로 비율(예: 16/9), imageAspect 는 회전한 이미지의 가로/세로입니다.
 */
export function resizeCrop(
  c: EditCrop,
  corner: Corner,
  dx: number,
  dy: number,
  aspect: number | null,
  imageAspect: number,
): EditCrop {
  const west = corner === 'nw' || corner === 'sw'
  const north = corner === 'nw' || corner === 'ne'
  // 고정되는 반대쪽 모서리
  const ax = west ? c.x + c.width : c.x
  const ay = north ? c.y + c.height : c.y
  // 끌고 있는 모서리의 새 위치
  const px = (west ? c.x : c.x + c.width) + dx
  const py = (north ? c.y : c.y + c.height) + dy

  const maxW = west ? ax : 1 - ax
  const maxH = north ? ay : 1 - ay
  let w = clamp(west ? ax - px : px - ax, MIN_CROP, maxW)
  let h = clamp(north ? ay - py : py - ay, MIN_CROP, maxH)

  if (aspect) {
    // 비율 r = w/h (비율 좌표 기준)
    const r = aspect / imageAspect
    if (w / h > r) w = h * r
    else h = w / r
    if (w > maxW) {
      w = maxW
      h = w / r
    }
    if (h > maxH) {
      h = maxH
      w = h * r
    }
  }
  return { x: west ? ax - w : ax, y: north ? ay - h : ay, width: w, height: h }
}

/** 비율에 맞는 가장 큰 가운데 영역 */
export function fitAspect(aspect: number | null, imageAspect: number): EditCrop {
  if (!aspect) return FULL_CROP
  const r = aspect / imageAspect
  if (r >= 1) {
    const h = 1 / r
    return { x: 0, y: (1 - h) / 2, width: 1, height: h }
  }
  return { x: (1 - r) / 2, y: 0, width: r, height: 1 }
}

/** 서버로 보낼 편집 내용. 바뀌지 않은 자르기는 빼고, 숫자는 짧게 줄입니다. */
export function toRecipe(r: EditRecipe): EditRecipe {
  const n = (v: number) => Math.round(v * 10000) / 10000
  const crop = r.crop && !isFullCrop(r.crop) ? r.crop : null
  const grade = r.grade ? cleanGrade(r.grade) : null
  return {
    ...(r.retouch?.length && { retouch: r.retouch }),
    rotate: r.rotate,
    flipH: r.flipH,
    crop: crop && {
      x: n(crop.x),
      y: n(crop.y),
      width: Math.min(n(crop.width), 1 - n(crop.x)),
      height: Math.min(n(crop.height), 1 - n(crop.y)),
    },
    adjust: {
      brightness: n(r.adjust.brightness),
      contrast: n(r.adjust.contrast),
      saturation: n(r.adjust.saturation),
      warmth: n(r.adjust.warmth),
    },
    ...(grade && { grade }),
    frame: r.frame
      ? {
          ...r.frame,
          camera: frameText(r.frame.camera),
          lens: frameText(r.frame.lens),
          settings: frameText(r.frame.settings),
        }
      : null,
    resize: r.resize ?? null,
    output: r.output ?? null,
  }
}
