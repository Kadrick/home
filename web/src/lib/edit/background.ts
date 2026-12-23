// 인물은 그대로 두고 배경만 정리하는 계산: 거슬리는 것 지우기 → 흐리기 → 튀는 색 누르기 → 밝기.
// 서버(backend/internal/imageedit/background.go)와 식이 같아야 미리보기와 저장본이 같습니다.
// 두 쪽 테스트가 testdata/background.json 의 같은 정답을 확인합니다.

import type { EditBackground } from '../../api/types'
import { boxBlur, smooth } from './grade'
import type { Pixels, Point } from './retouch'

export type BackgroundValues = Omit<EditBackground, 'mask'>

const PLANE = 1024
const FILL_SIGMA = 0.006
const BLUR_SIGMA = 0.05
const BLUR_RAMP = 5
const HOLE_GAIN = 4
const MUTE_BASE = 0.4
const MUTE_VIVID = 0.4
const BRIGHT_GAIN = 0.8

/** 마스크 브러시에서 온전히 칠해지는 안쪽 비율 */
const BRUSH_CORE = 0.7

/**
 * 사진 전체를 덮는 마스크. 픽셀마다 [인물, 지울 자리, 0, 255] 이라 그대로 PNG 로 저장합니다.
 * 고칠 때는 늘 새로 만들어서, 같은 객체면 내용도 같습니다.
 */
export type Mask = Pixels

export type MaskTool = 'subject' | 'background' | 'erase'

export interface MaskStroke {
  tool: MaskTool
  /** 원본 좌표 0~1 */
  points: Point[]
  /** 브러시 반지름 / 긴 변 */
  radius: number
}

export function emptyMask(w: number, h: number): Mask {
  const data = new Uint8ClampedArray(w * h * 4)
  for (let i = 3; i < data.length; i += 4) data[i] = 255
  return { data, w, h }
}

/** 브러시로 칠한 새 마스크. 인물로·배경으로 칠한 곳은 지울 자리에서 빠집니다. */
export function paintMask(mask: Mask, stroke: MaskStroke): Mask {
  const { w, h } = mask
  const data = mask.data.slice()
  const r = Math.max(0.75, stroke.radius * Math.max(w, h))
  const at = stroke.points.map(([x, y]): Point => [x * w - 0.5, y * h - 0.5])
  const lines = at.length === 1 ? [[at[0], at[0]]] : at.slice(1).map((p, i) => [at[i], p])
  const cover = new Float32Array(w * h)
  for (const [[ax, ay], [bx, by]] of lines) {
    const dx = bx - ax
    const dy = by - ay
    const len = dx * dx + dy * dy
    const x0 = Math.max(0, Math.ceil(Math.min(ax, bx) - r))
    const x1 = Math.min(w - 1, Math.floor(Math.max(ax, bx) + r))
    const y0 = Math.max(0, Math.ceil(Math.min(ay, by) - r))
    const y1 = Math.min(h - 1, Math.floor(Math.max(ay, by) + r))
    for (let y = y0; y <= y1; y++) {
      for (let x = x0; x <= x1; x++) {
        const t = len ? Math.min(1, Math.max(0, ((x - ax) * dx + (y - ay) * dy) / len)) : 0
        const d = Math.hypot(x - ax - t * dx, y - ay - t * dy) / r
        const k = 1 - smooth((d - BRUSH_CORE) / (1 - BRUSH_CORE))
        if (k > cover[y * w + x]) cover[y * w + x] = k
      }
    }
  }
  for (let i = 0, o = 0; i < cover.length; i++, o += 4) {
    const k = cover[i]
    if (k === 0) continue
    if (stroke.tool === 'erase') {
      data[o + 1] = Math.max(data[o + 1], 255 * k)
    } else {
      data[o] = stroke.tool === 'subject' ? Math.max(data[o], 255 * k) : data[o] * (1 - k)
      data[o + 1] *= 1 - k
    }
  }
  return { data, w, h }
}

/** 마스크에 인물과 지울 자리가 있는지. 희미하게 잡힌 점 몇 개는 인물로 보지 않습니다. */
export function maskParts({ data, w, h }: Mask) {
  let subject = 0
  let erase = false
  for (let o = 0; o < data.length; o += 4) {
    if (data[o] > 127) subject++
    if (data[o + 1] > 0) erase = true
  }
  return { subject: subject > (w * h) / 2000, erase }
}

