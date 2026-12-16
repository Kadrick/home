// EXIF 프레임 배치. 서버(backend/internal/imageedit/frame.go)의 layoutFrame·FrameText 와 같아야
// 미리보기와 저장 결과가 같아집니다. 글꼴도 서버와 같은 Go 글꼴을 씁니다.

import type { EditFrame, FrameFont, Media } from '../../api/types'
import barlowMedium from '../../assets/fonts/Barlow-Medium.ttf'
import barlowRegular from '../../assets/fonts/Barlow-Regular.ttf'
import crimsonBold from '../../assets/fonts/CrimsonText-SemiBold.ttf'
import crimsonRegular from '../../assets/fonts/CrimsonText-Regular.ttf'
import goMedium from '../../assets/fonts/Go-Medium.ttf'
import goRegular from '../../assets/fonts/Go-Regular.ttf'
import plexMedium from '../../assets/fonts/IBMPlexMono-Medium.ttf'
import plexRegular from '../../assets/fonts/IBMPlexMono-Regular.ttf'

/** 서버(frame.go frameFontFiles)와 같은 글꼴 파일. [보통, 굵게] */
const FONT_FILES: Record<FrameFont, [string, string]> = {
  barlow: [barlowRegular, barlowMedium],
  go: [goRegular, goMedium],
  serif: [crimsonRegular, crimsonBold],
  mono: [plexRegular, plexMedium],
}

export const FRAME_FONTS: Array<[FrameFont, string]> = [
  ['barlow', '산뜻한'],
  ['serif', '명조'],
  ['mono', '타자기'],
  ['go', '둥근'],
]

export const DEFAULT_FRAME_FONT: FrameFont = 'barlow'
export const MIN_TEXT_SCALE = 0.5
export const MAX_TEXT_SCALE = 2

const family = (font: FrameFont, bold: boolean) => `HomeFrame-${font}-${bold ? 'bold' : 'regular'}`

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
  const k = f.textScale || 1
  const pad = Math.round(s * 0.03)
  const camera = frameText(f.camera)
  const lens = frameText(f.lens)
  const settings = frameText(f.settings)
  const texts: FrameTextItem[] = []
  const top = h + pad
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
  // 크기 a, b 두 줄을 띠 가운데에 놓을 때의 기준선
  const twoLines = (band: number, a: number, b: number): [number, number] => {
    const gap = b * 0.7
    const blockTop = top + (band - (a + gap + b)) / 2
    return [blockTop + a * 0.8, blockTop + a + gap + b * 0.8]
  }
  const oneLine = (band: number, a: number) => top + band / 2 + a * 0.35

  if (f.style === 'split') {
    let big = s * 0.016 * k
    let small = s * 0.012 * k
    const band = Math.round(Math.max(s * 0.05, (big + small) * 2.4))
    const left = Math.max(measure(camera, true, big), (measure(lens, false, small) * big) / small)
    const right = measure(settings, true, big)
    const total = left + right
    if (total > w * 0.9 && total > 0) {
      const r = (w * 0.9) / total
      big *= r
      small *= r
    }
    if (lens && camera) {
      const [y1, y2] = twoLines(band, big, small)
      add(camera, true, big, pad, y1, 'left', false)
      add(lens, false, small, pad, y2, 'left', true)
    } else {
      add(camera, true, big, pad, oneLine(band, big), 'left', false)
      add(lens, false, small, pad, oneLine(band, small), 'left', true)
    }
    add(settings, true, big, pad + w, oneLine(band, big), 'right', false)
    return { outW: w + 2 * pad, outH: h + pad + band, photoX: pad, photoY: pad, texts }
  }

  const big = s * 0.016 * k
  const small = s * 0.0125 * k
  const band = Math.round(Math.max(s * 0.05, (big + small) * 2.6))
  const outW = w + 2 * pad
  let line1 = camera
  if (lens) line1 = camera ? `${camera}  ·  ${lens}`.trim() : lens
  const cx = outW / 2
  const maxW = w * 0.92
  if (line1 && settings) {
    const [y1, y2] = twoLines(band, big, small)
    add(line1, true, fit(line1, true, big, maxW), cx, y1, 'center', false)
    add(settings, false, fit(settings, false, small, maxW), cx, y2, 'center', true)
  } else if (line1) {
    add(line1, true, fit(line1, true, big, maxW), cx, oneLine(band, big), 'center', false)
  } else {
    add(
      settings,
      false,
      fit(settings, false, small, maxW),
      cx,
      oneLine(band, small),
      'center',
      true,
    )
  }
  return { outW, outH: h + pad + band, photoX: pad, photoY: pad, texts }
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

const fontsReady = new Map<FrameFont, Promise<boolean>>()

/** 서버와 같은 글꼴 파일을 불러옵니다. 실패하면(또는 FontFace 가 없으면) false. */
export function loadFrameFonts(font: FrameFont = DEFAULT_FRAME_FONT): Promise<boolean> {
  let ready = fontsReady.get(font)
  if (ready) return ready
  ready = (async () => {
    if (typeof FontFace === 'undefined' || typeof document === 'undefined') return false
    try {
      const [regular, bold] = FONT_FILES[font]
      const faces = [
        new FontFace(family(font, false), `url(${regular})`),
        new FontFace(family(font, true), `url(${bold})`),
      ]
      await Promise.all(faces.map((f) => f.load()))
      faces.forEach((f) => document.fonts.add(f))
      return true
    } catch {
      return false
    }
  })()
  fontsReady.set(font, ready)
  return ready
}

function fontOf(font: FrameFont, bold: boolean, size: number) {
  return `${size}px "${family(font, bold)}", sans-serif`
}

/** canvas 로 재는 measure. 서버처럼 100px 로 재서 크기에 비례해 늘립니다. */
export function canvasMeasure(ctx: CanvasRenderingContext2D, font: FrameFont): MeasureFn {
  return (text, bold, size) => {
    if (!text) return 0
    ctx.font = fontOf(font, bold, 100)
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
  const font = frame.font ?? DEFAULT_FRAME_FONT
  const layout = layoutFrame(w, h, frame, canvasMeasure(ctx, font))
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
    ctx.font = fontOf(font, t.bold, t.size)
    ctx.fillStyle = t.secondary ? colors.secondary : colors.text
    ctx.textAlign = t.align
    ctx.fillText(t.text, t.x, t.y)
  }
  ctx.restore()
  return layout
}
