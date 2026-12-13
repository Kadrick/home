// EXIF 프레임 배치. 서버(backend/internal/imageedit/frame.go)의 layoutFrame·FrameText 와 같아야
// 미리보기와 저장 결과가 같아집니다. 글꼴도 서버와 같은 Go 글꼴을 씁니다.

import type { EditFrame, Media } from '../../api/types'
import goMedium from '../../assets/fonts/Go-Medium.ttf'
import goRegular from '../../assets/fonts/Go-Regular.ttf'

export const FRAME_FONT = { regular: 'HomeFrameGo', bold: 'HomeFrameGoMedium' }

export const FRAME_COLORS = {
  white: { background: '#ffffff', text: '#1a1a1a', secondary: '#808080' },
  black: { background: '#0e0e0e', text: '#f2f2f2', secondary: '#9c9c9c' },
} as const

const EXTRA = '·×–—′″'
const MAX_TEXT = 80

/** 프레임 글꼴(Go 글꼴)에 있는 글자만 남깁니다. 한글처럼 없는 글자는 뺍니다. */
export function frameText(s: string): string {
  let out = ''
  let spaces = 0
  for (let ch of s) {
    if (ch === ' ' || ch === '\t') ch = ' '
    const c = ch.codePointAt(0)!
    const ok = (c >= 0x20 && c <= 0x7e) || (c >= 0xa1 && c <= 0x17f) || EXTRA.includes(ch)
    if (!ok) continue
    if (ch === ' ') {
      // 연속 공백은 두 칸까지만
      if (++spaces > 2) continue
    } else {
      spaces = 0
    }
    out += ch
  }
  return out.trim()
}

/** 입력란 글자 수 제한 */
export function clampFrameInput(s: string) {
  return [...s].slice(0, MAX_TEXT).join('')
}

export interface FrameTextItem {
  text: string
  bold: boolean
  size: number
  x: number
  y: number
  align: 'left' | 'center' | 'right'
  secondary: boolean
}

export interface FrameLayout {
  outW: number
  outH: number
  photoX: number
  photoY: number
  texts: FrameTextItem[]
}

export type MeasureFn = (text: string, bold: boolean, size: number) => number

export function layoutFrame(w: number, h: number, f: EditFrame, measure: MeasureFn): FrameLayout {
  const s = Math.max(w, h)
  const pad = Math.round(s * 0.03)
  const camera = frameText(f.camera)
  const lens = frameText(f.lens)
  const settings = frameText(f.settings)
  const texts: FrameTextItem[] = []
  const add = (
    text: string,
    bold: boolean,
    size: number,
    x: number,
    y: number,
    align: FrameTextItem['align'],
    secondary: boolean,
  ) => {
    if (text) texts.push({ text, bold, size, x, y, align, secondary })
  }
  const fit = (text: string, bold: boolean, size: number, maxW: number) => {
    if (!text) return size
    const tw = measure(text, bold, size)
    return tw > maxW ? (size * maxW) / tw : size
  }

  if (f.style === 'split') {
    const band = Math.round(s * 0.09)
    const outW = w + 2 * pad
    const outH = h + pad + band
    const top = h + pad
    let big = band * 0.24
    let small = band * 0.17
    const left = Math.max(measure(camera, true, big), (measure(lens, false, small) * big) / small)
    const right = measure(settings, true, big)
    const total = left + right
    if (total > w * 0.9 && total > 0) {
      const k = (w * 0.9) / total
      big *= k
      small *= k
    }
    if (lens) {
      add(camera, true, big, pad, top + band * 0.46, 'left', false)
      add(lens, false, small, pad, top + band * 0.76, 'left', true)
    } else {
      add(camera, true, big, pad, top + band * 0.6, 'left', false)
    }
    add(settings, true, big, pad + w, top + band * 0.6, 'right', false)
    return { outW, outH, photoX: pad, photoY: pad, texts }
  }

  const band = Math.round(s * 0.12)
  const outW = w + 2 * pad
  const outH = h + pad + band
  const top = h + pad
  let line1 = camera
  if (lens) line1 = camera ? `${camera}  ·  ${lens}`.trim() : lens
  const cx = outW / 2
  const maxW = w * 0.92
  add(line1, true, fit(line1, true, band * 0.2, maxW), cx, top + band * 0.45, 'center', false)
  add(
    settings,
    false,
    fit(settings, false, band * 0.16, maxW),
    cx,
    top + band * 0.74,
    'center',
    true,
  )
  return { outW, outH, photoX: pad, photoY: pad, texts }
}

