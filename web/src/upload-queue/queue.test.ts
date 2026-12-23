import { describe, expect, it, vi } from 'vitest'
import { ApiError, type Media, type MediaApi, type UploadOptions } from '../api/types'
import { UploadQueue } from './queue'

interface Pending {
  file: File
  options: UploadOptions
  resolve: (m: Media) => void
  reject: (e: unknown) => void
}

function fakeApi() {
  const pending: Pending[] = []
  const api: MediaApi = {
    list: vi.fn(),
    get: vi.fn(),
    remove: vi.fn(),
    autoAdjust: vi.fn(),
    autotagStatus: vi.fn(),
    reanalyzeAll: vi.fn(),
    trainAutotag: vi.fn(),
    aiStatus: vi.fn(),
    setupGpu: vi.fn(),
    serverStatus: vi.fn(),
    serverSettings: vi.fn(),
    saveServerSettings: vi.fn(),
    restartServer: vi.fn(),
    autoAdjustStatus: vi.fn(),
    trainAutoAdjust: vi.fn(),
    bootstrapAutoAdjust: vi.fn(),
    exportAnswers: vi.fn(),
    importAnswers: vi.fn(),
    subjectMask: vi.fn(),
    saveEdit: vi.fn(),
    contentUrl: () => '',
    health: async () => true,
    thumbUrl: () => '',
    getPublic: vi.fn(),
    setPublic: vi.fn(),
    site: vi.fn(),
    galleryList: vi.fn(),
    galleryItem: vi.fn(),
    people: vi.fn(),
    createPerson: vi.fn(),
    updatePerson: vi.fn(),
    deletePerson: vi.fn(),
    tags: vi.fn(),
    createTag: vi.fn(),
    setLabels: vi.fn(),
    updateStatus: vi.fn(),
    checkUpdate: vi.fn(),
    applyUpdate: vi.fn(),
    upload: (file, options = {}) =>
      new Promise<Media>((resolve, reject) => {
        pending.push({ file, options, resolve, reject })
        options.signal?.addEventListener('abort', () => reject(new Error('aborted')))
      }),
  }
  return { api, pending }
}

const media = (name: string): Media => ({
  id: name,
  name,
  mimeType: 'video/mp4',
  type: 'video',
  size: 10,
  createdAt: new Date(0).toISOString(),
})

const file = (name: string) => new File(['0123456789'], name, { type: 'video/mp4' })
const tick = () => new Promise((r) => setTimeout(r, 0))

describe('UploadQueue', () => {
  it('동시에 올리는 개수를 제한하고 끝나면 다음 파일을 올린다', async () => {
    const { api, pending } = fakeApi()
    const uploaded = vi.fn()
    const queue = new UploadQueue(api, uploaded, 2)

    queue.add([file('a'), file('b'), file('c')])
    expect(pending).toHaveLength(2)
    expect(queue.getSnapshot().map((i) => i.status)).toEqual(['uploading', 'uploading', 'queued'])

    pending[0].resolve(media('a'))
    await tick()
    expect(uploaded).toHaveBeenCalledWith(media('a'))
    expect(pending).toHaveLength(3)
    expect(queue.getSnapshot()[0].status).toBe('done')
  })

  it('진행률을 반영한다', () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('a')])
    pending[0].options.onProgress?.(4, 10)
    expect(queue.getSnapshot()[0].loaded).toBe(4)
  })

  it('취소하면 canceled, 다시 올리면 queued 부터 시작한다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('a')])
    queue.cancel('u1')
    await tick()
    expect(queue.getSnapshot()[0].status).toBe('canceled')

    queue.retry('u1')
    expect(queue.getSnapshot()[0].status).toBe('uploading')
    expect(pending).toHaveLength(2)
  })

  it('413 오류는 알아듣기 쉬운 문장으로 보여준다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('big')])
    pending[0].reject(new ApiError(413, 'too_large', 'too large'))
    await tick()
    const [item] = queue.getSnapshot()
    expect(item.status).toBe('failed')
    expect(item.error).toBe('서버 업로드 한도보다 큰 파일이에요.')
  })

  it('끝난 항목만 지운다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {}, 1)
    queue.add([file('a'), file('b')])
    pending[0].resolve(media('a'))
    await tick()
    queue.clearFinished()
    expect(queue.getSnapshot().map((i) => i.name)).toEqual(['b'])
  })
})
