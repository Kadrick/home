import { translate } from '../i18n'
import {
  ApiError,
  UploadCanceledError,
  type AnswersFile,
  type AutoAdjustBootstrap,
  type AutoAdjustResult,
  type AutoAdjustStatus,
  type EditRecipe,
  type ListParams,
  type Media,
  type MediaApi,
  type GalleryItem,
  type LabelsInput,
  type Person,
  type PersonInput,
  type Tag,
  type TagInput,
  type GalleryListParams,
  type GalleryPage,
  type MediaPage,
  type PublicStatus,
  type SiteInfo,
  type AiStatus,
  type AutotagStatus,
  type ServerSettings,
  type ServerStatus,
  type UpdateStatus,
  type UploadOptions,
  type ImportAnswersResult,
} from './types'

const BASE = '/api'

interface ErrorBody {
  error?: { code?: string; message?: string; field?: string }
}

async function toApiError(res: Response): Promise<ApiError> {
  let code = 'http_error'
  let message = res.statusText || `HTTP ${res.status}`
  let field: string | undefined
  try {
    const body = (await res.json()) as ErrorBody
    if (body.error?.code) code = body.error.code
    if (body.error?.message) message = body.error.message
    field = body.error?.field
  } catch {
    // 본문이 JSON 이 아니면 상태 코드만 사용
  }
  return new ApiError(res.status, code, message, field)
}

async function send(path: string, init?: RequestInit): Promise<Response> {
  let res: Response
  try {
    res = await fetch(BASE + path, init)
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError(0, 'network_error', translate('upload.network'))
  }
  if (!res.ok) throw await toApiError(res)
  return res
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await send(path, init)
  if (res.status === 204 || (res.status === 202 && res.headers.get('Content-Length') === '0'))
    return undefined as T
  return (await res.json()) as T
}

export function buildListQuery(params: ListParams): string {
  const q = new URLSearchParams()
  if (params.type) q.set('type', params.type)
  if (params.sort) q.set('sort', params.sort)
  if (params.person) q.set('person', params.person)
  if (params.tag) q.set('tag', params.tag)
  if (params.limit) q.set('limit', String(params.limit))
  if (params.cursor) q.set('cursor', params.cursor)
  const s = q.toString()
  return s ? `?${s}` : ''
}

function upload(file: File, options: UploadOptions = {}): Promise<Media> {
  const { onProgress, signal } = options
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new UploadCanceledError())
      return
    }
    // fetch 는 업로드 진행률을 주지 않아서 XHR 을 씁니다.
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `${BASE}/media`)
    xhr.responseType = 'json'

    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress?.(e.loaded, e.total)
    }
    xhr.onload = () => {
      const body = xhr.response as ({ items?: Media[] } & ErrorBody) | null
      if (xhr.status >= 200 && xhr.status < 300 && body?.items?.[0]) {
        resolve(body.items[0])
        return
      }
      const code = body?.error?.code ?? (xhr.status === 413 ? 'too_large' : 'http_error')
      const message =
        body?.error?.message ??
        (xhr.status === 413 ? translate('upload.tooLarge') : `HTTP ${xhr.status}`)
      reject(new ApiError(xhr.status, code, message))
    }
    xhr.onerror = () => reject(new ApiError(0, 'network_error', translate('upload.network')))
    xhr.onabort = () => reject(new UploadCanceledError())
    signal?.addEventListener('abort', () => xhr.abort(), { once: true })

    const form = new FormData()
    form.append('files', file, file.name)
    xhr.send(form)
  })
}

