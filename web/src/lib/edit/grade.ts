// 전문 보정(노출·톤 영역·곡선·색상별·디테일) 계산식.
// 서버(backend/internal/imageedit/grade.go)를 그대로 옮긴 것이라 둘 중 하나를 바꾸면 다른 쪽도 바꿔야 합니다.
// 두 쪽 테스트가 backend/internal/imageedit/testdata/grade.json 의 같은 정답을 확인합니다.

import type { CurvePoint, EditGrade, MixerColor, MixerShift } from '../../api/types'

export type CurveChannel = 'rgb' | 'r' | 'g' | 'b'
export type GradeSlider = Exclude<keyof EditGrade, 'curves' | 'mixer'>

/** 색상별 조정의 색과 중심 색상 각도 */
export const MIXER_COLORS: Array<{ name: MixerColor; hue: number }> = [
  { name: 'red', hue: 0 },
  { name: 'orange', hue: 30 },
  { name: 'yellow', hue: 60 },
  { name: 'green', hue: 120 },
  { name: 'aqua', hue: 180 },
  { name: 'blue', hue: 240 },
  { name: 'purple', hue: 280 },
  { name: 'magenta', hue: 320 },
]

export const MAX_CURVE_POINTS = 16
/** 노출 1 이 몇 EV 인지 */
export const EXPOSURE_STOPS = 2

const LR = 0.2126
const LG = 0.7152
const LB = 0.0722
const CURVE_STEPS = 4096
const MIXER_HUE_DEG = 20
const KNEE = 0.5
const CLARITY_SIGMA = 0.02
const TEXTURE_SIGMA = 0.003
const SHARPEN_SIGMA = 0.0005
const CLARITY_PLANE = 512
const TEXTURE_PLANE = 2048

const CHANNELS: CurveChannel[] = ['rgb', 'r', 'g', 'b']
export const SLIDER_KEYS: GradeSlider[] = [
  'exposure',
  'highlights',
  'shadows',
  'whites',
  'blacks',
  'tint',
  'vibrance',
  'texture',
  'clarity',
  'sharpness',
  'vignette',
]

const clamp01 = (v: number) => (v < 0 ? 0 : v > 1 ? 1 : v)

export function smooth(t: number) {
  const u = clamp01(t)
  return u * u * (3 - 2 * u)
}

function isIdentity(p: CurvePoint[] | undefined) {
  if (!p || p.length === 0) return true
  return p[0].x === 0 && p[p.length - 1].x === 1 && p.every((q) => q.x === q.y)
}

/** 0 인 값과 직선 곡선을 뺀, 서버로 보낼 값. 바꾼 것이 없으면 null 입니다. */
export function cleanGrade(g: EditGrade): EditGrade | null {
  const n = (v: number) => Math.round(v * 10000) / 10000
  const out: EditGrade = {}
  for (const key of SLIDER_KEYS) {
    const v = n(g[key] ?? 0)
    if (v) out[key] = v
  }
  const curves: NonNullable<EditGrade['curves']> = {}
  for (const ch of CHANNELS) {
    const pts = g.curves?.[ch]
    if (pts && !isIdentity(pts)) curves[ch] = pts.map((p) => ({ x: n(p.x), y: n(p.y) }))
  }
  if (Object.keys(curves).length) out.curves = curves
  const mixer: NonNullable<EditGrade['mixer']> = {}
  for (const { name } of MIXER_COLORS) {
    const m = g.mixer?.[name]
    if (!m) continue
    const shift: MixerShift = {}
    for (const key of ['hue', 'saturation', 'luminance'] as const) {
      const v = n(m[key] ?? 0)
      if (v) shift[key] = v
    }
    if (Object.keys(shift).length) mixer[name] = shift
  }
  if (Object.keys(mixer).length) out.mixer = mixer
  return Object.keys(out).length ? out : null
}

function decodeSRGB(v: number) {
  return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)
}

