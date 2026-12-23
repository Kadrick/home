// 배경 정리 미리보기. 칠하거나 값을 바꾸는 동안에는 작은 사진으로 빠르게 보여 주고, 멈추면 선명하게 다시 계산합니다.
// 결과는 회전·자르기 전의 사진 전체라서, 화면은 이것을 사진 대신 그리면 됩니다.

import { BackgroundSource, type BackgroundValues, type Mask } from './background'
import type { BackgroundRequest, BackgroundResponse } from './background.worker'
import { loadedCanvas, type Loaded, type LoadedCanvas } from './render'
import type { Pixels } from './retouch'

const DRAFT_MAX = 800
const SETTLE_MS = 180

type Bytes = Uint8ClampedArray<ArrayBuffer>

interface Job {
  mask: Mask
  values: BackgroundValues
}

/** 한 크기의 사진을 맡는 스레드. 계산 중에 또 바뀌면 중간 것은 건너뛰고 마지막 것만 계산합니다. */
class Layer {
  private worker: Worker | null = null
  private photo: Pixels | null = null
  private local: BackgroundSource | null = null
  private sentMask: Mask | null = null
  private running: { id: number; job: Job; done: (data: Bytes) => void } | null = null
  private wanted: Job | null = null
  private version = 0
  private nextId = 1
  private show: (data: Bytes, job: Job) => void

  constructor(show: (data: Bytes, job: Job) => void) {
    this.show = show
    try {
      const worker = new Worker(new URL('./background.worker.ts', import.meta.url), {
        type: 'module',
      })
      worker.onmessage = ({ data }: MessageEvent<BackgroundResponse>) => {
        if (this.running?.id === data.id) this.running.done(data.data)
      }
      // 워커를 못 쓰는 환경에서는 그 자리에서 계산합니다.
      worker.onerror = () => {
        worker.terminate()
        this.worker = null
        this.running?.done(this.runHere(this.running.job))
      }
      this.worker = worker
    } catch {
      this.worker = null
    }
  }

  setPhoto(photo: Pixels) {
    this.version++
    this.photo = photo
    this.local = null
    this.send({ type: 'photo', photo })
  }

  request(job: Job) {
    this.wanted = job
    if (!this.running) void this.pump()
  }

  /** 기다리는 계산을 버리고, 계산 중인 결과도 보여 주지 않습니다. */
  cancel() {
    this.version++
    this.wanted = null
  }

  close() {
    this.cancel()
    this.worker?.terminate()
    this.worker = null
  }

  private send(msg: BackgroundRequest) {
    this.worker?.postMessage(msg)
  }

  private async pump() {
    while (this.wanted) {
      const job = this.wanted
      this.wanted = null
      const { version } = this
      const data = await this.run(job)
      this.running = null
      if (version === this.version) this.show(data, job)
    }
  }

  private run(job: Job): Promise<Bytes> {
    return new Promise((done) => {
      const id = this.nextId++
      this.running = { id, job, done }
      if (!this.worker) {
        done(this.runHere(job))
        return
      }
      if (this.sentMask !== job.mask) {
        this.sentMask = job.mask
        this.send({ type: 'mask', mask: job.mask })
      }
      this.send({ type: 'run', id, values: job.values })
    })
  }

  private runHere({ mask, values }: Job): Bytes {
    this.local ??= new BackgroundSource(this.photo!)
    const out = new Uint8ClampedArray(this.photo!.data.length)
    this.local.apply(mask, values, out)
    return out
  }
}

export class BackdropPreview {
  private draft: Layer
  private full: Layer
  private timer: ReturnType<typeof setTimeout> | undefined
  private from: { image: Loaded; size: number } | null = null
  private base: LoadedCanvas | null = null
  private small: LoadedCanvas | null = null

  /** onResult 는 계산이 끝날 때마다 새 캔버스를 받습니다. */
  constructor(onResult: (image: LoadedCanvas) => void) {
    this.full = new Layer((data) => {
      // 늦게 끝난 작은 그림이 선명한 그림을 덮지 않게 합니다.
      this.draft.cancel()
      const { width, height } = this.base!
      const out = loadedCanvas(width, height)
      out.getContext('2d')?.putImageData(new ImageData(data, width, height), 0, 0)
      onResult(out)
    })
    this.draft = new Layer((data, { mask }) => {
      const out = this.sharpen(data, mask)
      if (out) onResult(out)
    })
  }

  /** size 는 결과의 긴 변입니다. 캔버스를 쓸 수 없으면 아무것도 하지 않습니다. */
  update(image: Loaded, size: number, job: Job) {
    if (this.from?.image !== image || this.from.size !== size) {
      this.from = { image, size }
      this.base = raster(image, size)
      const shrunk = this.base && Math.max(this.base.width, this.base.height) > DRAFT_MAX
      this.small = shrunk ? raster(this.base!, DRAFT_MAX) : null
      if (this.base) this.full.setPhoto(pixels(this.base))
      if (this.small) this.draft.setPhoto(pixels(this.small))
    }
    if (!this.base) return
    clearTimeout(this.timer)
    this.full.cancel()
    if (!this.small) {
      this.full.request(job)
      return
    }
    this.draft.request(job)
    this.timer = setTimeout(() => this.full.request(job), SETTLE_MS)
  }

  /** 진행 중인 계산의 결과를 보내지 않게 합니다. */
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

  /** 작게 계산한 배경 위에 원래 크기의 인물을 얹어서, 계산을 기다리는 동안에도 인물은 또렷합니다. */
  private sharpen(data: Bytes, mask: Mask): LoadedCanvas | null {
    const { base, small } = this
    if (!base || !small) return null
    small.getContext('2d')!.putImageData(new ImageData(data, small.width, small.height), 0, 0)
    const cut = loadedCanvas(mask.w, mask.h)
    const alpha = new ImageData(mask.w, mask.h)
    for (let i = 0; i < mask.data.length; i += 4) alpha.data[i + 3] = mask.data[i]
    cut.getContext('2d')?.putImageData(alpha, 0, 0)

    const { width, height } = base
    const back = loadedCanvas(width, height)
    const bctx = back.getContext('2d')
    const out = loadedCanvas(width, height)
    const octx = out.getContext('2d')
    if (!bctx || !octx) return null
    bctx.imageSmoothingQuality = 'high'
    bctx.drawImage(small, 0, 0, width, height)
    bctx.globalCompositeOperation = 'destination-out'
    bctx.drawImage(cut, 0, 0, width, height)
    octx.drawImage(base, 0, 0)
    octx.drawImage(back, 0, 0)
    return out
  }
}

function raster(image: Loaded, size: number): LoadedCanvas | null {
  const { naturalWidth: w, naturalHeight: h } = image
  const scale = Math.min(1, size / Math.max(w, h))
  const canvas = loadedCanvas(w * scale, h * scale)
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
  return canvas
}

function pixels(canvas: LoadedCanvas): Pixels {
  const { width: w, height: h } = canvas
  return { data: canvas.getContext('2d')!.getImageData(0, 0, w, h).data, w, h }
}
