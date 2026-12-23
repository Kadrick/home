// 원본 사진에 리터치 획을 입힌 캔버스. 회전·자르기·색 보정은 이 캔버스를 사진 대신 그려서 이어집니다.

import type { RetouchStroke } from '../../api/types'
import { applyStroke, findHealOffset, strokeRect, type Point, type Rect } from './retouch'

/** 리터치할 때 쓰는 사진 크기. iOS 캔버스 한계(약 1,670만 픽셀) 안쪽입니다. */
const MAX_SIDE = 4096
/** 되돌리기용으로 들고 있을 픽셀 양. 넘으면 오래된 것부터 버리고, 필요하면 원본부터 다시 그립니다. */
const MAX_UNDO_BYTES = 128 * 1024 * 1024

type Loaded = CanvasImageSource & { naturalWidth: number; naturalHeight: number }
type Source = HTMLCanvasElement & { naturalWidth: number; naturalHeight: number }

interface Applied {
  stroke: RetouchStroke
  rect: Rect | null
  /** 칠하기 전 픽셀. 버렸으면 null */
  before: Uint8ClampedArray | null
}

export class RetouchLayer {
  readonly canvas: Source
  private ctx: CanvasRenderingContext2D
  private img: Loaded
  private pixels: ImageData
  private applied: Applied[] = []

  private constructor(canvas: Source, ctx: CanvasRenderingContext2D, img: Loaded) {
    this.canvas = canvas
    this.ctx = ctx
    this.img = img
    this.pixels = ctx.getImageData(0, 0, canvas.width, canvas.height)
  }

  /** canvas 를 쓸 수 없으면 null 입니다. */
  static create(img: Loaded): RetouchLayer | null {
    const { naturalWidth: w, naturalHeight: h } = img
    if (!w || !h) return null
    const scale = Math.min(1, MAX_SIDE / Math.max(w, h))
    const canvas = document.createElement('canvas') as Source
    canvas.width = Math.max(1, Math.round(w * scale))
    canvas.height = Math.max(1, Math.round(h * scale))
    // drawEdited 가 사진처럼 다룰 수 있게 크기를 붙여 둡니다.
    canvas.naturalWidth = canvas.width
    canvas.naturalHeight = canvas.height
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    drawBase(ctx, img)
    try {
      return new RetouchLayer(canvas, ctx, img)
    } catch {
      return null
    }
  }

  /** 획 목록과 같은 상태로 맞춥니다. 앞부분이 같으면 달라진 획만 되돌리거나 더 그립니다. */
  sync(strokes: RetouchStroke[]): Source {
    let same = 0
    while (
      same < strokes.length &&
      same < this.applied.length &&
      strokes[same] === this.applied[same].stroke
    ) {
      same++
    }
    if (this.applied.slice(same).some((a) => a.rect && !a.before)) {
      drawBase(this.ctx, this.img)
      this.pixels = this.ctx.getImageData(0, 0, this.canvas.width, this.canvas.height)
      this.applied = []
      same = 0
    }
    while (this.applied.length > same) {
      const { rect, before } = this.applied.pop()!
      if (rect && before) {
        this.write(rect, before)
        this.flush(rect)
      }
    }
    for (const stroke of strokes.slice(same)) this.add(stroke)
    return this.canvas
  }

  healOffset(stroke: Pick<RetouchStroke, 'points' | 'radius'>): Point {
    return findHealOffset(this.image, stroke)
  }

  private get image() {
    return { data: this.pixels.data, w: this.canvas.width, h: this.canvas.height }
  }

  private add(stroke: RetouchStroke) {
    const rect = strokeRect(stroke, this.canvas.width, this.canvas.height)
    const before = rect && this.read(rect)
    applyStroke(this.image, stroke)
    if (rect) this.flush(rect)
    this.applied.push({ stroke, rect, before })
    let held = this.applied.reduce((n, a) => n + (a.before?.length ?? 0), 0)
    for (const a of this.applied) {
      if (held <= MAX_UNDO_BYTES) break
      held -= a.before?.length ?? 0
      a.before = null
    }
  }

  private read({ x, y, w, h }: Rect) {
    const out = new Uint8ClampedArray(w * h * 4)
    const stride = this.canvas.width * 4
    for (let j = 0; j < h; j++) {
      const from = (y + j) * stride + x * 4
      out.set(this.pixels.data.subarray(from, from + w * 4), j * w * 4)
    }
    return out
  }

  private write({ x, y, w, h }: Rect, from: Uint8ClampedArray) {
    const stride = this.canvas.width * 4
    for (let j = 0; j < h; j++) {
      this.pixels.data.set(from.subarray(j * w * 4, (j + 1) * w * 4), (y + j) * stride + x * 4)
    }
  }

  private flush({ x, y, w, h }: Rect) {
    this.ctx.putImageData(this.pixels, 0, 0, x, y, w, h)
  }
}

function drawBase(ctx: CanvasRenderingContext2D, img: Loaded) {
  const { width, height } = ctx.canvas
  ctx.imageSmoothingQuality = 'high'
  ctx.clearRect(0, 0, width, height)
  ctx.drawImage(img, 0, 0, width, height)
}