type Planes = [Float32Array, Float32Array, Float32Array]

/** 작은 그림을 n 칸으로 늘려 읽을 때 칸마다 볼 이웃 두 점과 섞는 비율 */
function steps(size: number, n: number) {
  const lo = new Int32Array(n)
  const hi = new Int32Array(n)
  const t = new Float64Array(n)
  for (let i = 0; i < n; i++) {
    const f = Math.max(0, ((i + 0.5) * size) / n - 0.5)
    lo[i] = Math.floor(f)
    hi[i] = Math.min(size - 1, lo[i] + 1)
    t[i] = f - lo[i]
  }
  return { lo, hi, t }
}

/** pw x ph 그림을 w x h 자리에서 이어 읽는 함수. 채널이 섞인 배열은 stride 와 channel 로 고릅니다. */
class Sampler {
  private x: ReturnType<typeof steps>
  private y: ReturnType<typeof steps>
  private pw: number

  constructor(pw: number, ph: number, w: number, h: number) {
    this.pw = pw
    this.x = steps(pw, w)
    this.y = steps(ph, h)
  }

  at(v: ArrayLike<number>, x: number, y: number, stride = 1, channel = 0) {
    const x0 = this.x.lo[x] * stride + channel
    const x1 = this.x.hi[x] * stride + channel
    const tx = this.x.t[x]
    const ty = this.y.t[y]
    const r0 = this.y.lo[y] * this.pw * stride
    const r1 = this.y.hi[y] * this.pw * stride
    const a = v[r0 + x0] * (1 - tx) + v[r0 + x1] * tx
    const b = v[r1 + x0] * (1 - tx) + v[r1 + x1] * tx
    return a * (1 - ty) + b * ty
  }
}

/** 사진 한 장의 배경 계산. 마스크나 값만 바뀌면 앞 단계는 다시 계산하지 않습니다. */
export class BackgroundSource {
  private img: Pixels
  private small: { color: Planes; w: number; h: number } | null = null
  private filled: { mask: Mask; color: Planes } | null = null
  private blurred: { from: Planes; blur: number; color: Planes } | null = null

  constructor(img: Pixels) {
    this.img = img
  }

  /** 결과를 out 에 씁니다. out 은 사진 픽셀 자신이어도 됩니다. */
  apply(mask: Mask, values: BackgroundValues, out: Uint8ClampedArray) {
    const { data, w, h } = this.img
    const { w: pw, h: ph } = (this.small ??= shrink(this.img))
    const fill = this.fill(mask)
    const soft = this.blur(fill, values.blur)
    const mix = Math.min(1, values.blur * BLUR_RAMP)
    const mute = Math.max(0, values.mute)
    const lift = Math.max(0, values.brightness) * BRIGHT_GAIN
    const dim = 1 + Math.min(0, values.brightness) * BRIGHT_GAIN

    const maskAt = new Sampler(mask.w, mask.h, w, h)
    const planeAt = new Sampler(pw, ph, w, h)
    const v = [0, 0, 0]
    for (let y = 0, o = 0; y < h; y++) {
      for (let x = 0; x < w; x++, o += 4) {
        out[o + 3] = data[o + 3]
        const keep = maskAt.at(mask.data, x, y, 4) / 255
        if (keep >= 1) {
          out[o] = data[o]
          out[o + 1] = data[o + 1]
          out[o + 2] = data[o + 2]
          continue
        }
        const gone = mix < 1 ? maskAt.at(mask.data, x, y, 4, 1) / 255 : 0
        for (let c = 0; c < 3; c++) {
          v[c] = data[o + c] / 255
          if (gone > 0) v[c] += (planeAt.at(fill[c], x, y) - v[c]) * gone
          if (mix > 0) v[c] += (planeAt.at(soft[c], x, y) - v[c]) * mix
        }
        if (mute > 0) {
          const chroma = Math.max(v[0], v[1], v[2]) - Math.min(v[0], v[1], v[2])
          const k = 1 - mute * (MUTE_BASE + (1 - MUTE_BASE) * smooth(chroma / MUTE_VIVID))
          const l = 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2]
          for (let c = 0; c < 3; c++) v[c] = l + (v[c] - l) * k
        }
        for (let c = 0; c < 3; c++) {
          const b = 255 * (v[c] + (1 - v[c]) * lift) * dim
          out[o + c] = b + (data[o + c] - b) * keep
        }
      }
    }
  }

  private fill(mask: Mask): Planes {
    if (this.filled?.mask === mask) return this.filled.color
    const { color: base, w, h } = this.small!
    const color = base.map((p) => p.slice()) as Planes
    const at = new Sampler(mask.w, mask.h, w, h)
    const weight = new Float32Array(w * h)
    for (let y = 0, i = 0; y < h; y++) {
      for (let x = 0; x < w; x++, i++) {
        const subject = at.at(mask.data, x, y, 4) / 255
        const erase = at.at(mask.data, x, y, 4, 1) / 255
        weight[i] = Math.max(0, 1 - HOLE_GAIN * subject) * Math.max(0, 1 - HOLE_GAIN * erase)
      }
    }
    fillHoles(color, weight, w, h)
    // 채운 자리는 이음매가 보이지 않게 한 번 고릅니다.
    for (const p of color) {
      const soft = p.slice()
      boxBlur(soft, w, h, FILL_SIGMA * Math.max(w, h))
      for (let i = 0; i < p.length; i++) p[i] = p[i] * weight[i] + soft[i] * (1 - weight[i])
    }
    this.filled = { mask, color }
    return color
  }

  private blur(from: Planes, blur: number): Planes {
    if (blur <= 0) return from
    if (this.blurred?.from === from && this.blurred.blur === blur) return this.blurred.color
    const { w, h } = this.small!
    const color = from.map((p) => p.slice()) as Planes
    for (const p of color) boxBlur(p, w, h, BLUR_SIGMA * blur ** 1.5 * Math.max(w, h))
    this.blurred = { from, blur, color }
    return color
  }
}