function encodeSRGB(v: number) {
  return v <= 0.0031308 ? v * 12.92 : 1.055 * Math.pow(v, 1 / 2.4) - 0.055
}

/** 점들을 지나는 단조 3차 곡선(Fritsch–Carlson)의 표. 점 사이에서 출렁이지 않습니다. */
export function curveTable(pts: CurvePoint[] | undefined, steps = CURVE_STEPS): Float64Array {
  const out = new Float64Array(steps + 1)
  if (!pts || pts.length < 2) {
    for (let i = 0; i <= steps; i++) out[i] = i / steps
    return out
  }
  const n = pts.length
  const d: number[] = []
  for (let i = 0; i < n - 1; i++) d.push((pts[i + 1].y - pts[i].y) / (pts[i + 1].x - pts[i].x))
  const m = new Array<number>(n).fill(0)
  m[0] = d[0]
  m[n - 1] = d[n - 2]
  for (let i = 1; i < n - 1; i++) if (d[i - 1] * d[i] > 0) m[i] = (d[i - 1] + d[i]) / 2
  for (let i = 0; i < n - 1; i++) {
    if (d[i] === 0) {
      m[i] = 0
      m[i + 1] = 0
      continue
    }
    const a = m[i] / d[i]
    const b = m[i + 1] / d[i]
    const s = a * a + b * b
    if (s > 9) {
      const k = 3 / Math.sqrt(s)
      m[i] = k * a * d[i]
      m[i + 1] = k * b * d[i]
    }
  }
  let seg = 0
  for (let i = 0; i <= steps; i++) {
    const x = i / steps
    if (x <= pts[0].x) out[i] = pts[0].y
    else if (x >= pts[n - 1].x) out[i] = pts[n - 1].y
    else {
      while (x > pts[seg + 1].x) seg++
      const h = pts[seg + 1].x - pts[seg].x
      const t = (x - pts[seg].x) / h
      const t2 = t * t
      const t3 = t2 * t
      out[i] = clamp01(
        (2 * t3 - 3 * t2 + 1) * pts[seg].y +
          (t3 - 2 * t2 + t) * h * m[seg] +
          (3 * t2 - 2 * t3) * pts[seg + 1].y +
          (t3 - t2) * h * m[seg + 1],
      )
    }
  }
  return out
}

function lookup(t: Float64Array, x: number) {
  const last = t.length - 1
  const p = x * last
  const i = Math.floor(p)
  return i >= last ? t[last] : t[i] + (t[i + 1] - t[i]) * (p - i)
}

function lookupDeg(t: Float64Array, h: number) {
  const i = Math.min(359, Math.floor(h))
  return t[i] + (t[i + 1] - t[i]) * (h - i)
}

/** 픽셀마다 빠르게 적용하려고 미리 계산한 표 */
class Grader {
  /** 마지막 point() 결과 (픽셀마다 배열을 새로 만들지 않으려고 돌려씁니다) */
  r = 0
  g = 0
  b = 0
  private base = [new Float64Array(256), new Float64Array(256), new Float64Array(256)]
  private tone = false
  private hi = 0
  private sh = 0
  private knee = 0
  private curves: Float64Array[] | null = null
  private mix = false
  private hue = new Float64Array(361)
  private sat = new Float64Array(361)
  private lum = new Float64Array(361)
  private vib = new Float64Array(361)
  private vibrance: number

