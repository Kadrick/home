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
  /**
   * 목록용 썸네일 주소 (긴 변 640px JPEG). 서버가 만들 수 없는 형식이면 404(no_preview)라서
   * 화면은 원본으로 대신 그립니다.
   */
  thumbUrl(media: Pick<Media, 'id'>): string
  /** 공개 갤러리에 올렸는지 (GET /api/media/{id}/public) */
  getPublic(id: string, signal?: AbortSignal): Promise<PublicStatus>
  /** true 면 공개(PUT), false 면 공개 취소(DELETE). 사진이 아니면 422 not_publishable */
  setPublic(id: string, value: boolean): Promise<PublicStatus>
  /** 이 화면이 붙은 서버 종류 (GET /api/site). 공개 서버면 보기 전용 갤러리만 보여줍니다. */
  site(signal?: AbortSignal): Promise<SiteInfo>
  /** 공개한 사진 목록, 최근 공개 순 (GET /api/gallery) */
  galleryList(params: GalleryListParams, signal?: AbortSignal): Promise<GalleryPage>
  /** 공개한 사진 하나 (GET /api/gallery/{id}). 공개하지 않았으면 404 */
  galleryItem(id: string, signal?: AbortSignal): Promise<GalleryItem>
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

/** 공개 갤러리의 사진 하나. 파일명과 촬영 위치는 들어 있지 않습니다. */
export interface GalleryItem {
  id: string
  /** 크게 보기용 이미지의 크기 (방향을 바로 세운 뒤) */
  width: number
  height: number
  /** RFC 3339 */
  publishedAt: string
  thumbUrl: string
  imageUrl: string
}

export interface PublicStatus {
  public: boolean
  /** 공개 중일 때만 있습니다 */
  item?: GalleryItem
}

export interface SiteInfo {
  /** admin: 관리용 서버(Tailscale), public: 인터넷에 연 읽기 전용 갤러리 서버 */
  mode: 'admin' | 'public'
}

export interface GalleryListParams {
  cursor?: string
  limit?: number
}

export interface GalleryPage {
  items: GalleryItem[]
  nextCursor: string | null
}
