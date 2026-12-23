// 리터치 브러시 계산: 잡티 지우기(heal), 복제 도장(clone), 피부 부드럽게(smooth).
// 계산식은 서버(backend/internal/imageedit/retouch.go)와 똑같아야 미리보기와 저장본이 같습니다.
// 두 쪽 테스트가 imageedit/testdata/retouch.json 의 같은 정답을 확인합니다.

import type { RetouchStroke } from '../../api/types'
import { boxBlur, smooth } from './grade'

export type Point = [number, number]

export interface Pixels {
  data: Uint8ClampedArray
  w: number
  h: number
}

export interface Rect {
  x: number
  y: number
  w: number
  h: number
}

export const MAX_STROKES = 1000
export const MAX_STROKE_POINTS = 500
const MAX_TOTAL_POINTS = 20000

const HEAL_CORE = 0.7
const CLONE_CORE = 0.5
const SMOOTH_CORE = 0.3
const HEAL_RING = 1.15
const HEAL_PATCH = 0.12
const HEAL_CELL = 1 / 6
const SMOOTH_FINE = 0.03
const SMOOTH_WIDE = 0.5
const SMOOTH_EDGE = 0.004

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))
const to8 = (v: number) => (v <= 0 ? 0 : v >= 255 ? 255 : Math.floor(v + 0.5))

function segmentDistance(x: number, y: number, p: Point, q: Point) {
  const dx = q[0] - p[0]
  const dy = q[1] - p[1]
  const l = dx * dx + dy * dy
  const t = l > 0 ? clamp(((x - p[0]) * dx + (y - p[1]) * dy) / l, 0, 1) : 0
  const ex = x - p[0] - t * dx
  const ey = y - p[1] - t * dy
  return Math.sqrt(ex * ex + ey * ey)
}

/** 획이 닿는 사각형과, 획 중심선까지의 거리 */
class Brush {
  readonly r: number
  readonly pts: Point[]
  readonly x: number
  readonly y: number
  readonly w: number
  readonly h: number

  constructor(s: Pick<RetouchStroke, 'points' | 'radius'>, w: number, h: number) {
    const r = (this.r = Math.max(0.75, s.radius * Math.max(w, h)))
    this.pts = s.points.map(([x, y]) => [x * w, y * h])
    const xs = this.pts.map((p) => p[0])
    const ys = this.pts.map((p) => p[1])
    this.x = Math.max(0, Math.floor(Math.min(...xs) - r))
    this.y = Math.max(0, Math.floor(Math.min(...ys) - r))
    this.w = Math.min(w, Math.ceil(Math.max(...xs) + r)) - this.x
    this.h = Math.min(h, Math.ceil(Math.max(...ys) + r)) - this.y
  }

  private get segments() {
    return Math.max(1, this.pts.length - 1)
  }

  private segment(i: number): [Point, Point] {
    return [this.pts[i], this.pts[Math.min(i + 1, this.pts.length - 1)]]
  }

  /** 사각형 안 픽셀마다 중심선까지의 거리. 반지름보다 멀면 반지름 값입니다. */
  distances(): Float32Array {
    const { r, x: x0, y: y0, w, h } = this
    const dist = new Float32Array(w * h).fill(r)
    for (let i = 0; i < this.segments; i++) {
      const [p, q] = this.segment(i)
      const xa = Math.max(x0, Math.floor(Math.min(p[0], q[0]) - r))
      const xb = Math.min(x0 + w, Math.ceil(Math.max(p[0], q[0]) + r))
      const ya = Math.max(y0, Math.floor(Math.min(p[1], q[1]) - r))
      const yb = Math.min(y0 + h, Math.ceil(Math.max(p[1], q[1]) + r))
      for (let y = ya; y < yb; y++) {
        const row = (y - y0) * w - x0
        for (let x = xa; x < xb; x++) {
          const d = segmentDistance(x + 0.5, y + 0.5, p, q)
          if (d < dist[row + x]) dist[row + x] = d
        }
      }
    }
    return dist
  }

  distance(x: number, y: number) {
    let d = Infinity
    for (let i = 0; i < this.segments; i++) {
      const [p, q] = this.segment(i)
      d = Math.min(d, segmentDistance(x, y, p, q))
    }
    return d
  }

  alpha(d: number, core: number) {
    return 1 - smooth((d / this.r - core) / (1 - core))
  }

