// 전문 보정 미리보기. 움직이는 동안에는 작은 사진으로 빠르게, 멈추면 선명한 크기로 다시 그립니다.

import type { EditGrade } from '../../api/types'
import { GradeSource } from './grade'
import type { GradeRequest, GradeResponse } from './grade.worker'

const DRAFT_MAX = 800
const SETTLE_MS = 150

type Pixels = Uint8ClampedArray<ArrayBuffer>

/** 보정 계산 하나를 맡는 스레드. 워커를 못 쓰는 환경에서는 그 자리에서 계산합니다. */
class GradeThread {
  private worker: Worker | null = null
  private local: { source: GradeSource; size: number } | null = null
  private image: ImageData | null = null
  private pending = new Map<number, { grade: EditGrade; done: (data: Pixels) => void }>()
  private nextId = 1

  constructor() {
    try {
      const worker = new Worker(new URL('./grade.worker.ts', import.meta.url), { type: 'module' })
      worker.onmessage = ({ data }: MessageEvent<GradeResponse>) => {
        this.pending.get(data.id)?.done(data.data)
        this.pending.delete(data.id)
      }
      worker.onerror = () => {
        this.worker?.terminate()
        this.worker = null
        for (const { grade, done } of this.pending.values()) done(this.runHere(grade))
        this.pending.clear()
      }
      this.worker = worker
    } catch {
      this.worker = null
    }
  }

  setSource(image: ImageData) {
    this.image = image
    this.local = null
    this.worker?.postMessage({
      type: 'source',
      data: image.data as Pixels,
      width: image.width,
      height: image.height,
    } satisfies GradeRequest)
  }

  run(grade: EditGrade): Promise<Pixels> {
    const { worker } = this
    if (!worker) return Promise.resolve(this.runHere(grade))
    return new Promise((done) => {
      const id = this.nextId++
      this.pending.set(id, { grade, done })
      worker.postMessage({ type: 'grade', id, grade } satisfies GradeRequest)
    })
  }

  close() {
    this.worker?.terminate()
    this.pending.clear()
  }

  private runHere(grade: EditGrade): Pixels {
    const image = this.image!
    this.local ??= {
      source: new GradeSource(image.data, image.width, image.height),
      size: image.data.length,
    }
    const out = new Uint8ClampedArray(this.local.size)
    this.local.source.apply(grade, out)
    return out
  }
}

/** 한 크기의 사진. 계산 중에 값이 또 바뀌면 중간 값은 건너뛰고 마지막 값만 계산합니다. */
class Layer {
  private thread = new GradeThread()
  private busy = false
  private wanted: EditGrade | null = null
  private version = 0
  private size = { width: 0, height: 0 }
  private paint: (image: ImageData) => void

  constructor(paint: (image: ImageData) => void) {
    this.paint = paint
  }

  setSource(image: ImageData) {
    this.version++
    this.size = { width: image.width, height: image.height }
    this.thread.setSource(image)
  }

  request(grade: EditGrade) {
    this.wanted = grade
    if (!this.busy) void this.pump()
  }

  /** 계산 중인 결과를 그리지 않게 합니다. */
  cancel() {
    this.version++
    this.wanted = null
  }

  close() {
    this.cancel()
    this.thread.close()
  }

  private async pump() {
    this.busy = true
    while (this.wanted) {
      const grade = this.wanted
      this.wanted = null
      const { version } = this
      const { width, height } = this.size
      const data = await this.thread.run(grade)
      if (version === this.version) this.paint(new ImageData(data, width, height))
    }
    this.busy = false
  }
}

export class GradePreview {
  private draft: Layer
  private full: Layer
  private timer: ReturnType<typeof setTimeout> | undefined
  private small = document.createElement('canvas')
  private sameSize = false
  private ready = false

  constructor(target: () => HTMLCanvasElement | null) {
    this.full = new Layer((image) => {
      // 늦게 끝난 작은 그림이 선명한 그림을 덮지 않게 합니다.
      this.draft.cancel()
      target()?.getContext('2d')?.putImageData(image, 0, 0)
    })
    this.draft = new Layer((image) => {
      const canvas = target()
      const ctx = canvas?.getContext('2d')
      if (!canvas || !ctx) return
      this.small.width = image.width
      this.small.height = image.height
      this.small.getContext('2d')?.putImageData(image, 0, 0)
      ctx.imageSmoothingQuality = 'high'
      ctx.clearRect(0, 0, canvas.width, canvas.height)
      ctx.drawImage(this.small, 0, 0, canvas.width, canvas.height)
    })
  }

  /** 회전·자르기까지 그린 사진을 받습니다. 읽을 수 없으면 false 입니다. */
  setSource(canvas: HTMLCanvasElement): boolean {
    this.ready = false
    const ctx = canvas.getContext('2d')
    if (!ctx) return false
    const scale = Math.min(1, DRAFT_MAX / Math.max(canvas.width, canvas.height))
    this.sameSize = scale === 1
    this.full.setSource(ctx.getImageData(0, 0, canvas.width, canvas.height))
    if (this.sameSize) {
      this.ready = true
      return true
    }
    const small = document.createElement('canvas')
    small.width = Math.max(1, Math.round(canvas.width * scale))
    small.height = Math.max(1, Math.round(canvas.height * scale))
    const sctx = small.getContext('2d')
    if (!sctx) return false
    sctx.imageSmoothingQuality = 'high'
    sctx.drawImage(canvas, 0, 0, small.width, small.height)
    this.draft.setSource(sctx.getImageData(0, 0, small.width, small.height))
    this.ready = true
    return true
  }

  /** sharp 면 흐릿한 중간 그림 없이 선명한 크기로만 그립니다 (리터치처럼 사진만 바뀔 때). */
  render(grade: EditGrade, sharp = false) {
    if (!this.ready) return
    clearTimeout(this.timer)
    this.full.cancel()
    if (this.sameSize || sharp) {
      this.full.request(grade)
      return
    }
    this.draft.request(grade)
    this.timer = setTimeout(() => {
      this.full.request(grade)
    }, SETTLE_MS)
  }

  stop() {
    clearTimeout(this.timer)
    this.draft.cancel()
    this.full.cancel()
  }

  close() {
    clearTimeout(this.timer)
    this.draft.close()
    this.full.close()
  }
}