  constructor(g: EditGrade) {
    const tint = g.tint ?? 0
    const highlights = g.highlights ?? 0
    const shadows = g.shadows ?? 0
    this.vibrance = g.vibrance ?? 0

    // 틴트는 회색의 밝기가 그대로이게 나눠 줍니다.
    const rb = 1 + 0.1 * tint
    const gr = 1 - 0.2 * tint
    const norm = (LR + LB) * rb + LG * gr
    const ev = Math.pow(2, EXPOSURE_STOPS * (g.exposure ?? 0))
    const lo = -0.1 * (g.blacks ?? 0)
    const hi = 1 - 0.15 * (g.whites ?? 0)
    ;[rb / norm, gr / norm, rb / norm].forEach((gain, c) => {
      const k = gain * ev
      for (let v = 0; v < 256; v++) {
        let x = v / 255
        if (k !== 1) x = encodeSRGB(decodeSRGB(x) * k)
        this.base[c][v] = Math.max(0, (x - lo) / (hi - lo))
      }
    })

    if (highlights || shadows) {
      this.tone = true
      this.hi = (highlights > 0 ? 0.9 : 2) * highlights
      this.sh = (shadows < 0 ? 0.9 : 2) * shadows
      const white = LR * this.base[0][255] + LG * this.base[1][255] + LB * this.base[2][255]
      if (highlights < 0 && white > 1) {
        this.knee = -highlights * (1 / (1 - KNEE) - 1 / (white - KNEE))
      }
    }

    const c = g.curves
    if (c && !CHANNELS.every((ch) => isIdentity(c[ch]))) {
      const master = curveTable(c.rgb)
      this.curves = [c.r, c.g, c.b].map((pts) => {
        const t = curveTable(pts)
        return master.map((v) => lookup(t, v))
      })
    }

    const mixer = g.mixer ?? {}
    this.mix =
      this.vibrance !== 0 ||
      Object.values(mixer).some((m) => m && (m.hue || m.saturation || m.luminance))
    if (this.mix) {
      for (let d = 0; d <= 360; d++) {
        const [i, j, t] = mixerWeights(d % 360)
        const a = mixer[MIXER_COLORS[i].name] ?? {}
        const b = mixer[MIXER_COLORS[j].name] ?? {}
        const lerp = (x = 0, y = 0) => x * (1 - t) + y * t
        this.hue[d] = MIXER_HUE_DEG * lerp(a.hue, b.hue)
        this.sat[d] = 1 + lerp(a.saturation, b.saturation)
        this.lum[d] = lerp(a.luminance, b.luminance)
        const skin =
          MIXER_COLORS[i].name === 'orange' ? 1 - t : MIXER_COLORS[j].name === 'orange' ? t : 0
        this.vib[d] = 1 - 0.5 * skin
      }
    }
  }

  /** 한 픽셀(0~255)에 디테일을 뺀 보정을 적용합니다. 결과(0~1)는 r, g, b 에 둡니다. */
  point(r8: number, g8: number, b8: number) {
    let r = this.base[0][r8]
    let g = this.base[1][g8]
    let b = this.base[2][b8]
    if (this.tone) {
      const l = LR * r + LG * g + LB * b
      if (l > 1e-5) {
        const k = this.toneMap(l) / l
        r *= k
        g *= k
        b *= k
      }
    }
    r = clamp01(r)
    g = clamp01(g)
    b = clamp01(b)
    if (this.curves) {
      r = lookup(this.curves[0], r)
      g = lookup(this.curves[1], g)
      b = lookup(this.curves[2], b)
    }
    this.r = r
    this.g = g
    this.b = b
    if (this.mix) this.mixColor(r, g, b)
  }

  private toneMap(v: number) {
    let l = v
    if (this.knee > 0 && l > KNEE) l = KNEE + (l - KNEE) / (1 + this.knee * (l - KNEE))
    if (l >= 1) return l
    const u = 1 - l
    return l + this.sh * l * u * u * u + this.hi * l * l * l * u
  }