  /** 획을 따라 반지름 절반 간격으로 놓은 점들 */
  walk(): Point[] {
    const out: Point[] = [this.pts[0]]
    for (let i = 0; i < this.pts.length - 1; i++) {
      const [p, q] = this.segment(i)
      const n = Math.ceil(Math.hypot(q[0] - p[0], q[1] - p[1]) / (this.r / 2))
      for (let k = 1; k <= n; k++) {
        const t = k / n
        out.push([p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t])
      }
    }
    return out
  }

  /** 획 바로 바깥 테두리의 점들 (사진 안쪽만) */
  ring(w: number, h: number): Point[] {
    const ringR = this.r * HEAL_RING
    const out: Point[] = []
    for (const p of this.walk()) {
      for (let k = 0; k < 16; k++) {
        const angle = (k * Math.PI) / 8
        const x = p[0] + Math.cos(angle) * ringR
        const y = p[1] + Math.sin(angle) * ringR
        if (x < 0 || y < 0 || x >= w || y >= h || this.distance(x, y) < ringR * 0.99) continue
        out.push([x, y])
      }
    }
    return out
  }

  get patch() {
    return Math.floor(this.r * HEAL_PATCH + 0.5)
  }
}

/** (x, y) 둘레 정사각형의 평균 색 (0~255). 사진 밖은 가장자리 픽셀로 보고, step 이 크면 띄엄띄엄 봅니다. */
function patchMean({ data, w, h }: Pixels, x: number, y: number, half: number, step = 1) {
  let r = 0
  let g = 0
  let b = 0
  let n = 0
  for (let j = -half; j <= half; j += step) {
    const row = clamp(y + j, 0, h - 1) * w
    for (let i = -half; i <= half; i += step) {
      const o = (row + clamp(x + i, 0, w - 1)) * 4
      r += data[o]
      g += data[o + 1]
      b += data[o + 2]
      n++
    }
  }
  return [r / n, g / n, b / n]
}

/** 가까운 테두리 값을 거리 제곱에 반비례하게 섞습니다. */
function blendRing(ring: Point[], diff: number[][], soft: number, x: number, y: number) {
  const out = [0, 0, 0]
  let total = 0
  for (let j = 0; j < ring.length; j++) {
    const dx = x - ring[j][0]
    const dy = y - ring[j][1]
    const k = 1 / (dx * dx + dy * dy + soft)
    total += k
    for (let c = 0; c < 3; c++) out[c] += k * diff[j][c]
  }
  if (total > 0) for (let c = 0; c < 3; c++) out[c] /= total
  return out
}

/** 가져온 픽셀에 더할 색. 듬성한 격자에서만 계산하고 사이는 이어 읽습니다. */
function healTone(img: Pixels, b: Brush, ox: number, oy: number) {
  const cell = b.r * HEAL_CELL
  const gw = Math.ceil(b.w / cell) + 1
  const gh = Math.ceil(b.h / cell) + 1
  const soft = b.r * b.r * 0.0025
  const ring = b.ring(img.w, img.h)
  const diff = ring.map(([x, y]) => {
    const ix = Math.floor(x)
    const iy = Math.floor(y)
    const d = patchMean(img, ix, iy, b.patch)
    const s = patchMean(img, ix + ox, iy + oy, b.patch)
    return [d[0] - s[0], d[1] - s[1], d[2] - s[2]]
  })
  const nodes: number[][] = []
  const node = (gx: number, gy: number) =>
    (nodes[gy * gw + gx] ??= blendRing(ring, diff, soft, b.x + gx * cell, b.y + gy * cell))
  return (x: number, y: number, out: number[]) => {
    const fx = (x - b.x) / cell
    const fy = (y - b.y) / cell
    const gx = Math.min(gw - 2, Math.floor(fx))
    const gy = Math.min(gh - 2, Math.floor(fy))
    const tx = fx - gx
    const ty = fy - gy
    const n00 = node(gx, gy)
    const n10 = node(gx + 1, gy)
    const n01 = node(gx, gy + 1)
    const n11 = node(gx + 1, gy + 1)
    for (let c = 0; c < 3; c++) {
      out[c] = (n00[c] * (1 - tx) + n10[c] * tx) * (1 - ty) + (n01[c] * (1 - tx) + n11[c] * tx) * ty
    }
  }
}

