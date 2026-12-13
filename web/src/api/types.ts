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