  private mixColor(r: number, g: number, b: number) {
    const mx = Math.max(r, g, b)
    const mn = Math.min(r, g, b)
    const c = mx - mn
    if (c < 1e-6) return
    let h: number
    if (mx === r) {
      h = (g - b) / c
      if (h < 0) h += 6
    } else if (mx === g) h = (b - r) / c + 2
    else h = (r - g) / c + 4
    h *= 60
    const l = LR * r + LG * g + LB * b

    const shift = lookupDeg(this.hue, h)
    if (shift !== 0) {
      let t = h + shift
      if (t < 0) t += 360
      else if (t >= 360) t -= 360
      t /= 60
      const x = mn + c * (1 - Math.abs((t % 2) - 1))
      const top = mn + c
      const sector = Math.floor(t)
      r = sector === 0 || sector >= 5 ? top : sector === 1 || sector === 4 ? x : mn
      g = sector === 1 || sector === 2 ? top : sector === 0 || sector === 3 ? x : mn
      b = sector === 3 || sector === 4 ? top : sector === 2 || sector >= 5 ? x : mn
      // 색상만 바꾸고 밝기는 그대로 둡니다.
      const d = l - (LR * r + LG * g + LB * b)
      r += d
      g += d
      b += d
    }
    let s = lookupDeg(this.sat, h)
    if (this.vibrance !== 0) {
      const pale = 1 - c / mx
      s *=
        this.vibrance > 0
          ? 1 + this.vibrance * pale * lookupDeg(this.vib, h)
          : 1 + this.vibrance * (0.4 + 0.6 * pale)
    }
    const d = l + lookupDeg(this.lum, h) * smooth(c / 0.1) * l * (1 - l)
    this.r = clamp01(d + (r - l) * s)
    this.g = clamp01(d + (g - l) * s)
    this.b = clamp01(d + (b - l) * s)
  }
}

function mixerWeights(h: number): [number, number, number] {
  let i = MIXER_COLORS.length - 1
  while (i > 0 && MIXER_COLORS[i].hue > h) i--
  const j = (i + 1) % MIXER_COLORS.length
  const end = j === 0 ? 360 : MIXER_COLORS[j].hue
  return [i, j, smooth((h - MIXER_COLORS[i].hue) / (end - MIXER_COLORS[i].hue))]
}

/** 디테일을 뺀 보정을 한 색(0~255)에 적용한 결과(0~1). 테스트와 화면 표시용입니다. */
export function gradePoint(g: EditGrade, rgb: [number, number, number]): [number, number, number] {
  const p = new Grader(g)
  p.point(...rgb)
  return [p.r, p.g, p.b]
}

/** canvas ImageData(RGBA) 에 제자리에서 적용합니다. */
export function gradePixels(data: Uint8ClampedArray, w: number, h: number, g: EditGrade) {
  new GradeSource(data, w, h).apply(g, data)
}

/**
 * 보정할 원본 픽셀. 흐린 밝기 그림은 원본에만 달려 있어서 한 번만 만들어 두고,
 * 슬라이더를 움직이는 동안 다시 씁니다.
 */
export class GradeSource {
  private luma: Float32Array | null = null
  private wide: BlurredLuma | null = null
  private fine: BlurredLuma | null = null
  private soft: Float32Array | null = null
  private data: Uint8ClampedArray
  private w: number
  private h: number

  constructor(data: Uint8ClampedArray, w: number, h: number) {
    this.data = data
    this.w = w
    this.h = h
  }

  /** g 를 적용한 픽셀을 out 에 씁니다. */
  apply(g: EditGrade, out: Uint8ClampedArray) {
    const { data, w, h } = this
    const clarity = g.clarity ?? 0
    const texture = g.texture ?? 0
    const sharpness = g.sharpness ?? 0
    let luma: Float32Array | null = null
    if (clarity || texture || sharpness > 0) {
      luma = this.luma ??= lumaPlane(data)
      if (clarity) this.wide ??= blurredLuma(luma, w, h, CLARITY_PLANE, CLARITY_SIGMA)
      if (texture) this.fine ??= blurredLuma(luma, w, h, TEXTURE_PLANE, TEXTURE_SIGMA)
      if (sharpness > 0) this.soft ??= gaussBlur(luma, w, h, SHARPEN_SIGMA * Math.max(w, h))
    }
    gradeInto(data, out, w, h, g, luma, {
      wide: clarity ? this.wide : null,
      fine: texture ? this.fine : null,
      soft: sharpness > 0 ? this.soft : null,
    })
  }
}