function copyStroke(
  img: Pixels,
  b: Brush,
  ox: number,
  oy: number,
  strength: number,
  heal: boolean,
) {
  const { data, w, h } = img
  const core = heal ? HEAL_CORE : CLONE_CORE
  const tone = heal ? healTone(img, b, ox, oy) : null
  const dist = b.distances()
  // 가져올 자리와 칠할 자리가 겹쳐도 칠하기 전의 픽셀을 읽도록 먼저 옮겨 둡니다.
  const src = new Uint8ClampedArray(b.w * b.h * 3)
  for (let y = 0, o = 0; y < b.h; y++) {
    const row = clamp(b.y + y + oy, 0, h - 1) * w
    for (let x = 0; x < b.w; x++, o += 3) {
      const i = (row + clamp(b.x + x + ox, 0, w - 1)) * 4
      src[o] = data[i]
      src[o + 1] = data[i + 1]
      src[o + 2] = data[i + 2]
    }
  }
  const add = [0, 0, 0]
  for (let y = 0; y < b.h; y++) {
    for (let x = 0; x < b.w; x++) {
      const i = y * b.w + x
      const a = b.alpha(dist[i], core) * strength
      if (a <= 0) continue
      tone?.(b.x + x + 0.5, b.y + y + 0.5, add)
      const o = ((b.y + y) * w + b.x + x) * 4
      for (let c = 0; c < 3; c++) {
        const v = clamp(src[i * 3 + c] + add[c], 0, 255)
        data[o + c] = to8(data[o + c] + (v - data[o + c]) * a)
      }
    }
  }
}

function smoothStroke({ data, w, h }: Pixels, b: Brush, strength: number) {
  const fine = b.r * SMOOTH_FINE
  const wide = b.r * SMOOTH_WIDE
  const pad = Math.ceil(wide * 4)
  const x0 = Math.max(0, b.x - pad)
  const y0 = Math.max(0, b.y - pad)
  const rw = Math.min(w, b.x + b.w + pad) - x0
  const rh = Math.min(h, b.y + b.h + pad) - y0

  // 결을 지운 그림만 다루므로 큰 브러시에서는 줄여서 계산해도 같습니다.
  const k = Math.max(1, Math.floor(fine / 1.5))
  const pw = Math.floor((rw + k - 1) / k)
  const ph = Math.floor((rh + k - 1) / k)
  const size = pw * ph
  const ch = [new Float32Array(size), new Float32Array(size), new Float32Array(size)]
  for (let py = 0; py < ph; py++) {
    for (let px = 0; px < pw; px++) {
      let r = 0
      let g = 0
      let bl = 0
      let n = 0
      for (let y = y0 + py * k; y < Math.min(y0 + rh, y0 + (py + 1) * k); y++) {
        for (let x = x0 + px * k; x < Math.min(x0 + rw, x0 + (px + 1) * k); x++) {
          const o = (y * w + x) * 4
          r += data[o]
          g += data[o + 1]
          bl += data[o + 2]
          n++
        }
      }
      const i = py * pw + px
      ch[0][i] = r / n / 255
      ch[1][i] = g / n / 255
      ch[2][i] = bl / n / 255
    }
  }
  for (const c of ch) boxBlur(c, pw, ph, fine / k)
  const guide = new Float32Array(size)
  for (let i = 0; i < size; i++) {
    guide[i] = 0.2126 * ch[0][i] + 0.7152 * ch[1][i] + 0.0722 * ch[2][i]
  }
  const sigma = wide / k
  const mean = guide.slice()
  const sq = guide.map((v) => v * v)
  boxBlur(mean, pw, ph, sigma)
  boxBlur(sq, pw, ph, sigma)
  for (const c of ch) {
    const base = c.slice()
    const slope = c.map((v, i) => v * guide[i])
    boxBlur(base, pw, ph, sigma)
    boxBlur(slope, pw, ph, sigma)
    // 밝기를 기준으로 한 직선 맞춤: 결과 = slope · 밝기 + base
    for (let i = 0; i < size; i++) {
      const m = mean[i]
      const s = (slope[i] - m * base[i]) / (Math.max(0, sq[i] - m * m) + SMOOTH_EDGE)
      slope[i] = s
      base[i] -= s * m
    }
    boxBlur(slope, pw, ph, sigma)
    boxBlur(base, pw, ph, sigma)
    for (let i = 0; i < size; i++) c[i] = slope[i] * guide[i] + base[i] - c[i]
  }

  const dist = b.distances()
  for (let y = 0; y < b.h; y++) {
    const fy = Math.max(0, (b.y + y - y0 + 0.5) / k - 0.5)
    const gy = Math.floor(fy)
    const gy1 = Math.min(ph - 1, gy + 1)
    const ty = fy - gy
    for (let x = 0; x < b.w; x++) {
      const a = b.alpha(dist[y * b.w + x], SMOOTH_CORE) * strength
      if (a <= 0) continue
      const fx = Math.max(0, (b.x + x - x0 + 0.5) / k - 0.5)
      const gx = Math.floor(fx)
      const gx1 = Math.min(pw - 1, gx + 1)
      const tx = fx - gx
      const o = ((b.y + y) * w + b.x + x) * 4
      for (let c = 0; c < 3; c++) {
        const p = ch[c]
        const top = p[gy * pw + gx] * (1 - tx) + p[gy * pw + gx1] * tx
        const bottom = p[gy1 * pw + gx] * (1 - tx) + p[gy1 * pw + gx1] * tx
        data[o + c] = to8(data[o + c] + 255 * (top * (1 - ty) + bottom * ty) * a)
      }
    }
  }
}

