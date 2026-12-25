import { describe, expect, it, vi } from 'vitest'
import {
  ApiError,
  type Media,
  type MediaApi,
  type SameNameMatch,
  type UploadOptions,
} from '../api/types'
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
    aiFiles: vi.fn(),
    removeAiFiles: vi.fn(),
    serverStatus: vi.fn(),
    serverSettings: vi.fn(),
    saveServerSettings: vi.fn(),
    restartServer: vi.fn(),
    clearLogs: vi.fn(),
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
    takenNames: vi.fn(async () => []),
    compareUpload: vi.fn(async () => null),
    replace: vi.fn(),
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
    await tick()
    expect(pending).toHaveLength(2)
    expect(queue.getSnapshot().map((i) => i.status)).toEqual(['uploading', 'uploading', 'queued'])

    pending[0].resolve(media('a'))
    await tick()
    expect(uploaded).toHaveBeenCalledWith(media('a'), undefined)
    expect(pending).toHaveLength(3)
    expect(queue.getSnapshot()[0].status).toBe('done')
  })

  it('진행률을 반영한다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('a')])
    await tick()
    pending[0].options.onProgress?.(4, 10)
    expect(queue.getSnapshot()[0].loaded).toBe(4)
  })

  it('취소하면 canceled, 다시 올리면 처음부터 시작한다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('a')])
    await tick()
    queue.cancel('u1')
    await tick()
    expect(queue.getSnapshot()[0].status).toBe('canceled')

    queue.retry('u1')
    await tick()
    expect(queue.getSnapshot()[0].status).toBe('uploading')
    expect(pending).toHaveLength(2)
  })

  it('413 오류는 알아듣기 쉬운 문장으로 보여준다', async () => {
    const { api, pending } = fakeApi()
    const queue = new UploadQueue(api, () => {})
    queue.add([file('big')])
    await tick()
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
    await tick()
    pending[0].resolve(media('a'))
    await tick()
    queue.clearFinished()
    expect(queue.getSnapshot().map((i) => i.name)).toEqual(['b'])
  })
})

describe('이름이 같은 파일', () => {
  const match = (name: string, kind: SameNameMatch['kind']): SameNameMatch => ({
    media: { ...media(name), id: `old-${name}` },
    kind,
    count: 1,
  })

  /** kinds 에 있는 이름은 이미 보관함에 있는 것으로 칩니다. */
  function withExisting(kinds: Record<string, SameNameMatch['kind']>) {
    const { api, pending } = fakeApi()
    vi.mocked(api.takenNames).mockImplementation(async (names) => names.filter((n) => n in kinds))
    vi.mocked(api.compareUpload).mockImplementation(async (f) => match(f.name, kinds[f.name]))
    vi.mocked(api.replace).mockImplementation(async (_id, f) => ({
      media: media(f.name),
      result: 'replaced',
    }))
    const uploaded = vi.fn()
    const queue = new UploadQueue(api, uploaded, 10)
    const statuses = () =>
      Object.fromEntries(queue.getSnapshot().map((i) => [`${i.key}:${i.name}`, i.status]))
    return { api, pending, queue, uploaded, statuses }
  }

  it('겹치는 것만 묻고 나머지는 바로 올린다', async () => {
    const { api, pending, queue, statuses } = withExisting({ a: 'same' })
    queue.add([file('a'), file('b')])
    await tick()
    expect(statuses()).toEqual({ 'u1:a': 'asking', 'u2:b': 'uploading' })
    expect(pending.map((p) => p.file.name)).toEqual(['b'])
    expect(api.compareUpload).toHaveBeenCalledTimes(1)
  })

  it('대치, 둘 다 두기, 건너뛰기', async () => {
    const { api, pending, queue, uploaded, statuses } = withExisting({
      a: 'same',
      b: 'same',
      c: 'same',
    })
    queue.add([file('a'), file('b'), file('c')])
    await tick()
    queue.choose('u1', 'replace')
    queue.choose('u2', 'keep')
    queue.choose('u3', 'skip')
    await tick()
    expect(statuses()).toEqual({ 'u1:a': 'done', 'u2:b': 'uploading', 'u3:c': 'skipped' })
    expect(api.replace).toHaveBeenCalledWith(
      'old-a',
      expect.any(File),
      expect.objectContaining({ different: false }),
    )
    expect(uploaded).toHaveBeenCalledWith(media('a'), { result: 'replaced' })
    expect(pending.map((p) => p.file.name)).toEqual(['b'])
  })

  it('나머지에도 적용은 같은 경우에만 한다', async () => {
    const { api, queue, statuses } = withExisting({
      a: 'same',
      b: 'sameShot',
      c: 'different',
      d: 'unknown',
    })
    queue.add([file('a'), file('b'), file('c'), file('d')])
    await tick()
    queue.choose('u1', 'replace', true)
    await tick()
    expect(statuses()).toEqual({
      'u1:a': 'done',
      'u2:b': 'done',
      'u3:c': 'asking',
      'u4:d': 'asking',
    })

    queue.choose('u3', 'replace', true)
    await tick()
    expect(statuses()['u4:d']).toBe('asking')
    expect(api.replace).toHaveBeenLastCalledWith(
      'old-c',
      expect.any(File),
      expect.objectContaining({ different: true }),
    )
  })

  it('같은 파일을 두 번 고르면 첫 번째가 끝난 뒤에 확인한다', async () => {
    const { api, pending, queue, statuses } = withExisting({})
    queue.add([file('a')])
    await tick()
    queue.add([file('a')])
    await tick()
    expect(statuses()).toEqual({ 'u1:a': 'uploading', 'u2:a': 'checking' })

    vi.mocked(api.takenNames).mockResolvedValue(['a'])
    vi.mocked(api.compareUpload).mockResolvedValue(match('a', 'same'))
    pending[0].resolve(media('a'))
    await tick()
    expect(statuses()).toEqual({ 'u1:a': 'done', 'u2:a': 'asking' })
    expect(pending).toHaveLength(1)
  })

  it('확인하는 동안 취소하면 올리지 않고, 확인에 실패하면 이유를 보여준다', async () => {
    const { api, pending, queue, statuses } = withExisting({})
    queue.add([file('a')])
    queue.cancel('u1')
    await tick()
    expect(statuses()).toEqual({ 'u1:a': 'canceled' })
    expect(pending).toHaveLength(0)

    vi.mocked(api.takenNames).mockRejectedValueOnce(new ApiError(0, 'network_error', ''))
    queue.retry('u1')
    await tick()
    expect(queue.getSnapshot()[0]).toMatchObject({
      status: 'failed',
      error: '서버에 연결하지 못했어요.',
    })
  })

  it('나중에 고르기로 미루고 다시 물을 수 있다', async () => {
    const { queue } = withExisting({ a: 'same' })
    queue.add([file('a')])
    await tick()
    queue.postpone()
    expect(queue.getSnapshot()[0]).toMatchObject({ status: 'asking', postponed: true })
    queue.askAgain('u1')
    expect(queue.getSnapshot()[0].postponed).toBe(false)
  })
})