export const httpApi: MediaApi = {
  list: (params, signal) => request<MediaPage>(`/media${buildListQuery(params)}`, { signal }),
  get: (id, signal) => request<Media>(`/media/${encodeURIComponent(id)}`, { signal }),
  upload,
  remove: (id) => request<void>(`/media/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  autoAdjust: (id, signal) =>
    request<AutoAdjustResult>(`/media/${encodeURIComponent(id)}/auto-adjust`, { signal }),
  autoAdjustStatus: (signal) => request<AutoAdjustStatus>('/auto-adjust/status', { signal }),
  trainAutoAdjust: () => request<AutoAdjustStatus>('/auto-adjust/train', { method: 'POST' }),
  bootstrapAutoAdjust: (count) =>
    request<AutoAdjustBootstrap>('/auto-adjust/bootstrap', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ count }),
    }),
  exportAnswers: () => request<AnswersFile>('/auto-adjust/answers'),
  importAnswers: (file) =>
    request<ImportAnswersResult>('/auto-adjust/answers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(file),
    }),
  subjectMask: async (id, signal) =>
    (await send(`/media/${encodeURIComponent(id)}/subject.png`, { signal })).blob(),
  saveEdit: (id, recipe: EditRecipe) =>
    request<Media>(`/media/${encodeURIComponent(id)}/edits`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(recipe),
    }),
  contentUrl: (media) => `${BASE}/media/${encodeURIComponent(media.id)}/content`,
  health: async (signal) => {
    try {
      return (await fetch(`${BASE}/health`, { signal })).ok
    } catch {
      return false
    }
  },
  thumbUrl: (media) => `${BASE}/media/${encodeURIComponent(media.id)}/thumb.jpg`,
  getPublic: (id, signal) =>
    request<PublicStatus>(`/media/${encodeURIComponent(id)}/public`, { signal }),
  setPublic: (id, value) =>
    request<PublicStatus>(`/media/${encodeURIComponent(id)}/public`, {
      method: value ? 'PUT' : 'DELETE',
    }),
  site: (signal) => request<SiteInfo>('/site', { signal }),
  galleryList: (params, signal) =>
    request<GalleryPage>(`/gallery${buildGalleryQuery(params)}`, { signal }),
  galleryItem: (id, signal) =>
    request<GalleryItem>(`/gallery/${encodeURIComponent(id)}`, { signal }),
  people: async (sort, signal) =>
    (await request<{ items: Person[] }>(`/people?sort=${sort}`, { signal })).items,
  createPerson: (input: PersonInput) => sendJSON<Person>('POST', '/people', input),
  updatePerson: (id, input) => sendJSON<Person>('PUT', `/people/${encodeURIComponent(id)}`, input),
  deletePerson: (id) => request<void>(`/people/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  tags: async (kind, signal) =>
    (await request<{ items: Tag[] }>(`/tags${kind ? `?kind=${kind}` : ''}`, { signal })).items,
  createTag: (input: TagInput) => sendJSON<Tag>('POST', '/tags', input),
  setLabels: (id, input: LabelsInput) =>
    sendJSON<Media>('PUT', `/media/${encodeURIComponent(id)}/labels`, input),
  serverStatus: (signal) => request<ServerStatus>('/server', { signal }),
  serverSettings: (signal) => request<ServerSettings>('/settings', { signal }),
  saveServerSettings: (values) => sendJSON<ServerSettings>('PUT', '/settings', { values }),
  restartServer: () => request<void>('/server/restart', { method: 'POST' }),
  autotagStatus: (signal) => request<AutotagStatus>('/autotag', { signal }),
  reanalyzeAll: () => request<{ queued: number }>('/autotag/reanalyze', { method: 'POST' }),
  trainAutotag: () => request<void>('/autotag/train', { method: 'POST' }),
  aiStatus: (signal) => request<AiStatus>('/ai', { signal }),
  setupGpu: () => request<void>('/ai/gpu', { method: 'POST' }),
  updateStatus: (signal) => request<UpdateStatus>('/update', { signal }),
  checkUpdate: () => request<UpdateStatus>('/update/check', { method: 'POST' }),
  applyUpdate: () => request<UpdateStatus>('/update/apply', { method: 'POST' }),
}

function sendJSON<T>(method: string, path: string, body: unknown): Promise<T> {
  return request<T>(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function buildGalleryQuery(params: GalleryListParams): string {
  const q = new URLSearchParams()
  if (params.limit) q.set('limit', String(params.limit))
  if (params.cursor) q.set('cursor', params.cursor)
  const s = q.toString()
  return s ? `?${s}` : ''
}
