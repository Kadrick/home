// 백엔드(Go)와 맞춘 API 모양. 바뀌면 이 파일과 backend 쪽을 함께 고칩니다.

export type MediaType = 'video' | 'image' | 'audio' | 'other'

export interface Media {
  id: string
  /** 사용자가 올린 원래 파일명 */
  name: string
  mimeType: string
  type: MediaType
  /** 바이트 단위 */
  size: number
  /** RFC 3339 */
  createdAt: string
  /** 편집본이면 편집에 쓴 원본의 id. 원본이 지워졌거나 편집본이 아니면 없습니다. */
  sourceId?: string
}

/** 색 보정 값. 모두 -1~1, 0 이면 그대로입니다. */
export interface EditAdjust {
  brightness: number
  contrast: number
  saturation: number
  /** + 따뜻하게(노랗게), - 차갑게(푸르게) */
  warmth: number
}

/** 회전·반전까지 적용한 이미지 기준 0~1 비율 */
export interface EditCrop {
  x: number
  y: number
  width: number
  height: number
}

/** 편집 내용. 적용 순서: 회전(시계 방향) → 좌우 반전 → 자르기 → 색 보정 */
export interface EditRecipe {
  rotate: 0 | 90 | 180 | 270
  flipH: boolean
  crop: EditCrop | null
  adjust: EditAdjust
}

export interface AutoAdjustResult {
  adjust: EditAdjust
  /** 보정 값을 계산한 방식 (지금은 "auto-levels-v1") */
  method: string
}

export interface MediaPage {
  items: Media[]
  nextCursor: string | null
}

export interface ListParams {
  type?: MediaType
  cursor?: string
  limit?: number
}

export interface UploadOptions {
  onProgress?: (loaded: number, total: number) => void
  signal?: AbortSignal
}

export interface MediaApi {
  list(params: ListParams, signal?: AbortSignal): Promise<MediaPage>
  get(id: string, signal?: AbortSignal): Promise<Media>
  upload(file: File, options?: UploadOptions): Promise<Media>
  remove(id: string): Promise<void>
  /** 사진을 분석해 자동 보정 값을 받습니다. 파일은 바뀌지 않습니다. */
  autoAdjust(id: string, signal?: AbortSignal): Promise<AutoAdjustResult>
  /** 편집을 적용한 새 미디어를 만듭니다. 원본은 그대로 남습니다. */
  saveEdit(id: string, recipe: EditRecipe): Promise<Media>
  /** 원본 파일 주소. video/img/audio 태그의 src 로 바로 씁니다 (Range 지원). */
  contentUrl(media: Pick<Media, 'id'>): string
  /** 서버가 응답하면 true (GET /api/health) */
  health(signal?: AbortSignal): Promise<boolean>
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export class UploadCanceledError extends Error {
  constructor() {
    super('upload canceled')
    this.name = 'UploadCanceledError'
  }
}
