// 저장 형식·크기 계산. 서버(backend/internal/imageedit)의 resize·output 과 같은 규칙입니다.

import type { EditCrop, EditFormat, EditOutput, EditSize, Media } from '../../api/types'

/** 서버 기본 품질 (imageedit.JPEGQuality, WebPQuality) */
export const DEFAULT_QUALITY: Record<EditFormat, number> = { jpeg: 92, png: 0, webp: 90 }

/** 서버가 만들 수 있는 한 변의 최대 픽셀 수 (imageedit.MaxSide) */
export const MAX_SIDE = 16000

export const FORMATS: Array<[EditFormat, string]> = [
  ['jpeg', 'JPEG'],
  ['png', 'PNG'],
  ['webp', 'WebP'],
]

/** 원본 형식으로 정해지는 기본 저장 형식 (PNG 는 PNG, 나머지는 JPEG) */
export function defaultFormat(mimeType: string): EditFormat {
  return mimeType === 'image/png' ? 'png' : 'jpeg'
}

export function formatName(f: EditFormat) {
  return FORMATS.find(([k]) => k === f)?.[1] ?? f
}

/** "image/jpeg" → "JPEG" */
export function mimeLabel(mimeType: string) {
  const sub = mimeType.split('/')[1] ?? mimeType
  if (sub === 'jpeg') return 'JPEG'
  if (sub === 'webp') return 'WebP'
  return sub.toUpperCase()
}

export function hasQuality(f: EditFormat) {
  return f !== 'png'
}

/** 기본값과 같으면 null (서버에 보내지 않음) */
export function toOutput(mimeType: string, format: EditFormat, quality: number): EditOutput | null {
  if (
    format === defaultFormat(mimeType) &&
    (!hasQuality(format) || quality === DEFAULT_QUALITY[format])
  )
    return null
  return hasQuality(format) ? { format, quality } : { format }
}

/**
 * 저장할 사진 크기를 고르는 방법.
 * original: 자른 그대로, long: 긴 변을 edge 픽셀로 (작으면 키우지 않음), exact: 정확히 width x height.
 */
export type SizeMode =
  | { kind: 'original' }
  | { kind: 'long'; edge: number }
  | { kind: 'exact'; width: number; height: number }

/** 회전한 이미지(w x h)에서 자른 영역의 픽셀 크기. 서버 crop 처럼 반올림하고 최소 1입니다. */
export function cropPixels(w: number, h: number, crop: EditCrop): EditSize {
  const x0 = Math.round(crop.x * w)
  const y0 = Math.round(crop.y * h)
  const x1 = Math.min(w, Math.round((crop.x + crop.width) * w))
  const y1 = Math.min(h, Math.round((crop.y + crop.height) * h))
  return { width: Math.max(1, x1 - x0), height: Math.max(1, y1 - y0) }
}

/** 자른 크기와 고른 방법으로 서버에 보낼 resize 를 정합니다. 크기가 그대로면 null. */
export function resizeFor(cropped: EditSize, mode: SizeMode): EditSize | null {
  let out: EditSize = cropped
  if (mode.kind === 'exact') {
    out = { width: mode.width, height: mode.height }
  } else if (mode.kind === 'long') {
    const long = Math.max(cropped.width, cropped.height)
    if (mode.edge > 0 && mode.edge < long) {
      const k = mode.edge / long
      out = {
        width: Math.max(1, Math.round(cropped.width * k)),
        height: Math.max(1, Math.round(cropped.height * k)),
      }
    }
  }
  return out.width === cropped.width && out.height === cropped.height ? null : out
}

/** 입력 칸의 값을 1 ~ MAX_SIDE 정수로. 숫자가 아니면 null */
export function parseSide(text: string): number | null {
  const n = Math.round(Number(text.trim()))
  if (!text.trim() || !Number.isFinite(n) || n < 1) return null
  return Math.min(MAX_SIDE, n)
}

/** "6000 × 4000" */
export function formatPixels(size: EditSize) {
  return `${size.width.toLocaleString('en-US')} × ${size.height.toLocaleString('en-US')}`
}

/** "24.0MP" (100만 화소 미만은 빈 문자열) */
export function formatMegapixels(size: EditSize) {
  const mp = (size.width * size.height) / 1e6
  return mp >= 1 ? `${mp.toFixed(1)}MP` : ''
}

/** 화면에 보이는 방향의 가로·세로 (EXIF 방향 5~8 이면 서로 바꿈). 모르면 null */
export function mediaPixels(
  media: Pick<Media, 'width' | 'height' | 'orientation'>,
): EditSize | null {
  const { width, height } = media
  if (!width || !height) return null
  const o = media.orientation ?? 1
  return o >= 5 && o <= 8 ? { width: height, height: width } : { width, height }
}

/** 자주 쓰는 SNS 크기. 가로·세로 바꾸기 버튼으로 뒤집을 수 있습니다. */
export const SIZE_PRESETS: Array<{ label: string; width: number; height: number }> = [
  { label: '인스타 세로', width: 1080, height: 1350 },
  { label: '정사각형', width: 1080, height: 1080 },
  { label: '스토리', width: 1080, height: 1920 },
  { label: 'X 가로', width: 1600, height: 900 },
]

/** 긴 변 맞추기 단골 값 */
export const LONG_EDGES = [4096, 2048, 1080]
