import { translate } from '../i18n'
import {
  ApiError,
  UploadCanceledError,
  type Media,
  type MediaApi,
  type ReplaceResult,
  type SameNameMatch,
} from '../api/types'

/**
 * checking 같은 이름이 있는지 확인 중 → (있으면) asking 어떻게 할지 묻는 중 → queued → uploading → done.
 * skipped 는 같은 이름이 있어서 올리지 않기로 한 것입니다.
 */
export type UploadStatus =
  'checking' | 'asking' | 'queued' | 'uploading' | 'done' | 'failed' | 'canceled' | 'skipped'

/** 이름이 같은 파일이 있을 때 고를 수 있는 것 */
export type SameNameChoice = 'replace' | 'keep' | 'skip'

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
  /** asking 일 때, 보관함에 있는 이름이 같은 파일 */
  conflict?: SameNameMatch
  /** 묻는 창을 닫아서 나중에 고르기로 함 */
  postponed?: boolean
  /** 대치하기로 했으면 그 결과 */
  replaced?: Pick<ReplaceResult, 'result' | 'unpublished'>
}

/** 아직 끝나지 않은 항목인지 */
export function isActive(item: Pick<UploadItem, 'status'>): boolean {
  return ['checking', 'asking', 'queued', 'uploading'].includes(item.status)
}

/**
 * 한 번에 정해도 되는 같은 경우인지. 다른 사진을 지우거나 빠뜨리는 일이 섞이지 않게,
 * 같은 사진 / 확실하지 않음 / 다른 사진을 나눠서 묻습니다.
 */
export function sameCase(a: SameNameMatch, b: SameNameMatch): boolean {
  const group = (m: SameNameMatch) => (m.kind === 'sameShot' ? 'same' : m.kind)
  return group(a) === group(b)
}

/** 서버에 이름을 한 번에 물어보는 수 (서버 한도 1000) */
const NAMES_PER_CHECK = 500
/** 이름이 같은 파일을 동시에 비교하는 수 */
const COMPARE_AT_ONCE = 4

// macOS 는 한글 파일 이름을 자모로 풀어 써서, 합친 모양으로 맞춰 비교합니다.
const nameKey = (name: string) => name.normalize('NFC')

interface Internal extends UploadItem {
  controller?: AbortController
  /** 이름 확인을 이미 시작했는지 */
  inCheck?: boolean
  /** 대치할 미디어. 없으면 새로 올립니다 */
  target?: { id: string; different: boolean }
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
  private readonly onUploaded: (media: Media, replaced?: UploadItem['replaced']) => void