/** 획이 바꿀 수 있는 사각형. 사진 밖이면 null */
export function strokeRect(s: RetouchStroke, w: number, h: number): Rect | null {
  const b = new Brush(s, w, h)
  return b.w > 0 && b.h > 0 ? { x: b.x, y: b.y, w: b.w, h: b.h } : null
}

/** 획 하나를 제자리에서 적용합니다. */
export function applyStroke(img: Pixels, s: RetouchStroke) {
  const b = new Brush(s, img.w, img.h)
  if (b.w <= 0 || b.h <= 0) return
  if (s.tool === 'smooth') {
    smoothStroke(img, b, s.strength)
    return
  }
  const [dx, dy] = s.offset ?? [0, 0]
  const ox = Math.floor(dx * img.w + 0.5)
  const oy = Math.floor(dy * img.h + 0.5)
  copyStroke(img, b, ox, oy, s.strength, s.tool === 'heal')
}

/** 저장할 좌표 자릿수. 8000px 사진에서도 0.1px 안쪽입니다. */
export const roundRatio = (v: number) => Math.round(v * 1e5) / 1e5

/**
 * 잡티를 덮을 깨끗한 자리를 둘레에서 찾습니다. 테두리 색이 비슷하고, 옮겨 왔을 때
 * 안쪽이 고른(다른 잡티나 눈썹 같은 것이 없는) 자리일수록 좋습니다.
 */
export function findHealOffset(
  img: Pixels,
  stroke: Pick<RetouchStroke, 'points' | 'radius'>,
): Point {
  const { w, h } = img
  const b = new Brush(stroke, w, h)
  const pick = <T>(list: T[], max: number) => {
    const step = Math.max(1, Math.ceil(list.length / max))
    return list.filter((_, i) => i % step === 0)
  }
  const ring = pick(b.ring(w, h), 48)
  const inside: Point[] = pick(b.walk(), 16).flatMap(([x, y]): Point[] => [
    [x, y],
    ...[0, 1, 2, 3, 4, 5].map((k): Point => {
      const angle = (k * Math.PI) / 3
      return [x + Math.cos(angle) * b.r * 0.6, y + Math.sin(angle) * b.r * 0.6]
    }),
  ])
  // 안쪽을 놓치지 않게 테두리보다 조금 넓게 평균 냅니다.
  const half = Math.max(b.patch, Math.floor(b.r * 0.2))
  const soft = b.r * b.r * 0.0025
  // 후보가 많으므로 큰 브러시에서는 픽셀을 건너뛰며 봅니다.
  const look = (x: number, y: number, size: number) =>
    patchMean(img, Math.floor(x), Math.floor(y), size, Math.max(1, Math.floor(size / 4)))
  const around = ring.map(([x, y]) => look(x, y, b.patch))

  let best: Point | null = null
  let bestCost = Infinity
  for (const far of [2.4, 3.2, 4.4, 6, 9]) {
    for (let k = 0; k < 16; k++) {
      const angle = (k * Math.PI) / 8
      const ox = Math.round(Math.cos(angle) * b.r * far)
      const oy = Math.round(Math.sin(angle) * b.r * far)
      const out = ([x, y]: Point) => {
        const m = b.r * 0.4
        return x + ox < m || y + oy < m || x + ox >= w - m || y + oy >= h - m
      }
      if (inside.some(out)) continue

      const there = ring.map(([x, y]) => look(x + ox, y + oy, b.patch))
      const diff = around.map((a, i) => a.map((v, c) => v - there[i][c]))
      const mean = [0, 1, 2].map((c) => diff.reduce((s, d) => s + d[c], 0) / (diff.length || 1))
      let spread = 0
      for (const d of diff) for (let c = 0; c < 3; c++) spread += (d[c] - mean[c]) ** 2
      let rough = 0
      let overlap = 0
      for (const [x, y] of inside) {
        const v = look(x + ox, y + oy, half)
        const flat = blendRing(ring, there, soft, x, y)
        if (ring.length) for (let c = 0; c < 3; c++) rough += (v[c] - flat[c]) ** 2
        // 지우려는 잡티 자신을 다시 가져오지 않게
        if (b.distance(x + ox, y + oy) < b.r * 1.1) overlap++
      }
      const cost =
        Math.sqrt(spread / (diff.length || 1)) +
        1.5 * Math.sqrt(rough / inside.length) +
        0.25 * Math.hypot(...mean) +
        0.3 * far +
        (200 * overlap) / inside.length
      if (cost < bestCost) {
        bestCost = cost
        best = [ox, oy]
      }
    }
  }
  // 둘레에 옮겨 올 자리가 없으면(사진보다 큰 브러시) 가운데 쪽에서 가져옵니다.
  best ??= [w / 2 - b.pts[0][0], h / 2 - b.pts[0][1]]
  return [roundRatio(best[0] / w), roundRatio(best[1] / h)]
}