/** 숫자를 짧게: 35 → "35", 2.8 → "2.8", 4.0 → "4" */
function num(v: number) {
  return Number.isInteger(v) ? String(v) : String(Number(v.toFixed(1)))
}

/** 사진의 EXIF 로 프레임 글자 기본값을 만듭니다. */
export function defaultFrameText(media: Media): Pick<EditFrame, 'camera' | 'lens' | 'settings'> {
  const e = media.exif
  const settings = [
    e?.focalLength ? `${num(e.focalLength)}mm` : '',
    e?.fNumber ? `f/${num(e.fNumber)}` : '',
    e?.exposureTime ? `${e.exposureTime}s` : '',
    e?.iso ? `ISO ${e.iso}` : '',
  ]
    .filter(Boolean)
    .join('  ')
  return {
    camera: frameText(media.camera?.label ?? ''),
    lens: frameText(e?.lens ?? ''),
    settings,
  }
}

let fontsReady: Promise<boolean> | null = null

/** 서버와 같은 Go 글꼴을 불러옵니다. 실패하면(또는 FontFace 가 없으면) false. */
export function loadFrameFonts(): Promise<boolean> {
  if (fontsReady) return fontsReady
  fontsReady = (async () => {
    if (typeof FontFace === 'undefined' || typeof document === 'undefined') return false
    try {
      const faces = [
        new FontFace(FRAME_FONT.regular, `url(${goRegular})`),
        new FontFace(FRAME_FONT.bold, `url(${goMedium})`),
      ]
      await Promise.all(faces.map((f) => f.load()))
      faces.forEach((f) => document.fonts.add(f))
      return true
    } catch {
      return false
    }
  })()
  return fontsReady
}

function fontOf(bold: boolean, size: number) {
  return `${size}px ${bold ? FRAME_FONT.bold : FRAME_FONT.regular}, sans-serif`
}

/** canvas 로 재는 measure. 서버처럼 100px 로 재서 크기에 비례해 늘립니다. */
export function canvasMeasure(ctx: CanvasRenderingContext2D): MeasureFn {
  return (text, bold, size) => {
    if (!text) return 0
    ctx.font = fontOf(bold, 100)
    return (ctx.measureText(text).width * size) / 100
  }
}

/**
 * 프레임(배경과 글자)만 canvas 에 그립니다. 사진 자리는 비워 두고, 미리보기에서는
 * 색 보정 필터가 걸린 사진 canvas 를 그 위에 겹칩니다. 저장할 때는 photo 를 넘겨 함께 그립니다.
 * 좌표는 원본 픽셀 기준이고 scale 배로 줄여 그립니다.
 */
export function drawFrame(
  canvas: HTMLCanvasElement,
  w: number,
  h: number,
  frame: EditFrame,
  scale: number,
  photo?: CanvasImageSource,
): FrameLayout | null {
  let ctx: CanvasRenderingContext2D | null = null
  try {
    ctx = canvas.getContext('2d')
  } catch {
    return null
  }
  if (!ctx) return null
  const layout = layoutFrame(w, h, frame, canvasMeasure(ctx))
  canvas.width = Math.max(1, Math.round(layout.outW * scale))
  canvas.height = Math.max(1, Math.round(layout.outH * scale))
  const colors = FRAME_COLORS[frame.background]
  ctx.save()
  ctx.scale(scale, scale)
  ctx.fillStyle = colors.background
  ctx.fillRect(0, 0, layout.outW, layout.outH)
  if (photo) ctx.drawImage(photo, layout.photoX, layout.photoY, w, h)
  ctx.textBaseline = 'alphabetic'
  for (const t of layout.texts) {
    ctx.font = fontOf(t.bold, t.size)
    ctx.fillStyle = t.secondary ? colors.secondary : colors.text
    ctx.textAlign = t.align
    ctx.fillText(t.text, t.x, t.y)
  }
  ctx.restore()
  return layout
}