  constructor(
    api: MediaApi,
    onUploaded: (media: Media, replaced?: UploadItem['replaced']) => void,
    concurrency = 2,
  ) {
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
        status: 'checking',
        loaded: 0,
      })
    }
    this.emit()
    this.advance()
  }

  cancel(key: string) {
    const item = this.find(key)
    if (!item) return
    if (item.status === 'uploading') item.controller?.abort()
    if (isActive(item)) {
      this.update(item, { status: 'canceled', controller: undefined })
      this.advance()
    }
  }

  retry(key: string) {
    const item = this.find(key)
    if (!item || !['failed', 'canceled', 'skipped'].includes(item.status)) return
    // 답을 못 받았을 뿐 서버에는 올라갔을 수도 있어서, 같은 이름 확인부터 다시 합니다.
    this.update(item, {
      status: 'checking',
      loaded: 0,
      error: undefined,
      inCheck: false,
      conflict: undefined,
      postponed: undefined,
      target: undefined,
    })
    this.advance()
  }

  /** 이름이 같은 파일을 어떻게 할지 정합니다. all 이면 같은 경우인 다른 파일도 함께 정합니다. */
  choose(key: string, choice: SameNameChoice, all = false) {
    const chosen = this.find(key)
    if (chosen?.status !== 'asking' || !chosen.conflict) return
    const { conflict } = chosen
    for (const item of this.items) {
      if (item.status !== 'asking' || !item.conflict) continue
      if (item !== chosen && !(all && sameCase(item.conflict, conflict))) continue
      item.status = choice === 'skip' ? 'skipped' : 'queued'
      if (choice === 'replace') {
        const { media, kind } = item.conflict
        item.target = { id: media.id, different: kind === 'different' }
      }
    }
    this.emit()
    this.advance()
  }

  /** 묻는 창을 닫습니다. 항목은 고를 때까지 기다립니다. */
  postpone() {
    for (const item of this.items) if (item.status === 'asking') item.postponed = true
    this.emit()
  }

  /** 미뤄 둔 항목을 다시 묻습니다. */
  askAgain(key: string) {
    const item = this.find(key)
    if (item?.status === 'asking') this.update(item, { postponed: false })
  }

  clearFinished() {
    const keep: Internal[] = []
    for (const item of this.items) {
      if (isActive(item)) keep.push(item)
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
      ({
        key,
        file,
        previewUrl,
        name,
        size,
        status,
        loaded,
        error,
        media,
        conflict,
        postponed,
        replaced,
      }) => ({
        key,
        file,
        previewUrl,
        name,
        size,
        status,
        loaded,
        error,
        media,
        conflict,
        postponed,
        replaced,
      }),
    )
    this.listeners.forEach((l) => l())
  }

  private advance() {
    void this.check()
    this.pump()
  }

  /**
   * 새로 들어온 항목 중 이름이 이미 있는 것을 골라 묻습니다. 나머지는 바로 올라갑니다.
   * 앞에 같은 이름의 항목이 아직 끝나지 않았으면(같은 파일을 두 번 고른 경우) 끝난 뒤에 확인합니다.
   */
  private async check() {
    const before = new Set<string>()
    const batch: Internal[] = []
    for (const item of this.items) {
      const name = nameKey(item.name)
      if (item.status === 'checking' && !item.inCheck && !before.has(name)) batch.push(item)
      if (isActive(item)) before.add(name)
    }
    if (!batch.length) return
    for (const item of batch) item.inCheck = true

    // 기다리는 동안 취소됐다가 다시 올리기로 바뀐 항목은 새 확인이 맡습니다.
    const controllers = new Map(batch.map((i) => [i, (i.controller = new AbortController())]))
    const mine = (i: Internal) =>
      i.status === 'checking' && i.controller === controllers.get(i) && i.inCheck
    try {
      const taken = new Set<string>()
      for (let i = 0; i < batch.length; i += NAMES_PER_CHECK) {
        const names = batch.slice(i, i + NAMES_PER_CHECK).map((b) => b.name)
        for (const n of await this.api.takenNames(names)) taken.add(n)
      }
      const same: Internal[] = []
      for (const item of batch) {
        if (!mine(item)) continue
        if (taken.has(item.name)) same.push(item)
        else item.status = 'queued'
      }
      this.emit()
      this.pump()

      const found = new Map<Internal, SameNameMatch | null>()
      const todo = [...same]
      const work = async () => {
        for (let item = todo.shift(); item; item = todo.shift()) {
          if (mine(item)) found.set(item, await this.api.compareUpload(item.file))
        }
      }
      await Promise.all(Array.from({ length: COMPARE_AT_ONCE }, work))
      // 다 비교한 뒤 한꺼번에 물어야 "나머지도 똑같이"를 한 번에 고를 수 있습니다.
      for (const [item, conflict] of found) {
        if (!mine(item)) continue
        if (conflict) Object.assign(item, { status: 'asking', conflict, postponed: false })
        else item.status = 'queued'
      }
    } catch (err) {
      for (const item of batch) {
        if (mine(item)) Object.assign(item, { status: 'failed', error: describeUploadError(err) })
      }
    }
    this.emit()
    this.advance()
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
      const options = {
        signal: controller.signal,
        onProgress: (loaded: number) => {
          if (item.status === 'uploading') this.update(item, { loaded })
        },
      }
      let media: Media
      let replaced: UploadItem['replaced']
      if (item.target) {
        const { id, different } = item.target
        const res = await this.api.replace(id, item.file, { ...options, different })
        media = res.media
        replaced = { result: res.result, unpublished: res.unpublished }
      } else {
        media = await this.api.upload(item.file, options)
      }
      this.update(item, {
        status: 'done',
        loaded: item.size,
        media,
        replaced,
        controller: undefined,
      })
      this.onUploaded(media, replaced)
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
      this.advance()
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