function gradeInto(
  data: Uint8ClampedArray,
  out: Uint8ClampedArray,
  w: number,
  h: number,
  g: EditGrade,
  luma: Float32Array | null,
  {
    wide,
    fine,
    soft,
  }: { wide: BlurredLuma | null; fine: BlurredLuma | null; soft: Float32Array | null },
) {
  const p = new Grader(g)
  const clarity = g.clarity ?? 0
  const texture = g.texture ?? 0
  const sharpness = g.sharpness ?? 0
  const vignette = g.vignette ?? 0
  const halfW = w / 2
  const halfH = h / 2
  const corner = halfW * halfW + halfH * halfH

  for (let y = 0, i = 0, n = 0; y < h; y++) {
    for (let x = 0; x < w; x++, i += 4, n++) {
      p.point(data[i], data[i + 1], data[i + 2])
      let { r, g: gg, b } = p
      if (luma) {
        const l0 = luma[n]
        let d = 0
        if (wide) {
          // 아주 어둡거나 밝은 곳과 큰 경계(후광)에는 덜 겁니다.
          const l = LR * r + LG * gg + LB * b
          const v = l0 - wide.at(x, y)
          d += ((1.2 * clarity * v) / (1 + 4 * Math.abs(v))) * 4 * l * (1 - l)
        }
        if (fine) {
          // 피부결 같은 작은 차이만 다루고 눈·머리카락 같은 뚜렷한 경계는 지킵니다.
          const v = l0 - fine.at(x, y)
          d += (texture * v) / (1 + 400 * v * v)
        }
        if (soft) {
          const v = l0 - soft[n]
          d += (1.8 * sharpness * v) / (1 + 4 * Math.abs(v))
        }
        r = clamp01(r + d)
        gg = clamp01(gg + d)
        b = clamp01(b + d)
      }
      if (vignette) {
        const dx = x + 0.5 - halfW
        const dy = y + 0.5 - halfH
        const k =
          1 + 0.7 * vignette * smooth((Math.sqrt((dx * dx + dy * dy) / corner) - 0.25) / 0.75)
        r *= k
        gg *= k
        b *= k
      }
      out[i] = r * 255
      out[i + 1] = gg * 255
      out[i + 2] = b * 255
      out[i + 3] = data[i + 3]
    }
  }
}

function lumaPlane(data: Uint8ClampedArray) {
  const out = new Float32Array(data.length / 4)
  for (let i = 0, n = 0; n < out.length; i += 4, n++) {
    out[n] = (LR * data[i] + LG * data[i + 1] + LB * data[i + 2]) / 255
  }
  return out
}

interface BlurredLuma {
  /** 원래 크기의 픽셀 자리 값을 이웃 네 점에서 이어 읽습니다. */
  at(x: number, y: number): number
}

/** 긴 변을 limit 이하로 줄여서 긴 변 x sigma 만큼 흐린 밝기 그림 */
function blurredLuma(
  luma: Float32Array,
  w: number,
  h: number,
  limit: number,
  sigma: number,
): BlurredLuma {
  const scale = Math.min(1, limit / Math.max(w, h))
  const pw = Math.max(1, Math.round(w * scale))
  const ph = Math.max(1, Math.round(h * scale))
  const sum = new Float64Array(pw * ph)
  const count = new Float64Array(pw * ph)
  for (let y = 0, n = 0; y < h; y++) {
    const oy = Math.floor((y * ph) / h) * pw
    for (let x = 0; x < w; x++, n++) {
      const i = oy + Math.floor((x * pw) / w)
      sum[i] += luma[n]
      count[i]++
    }
  }
  const v = Float32Array.from(sum, (s, i) => s / count[i])
  boxBlur(v, pw, ph, sigma * Math.max(pw, ph))
  return {
    at(x: number, y: number) {
      const fx = Math.max(0, ((x + 0.5) * pw) / w - 0.5)
      const fy = Math.max(0, ((y + 0.5) * ph) / h - 0.5)
      const x0 = Math.floor(fx)
      const y0 = Math.floor(fy)
      const x1 = Math.min(pw - 1, x0 + 1)
      const y1 = Math.min(ph - 1, y0 + 1)
      const tx = fx - x0
      const ty = fy - y0
      const a = v[y0 * pw + x0] * (1 - tx) + v[y0 * pw + x1] * tx
      const b = v[y1 * pw + x0] * (1 - tx) + v[y1 * pw + x1] * tx
      return a * (1 - ty) + b * ty
    },
  }
}