/** 긴 변 PLANE 까지 줄인 사진 (0~1, 채널별) */
function shrink({ data, w, h }: Pixels) {
  const scale = Math.min(1, PLANE / Math.max(w, h))
  const pw = Math.max(1, Math.round(w * scale))
  const ph = Math.max(1, Math.round(h * scale))
  const sum = new Float64Array(pw * ph * 3)
  const count = new Uint32Array(pw * ph)
  const col = Int32Array.from({ length: w }, (_, x) => Math.floor((x * pw) / w))
  for (let y = 0, o = 0; y < h; y++) {
    const row = Math.floor((y * ph) / h) * pw
    for (let x = 0; x < w; x++, o += 4) {
      const i = row + col[x]
      sum[i * 3] += data[o]
      sum[i * 3 + 1] += data[o + 1]
      sum[i * 3 + 2] += data[o + 2]
      count[i]++
    }
  }
  const color = [0, 1, 2].map((c) =>
    Float32Array.from(count, (n, i) => sum[i * 3 + c] / n / 255),
  ) as Planes
  return { color, w: pw, h: ph }
}

/** 믿을 정도가 0 인 자리를 둘레 색으로 메웁니다. 절반씩 줄이며 아는 색만 평균 내고 다시 키웁니다. */
function fillHoles(color: Planes, weight: Float32Array, w: number, h: number) {
  if (w === 1 && h === 1) return
  const hw = (w + 1) >> 1
  const hh = (h + 1) >> 1
  const small = color.map(() => new Float32Array(hw * hh)) as Planes
  const sw = new Float32Array(hw * hh)
  for (let y = 0; y < hh; y++) {
    for (let x = 0; x < hw; x++) {
      let [r, g, b, total] = [0, 0, 0, 0]
      for (let j = y * 2; j < Math.min(h, y * 2 + 2); j++) {
        for (let i = x * 2; i < Math.min(w, x * 2 + 2); i++) {
          const n = j * w + i
          const k = weight[n]
          total += k
          r += k * color[0][n]
          g += k * color[1][n]
          b += k * color[2][n]
        }
      }
      if (total > 0) {
        const n = y * hw + x
        small[0][n] = r / total
        small[1][n] = g / total
        small[2][n] = b / total
        sw[n] = Math.min(1, total)
      }
    }
  }
  fillHoles(small, sw, hw, hh)
  const at = new Sampler(hw, hh, w, h)
  for (let y = 0, i = 0; y < h; y++) {
    for (let x = 0; x < w; x++, i++) {
      const k = weight[i]
      if (k >= 1) continue
      for (let c = 0; c < 3; c++) color[c][i] = color[c][i] * k + at.at(small[c], x, y) * (1 - k)
    }
  }
}
