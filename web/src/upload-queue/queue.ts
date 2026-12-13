import { translate } from '../i18n'
import { ApiError, UploadCanceledError, type Media, type MediaApi } from '../api/types'

export type UploadStatus = 'queued' | 'uploading' | 'done' | 'failed' | 'canceled'

export interface UploadItem {
  key: string
  file: File
  /** 사진/영상이면 올리기 전에 보여줄 로컬 미리보기 주소 */
  previewUrl?: string
  name: string
  size: number
  status: UploadStatus
  loaded: number
  error?: string
  media?: Media
}

interface Internal extends UploadItem {
  controller?: AbortController
}

function localPreview(file: File): string | undefined {
  if (!/^(image|video)\//.test(file.type)) return undefined
  if (typeof URL.createObjectURL !== 'function') return undefined
  return URL.createObjectURL(file)
}

type Listener = () => void

/**
 * 업로드 대기열. 화면을 옮겨 다녀도 올리던 파일이 계속 올라가도록 React 바깥에 둡니다.
 * 동시에 올리는 개수는 concurrency 로 제한합니다.
 */
export class UploadQueue {
  private items: Internal[] = []
  private snapshot: UploadItem[] = []
  private listeners = new Set<Listener>()
  private seq = 0
  private readonly api: MediaApi
  private readonly concurrency: number
  private readonly onUploaded: (media: Media) => void

  constructor(api: MediaApi, onUploaded: (media: Media) => void, concurrency = 2) {
    this.api = api
    this.onUploaded = onUploaded
    this.concurrency = concurrency
  }

  subscribe = (listener: Listener) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  getSnapshot = () => this.snapshot

  add(files: Iterable<File>) {
    for (const file of files) {
      this.seq += 1
      this.items.push({
        key: `u${this.seq}`,
        file,
        previewUrl: localPreview(file),
        name: file.name,
        size: file.size,
        status: 'queued',
        loaded: 0,
      })
    }
    this.emit()
    this.pump()
  }

  cancel(key: string) {
    const item = this.find(key)
    if (!item) return
    if (item.status === 'uploading') item.controller?.abort()
    if (item.status === 'queued' || item.status === 'uploading') {
      this.update(item, { status: 'canceled', controller: undefined })
      this.pump()
    }
  }

  retry(key: string) {
    const item = this.find(key)
    if (!item || (item.status !== 'failed' && item.status !== 'canceled')) return
    this.update(item, { status: 'queued', loaded: 0, error: undefined })
    this.pump()
  }

  clearFinished() {
    const keep: Internal[] = []
    for (const item of this.items) {
      if (item.status === 'queued' || item.status === 'uploading') keep.push(item)
      else if (item.previewUrl) URL.revokeObjectURL(item.previewUrl)
    }
    this.items = keep
    this.emit()
  }

  private find(key: string) {
    return this.items.find((i) => i.key === key)
  }

  private update(item: Internal, patch: Partial<Internal>) {
    Object.assign(item, patch)
    this.emit()
  }

  private emit() {
    this.snapshot = this.items.map(
      ({ key, file, previewUrl, name, size, status, loaded, error, media }) => ({
        key,
        file,
        previewUrl,
        name,
        size,
        status,
        loaded,
        error,
        media,
      }),
    )
    this.listeners.forEach((l) => l())
  }

  private pump() {
    let running = this.items.filter((i) => i.status === 'uploading').length
    for (const item of this.items) {
      if (running >= this.concurrency) break
      if (item.status !== 'queued') continue
      running += 1
      void this.run(item)
    }
  }

  private async run(item: Internal) {
    const controller = new AbortController()
    this.update(item, { status: 'uploading', loaded: 0, controller })
    try {
      const media = await this.api.upload(item.file, {
        signal: controller.signal,
        onProgress: (loaded) => {
          if (item.status === 'uploading') this.update(item, { loaded })
        },
      })
      this.update(item, { status: 'done', loaded: item.size, media, controller: undefined })
      this.onUploaded(media)
    } catch (err) {
      if (err instanceof UploadCanceledError || item.status === 'canceled') {
        if (item.status !== 'canceled') this.update(item, { status: 'canceled' })
      } else {
        this.update(item, {
          status: 'failed',
          error: describeUploadError(err),
          controller: undefined,
        })
      }
    } finally {
      this.pump()
    }
  }
}

export function describeUploadError(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 413) return translate('upload.tooLarge')
    if (err.status === 0) return translate('upload.network')
    return err.message
  }
  return translate('upload.unknownError')
}