/** 상자 흐림 세 번으로 가우시안 흐림을 흉내 냅니다. */
export function boxBlur(v: Float32Array, w: number, h: number, sigma: number) {
  const width = Math.sqrt(4 * sigma * sigma + 1)
  const r = (width - 1) / 2
  const ri = Math.floor(r)
  const frac = r - ri
  const tmp = new Float64Array(Math.max(w, h))
  const line = (start: number, step: number, n: number) => {
    const at = (i: number) => v[start + Math.min(n - 1, Math.max(0, i)) * step]
    let sum = 0
    for (let i = -ri; i <= ri; i++) sum += at(i)
    for (let i = 0; i < n; i++) {
      tmp[i] = (sum + frac * (at(i - ri - 1) + at(i + ri + 1))) / width
      sum += at(i + ri + 1) - at(i - ri)
    }
    for (let i = 0; i < n; i++) v[start + i * step] = tmp[i]
  }
  for (let pass = 0; pass < 3; pass++) {
    for (let y = 0; y < h; y++) line(y * w, 1, w)
    for (let x = 0; x < w; x++) line(x, w, h)
  }
}

function gaussBlur(src: Float32Array, w: number, h: number, sigma: number) {
  const r = Math.max(1, Math.ceil(3 * sigma))
  const k = Float64Array.from({ length: 2 * r + 1 }, (_, i) =>
    Math.exp(-((i - r) ** 2) / (2 * sigma * sigma)),
  )
  const total = k.reduce((a, b) => a + b, 0)
  const side = new Float32Array(src.length)
  const out = new Float32Array(src.length)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      let v = 0
      for (let i = -r; i <= r; i++) v += k[i + r] * src[y * w + Math.min(w - 1, Math.max(0, x + i))]
      side[y * w + x] = v / total
    }
  }
  for (let y = 0; y < h; y++) {
    for (let i = -r; i <= r; i++) {
      const from = Math.min(h - 1, Math.max(0, y + i)) * w
      const c = k[i + r] / total
      for (let x = 0; x < w; x++) out[y * w + x] += c * side[from + x]
    }
  }
  return out
}

/** 밝기 분포. 각 채널 256칸의 픽셀 수와, 끝(0·255)에 붙은 픽셀 비율 */
export interface Histogram {
  r: Uint32Array
  g: Uint32Array
  b: Uint32Array
  luma: Uint32Array
  /** 세 채널이 모두 0 인 비율 / 한 채널이라도 255 인 비율 */
  crushed: number
  blown: number
}

export function histogram(data: Uint8ClampedArray): Histogram {
  const out = {
    r: new Uint32Array(256),
    g: new Uint32Array(256),
    b: new Uint32Array(256),
    luma: new Uint32Array(256),
  }
  let crushed = 0
  let blown = 0
  for (let i = 0; i < data.length; i += 4) {
    const r = data[i]
    const g = data[i + 1]
    const b = data[i + 2]
    out.r[r]++
    out.g[g]++
    out.b[b]++
    out.luma[Math.round(LR * r + LG * g + LB * b)]++
    if (r + g + b === 0) crushed++
    if (r === 255 || g === 255 || b === 255) blown++
  }
  const n = Math.max(1, data.length / 4)
  return { ...out, crushed: crushed / n, blown: blown / n }
}
