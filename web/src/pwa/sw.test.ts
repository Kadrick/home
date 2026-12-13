import { beforeEach, describe, expect, it, vi } from 'vitest'
import { FakeCacheStorage } from '../test/fakeCaches'
import { SHARE_CACHE, takeSharedFiles } from './sharedFiles'
import source from '../../public/sw.js?raw'

// public/sw.js 는 빌드를 거치지 않는 파일이라, 가짜 self/caches/fetch 를 넣고 그대로 실행해 봅니다.
const ORIGIN = 'https://home.test'

type Listener = (event: unknown) => void

function loadWorker() {
  const listeners = new Map<string, Listener>()
  const caches = new FakeCacheStorage()
  const fetch = vi.fn<(req: unknown) => Promise<Response>>()
  const self = {
    location: new URL(`${ORIGIN}/sw.js`),
    clients: { claim: vi.fn(async () => {}) },
    skipWaiting: vi.fn(),
    addEventListener: (type: string, fn: Listener) => listeners.set(type, fn),
  }
  new Function('self', 'caches', 'fetch', source)(self, caches, fetch)

  /** fetch 이벤트를 보내고, 서비스 워커가 응답을 맡았으면 그 응답을 돌려줍니다. */
  async function dispatch(request: { url: string; method?: string; mode?: string } | Request) {
    let responded: Promise<Response> | undefined
    listeners.get('fetch')!({
      request: request instanceof Request ? request : { method: 'GET', mode: 'cors', ...request },
      respondWith: (p: Promise<Response>) => {
        responded = p
      },
    })
    return responded ? await responded : undefined
  }
  return { listeners, caches, fetch, self, dispatch }
}

let sw: ReturnType<typeof loadWorker>
beforeEach(() => {
  sw = loadWorker()
})

describe('서비스 워커', () => {
  it('공유로 받은 파일을 보관하고 올리기 화면으로 보낸다', async () => {
    const form = new FormData()
    form.append('files', new File(['abc'], 'DSC00012.JPG', { type: 'image/jpeg' }))
    form.append('files', new File(['vv'], 'IMG_0001.MOV', { type: 'video/quicktime' }))
    const res = await sw.dispatch(
      new Request(`${ORIGIN}/share-target`, { method: 'POST', body: form }),
    )

    expect(res?.status).toBe(303)
    expect(res?.headers.get('location')).toBe(`${ORIGIN}/upload?shared=2`)

    // 화면 쪽 코드로 그대로 꺼낼 수 있어야 한다.
    const files = await takeSharedFiles(sw.caches.asCacheStorage())
    expect(files.map((f) => [f.name, f.type, f.size])).toEqual([
      ['DSC00012.JPG', 'image/jpeg', 3],
      ['IMG_0001.MOV', 'video/quicktime', 2],
    ])
  })

  it('공유 요청을 읽지 못하면 실패로 넘긴다', async () => {
    const res = await sw.dispatch(
      new Request(`${ORIGIN}/share-target`, { method: 'POST', body: 'not a form' }),
    )
    expect(res?.headers.get('location')).toBe(`${ORIGIN}/upload?shared=failed`)
    expect(await sw.caches.has(SHARE_CACHE)).toBe(false)
  })

  it('API, 원본 미디어, 다른 주소는 건드리지 않는다', async () => {
    expect(await sw.dispatch({ url: `${ORIGIN}/api/media?limit=60` })).toBeUndefined()
    expect(await sw.dispatch({ url: `${ORIGIN}/api/media/abc/content` })).toBeUndefined()
    expect(await sw.dispatch({ url: `${ORIGIN}/api/media`, method: 'POST' })).toBeUndefined()
    expect(await sw.dispatch({ url: 'https://cdn.example.com/x.js' })).toBeUndefined()
    expect(sw.fetch).not.toHaveBeenCalled()
  })

  it('화면 이동은 서버를 먼저 쓰고, 서버에 닿지 않으면 마지막 화면 껍데기를 보여준다', async () => {
    sw.fetch.mockResolvedValueOnce(
      new Response('<html>v2</html>', { headers: { 'Content-Type': 'text/html' } }),
    )
    const online = await sw.dispatch({ url: `${ORIGIN}/upload`, mode: 'navigate' })
    expect(await online?.text()).toBe('<html>v2</html>')

    sw.fetch.mockRejectedValueOnce(new TypeError('offline'))
    const offline = await sw.dispatch({ url: `${ORIGIN}/media/abc`, mode: 'navigate' })
    expect(await offline?.text()).toBe('<html>v2</html>')
  })

  it('해시가 붙은 /assets 파일은 한 번 받은 뒤 캐시에서 준다', async () => {
    sw.fetch.mockResolvedValueOnce(new Response('js'))
    const url = `${ORIGIN}/assets/index-abc123.js`
    expect(await (await sw.dispatch({ url }))?.text()).toBe('js')
    expect(await (await sw.dispatch({ url }))?.text()).toBe('js')
    expect(sw.fetch).toHaveBeenCalledTimes(1)
  })

  it('새 버전이 켜지면 이전 버전 캐시를 지운다', async () => {
    await sw.caches.open('home-assets-v0')
    await sw.caches.open(SHARE_CACHE)
    let done: Promise<unknown> = Promise.resolve()
    sw.listeners.get('activate')!({ waitUntil: (p: Promise<unknown>) => (done = p) })
    await done
    expect(await sw.caches.keys()).toEqual([SHARE_CACHE])
    expect(sw.self.clients.claim).toHaveBeenCalled()
  })
})