/**
 * 포인터가 지나간 점을 저장할 만큼 줄입니다 (Ramer-Douglas-Peucker).
 * aspect 는 가로/세로, 허용 오차는 반지름의 5% 입니다.
 */
export function simplifyPath(points: Point[], radius: number, aspect: number): Point[] {
  // 비율 좌표를 긴 변 기준 길이로 바꾸는 배율
  const sx = Math.min(1, aspect)
  const sy = Math.min(1, 1 / aspect)
  const scaled = points.map(([x, y]): Point => [x * sx, y * sy])
  const reduce = (tolerance: number) => {
    const keep = new Set([0, points.length - 1])
    const stack: Point[] = [[0, points.length - 1]]
    for (let top = stack.pop(); top; top = stack.pop()) {
      const [from, to] = top
      let far = 0
      let at = -1
      for (let i = from + 1; i < to; i++) {
        const d = segmentDistance(scaled[i][0], scaled[i][1], scaled[from], scaled[to])
        if (d > far) {
          far = d
          at = i
        }
      }
      if (at > 0 && far > tolerance) {
        keep.add(at)
        stack.push([from, at], [at, to])
      }
    }
    return points.filter((_, i) => keep.has(i))
  }
  let tolerance = radius * 0.05
  let out = reduce(tolerance)
  while (out.length > MAX_STROKE_POINTS) out = reduce((tolerance *= 2))
  const rounded = out.map(([x, y]): Point => [
    roundRatio(clamp(x, 0, 1)),
    roundRatio(clamp(y, 0, 1)),
  ])
  return rounded.filter(
    (p, i) => i === 0 || p[0] !== rounded[i - 1][0] || p[1] !== rounded[i - 1][1],
  )
}

/** 서버가 받는 한도를 넘지 않고 획을 더 그릴 수 있는지 */
export function canAddStroke(strokes: RetouchStroke[]) {
  const total = strokes.reduce((n, s) => n + s.points.length, 0)
  return strokes.length < MAX_STROKES && total + MAX_STROKE_POINTS <= MAX_TOTAL_POINTS
}

/** 화면에 보이는 사진(회전 → 반전 → 자르기)의 0~1 좌표와 원본 좌표를 서로 바꿉니다. */
export interface ViewTransform {
  rotate: number
  flipH: boolean
  crop: { x: number; y: number; width: number; height: number }
}

export function viewToSource([vx, vy]: Point, t: ViewTransform): Point {
  let x = t.crop.x + vx * t.crop.width
  const y = t.crop.y + vy * t.crop.height
  if (t.flipH) x = 1 - x
  switch (t.rotate) {
    case 90:
      return [y, 1 - x]
    case 180:
      return [1 - x, 1 - y]
    case 270:
      return [1 - y, x]
  }
  return [x, y]
}

export function sourceToView([sx, sy]: Point, t: ViewTransform): Point {
  let [x, y] = [sx, sy]
  switch (t.rotate) {
    case 90:
      ;[x, y] = [1 - sy, sx]
      break
    case 180:
      ;[x, y] = [1 - sx, 1 - sy]
      break
    case 270:
      ;[x, y] = [sy, 1 - sx]
      break
  }
  if (t.flipH) x = 1 - x
  return [(x - t.crop.x) / t.crop.width, (y - t.crop.y) / t.crop.height]
}
