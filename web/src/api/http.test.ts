import { afterEach, describe, expect, it, vi } from 'vitest'
import { COMPARE_HEAD, buildListQuery, httpApi } from './http'
import { ApiError, UploadCanceledError, type Media } from './types'

const media: Media = {
  id: '01J',
  name: '여행.mp4',
  mimeType: 'video/mp4',
  type: 'video',
  size: 10,
  createdAt: '2026-12-12T00:00:00Z',
}

function jsonResponse(status: number, body?: unknown) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('buildListQuery', () => {
  it('빈 값은 빼고 쿼리를 만든다', () => {
    expect(buildListQuery({})).toBe('')
    expect(buildListQuery({ type: 'video', limit: 24, cursor: 'abc' })).toBe(
      '?type=video&limit=24&cursor=abc',
    )
  })

  it('정렬을 넣는다', () => {
    expect(buildListQuery({ type: 'image', sort: 'taken' })).toBe('?type=image&sort=taken')
  })

  it('모델·태그로 거른다', () => {
    expect(buildListQuery({ person: 'p1', tag: 't 1' })).toBe('?person=p1&tag=t+1')
  })
})

describe('contentUrl', () => {
  it('원본 파일 주소는 /content 로 끝난다', () => {
    expect(httpApi.contentUrl({ id: '01J/x' })).toBe('/api/media/01J%2Fx/content')
  })
})

describe('fetch 요청', () => {
  it('목록을 불러온다', async () => {
    const fetch = vi.fn().mockResolvedValue(jsonResponse(200, { items: [media], nextCursor: 'n' }))
    vi.stubGlobal('fetch', fetch)

    await expect(httpApi.list({ type: 'video', limit: 2 })).resolves.toEqual({
      items: [media],
      nextCursor: 'n',
    })
    expect(fetch.mock.calls[0][0]).toBe('/api/media?type=video&limit=2')
  })

  it('서버 오류 본문의 code 와 message 를 ApiError 로 옮긴다', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(jsonResponse(404, { error: { code: 'not_found', message: '없음' } })),
    )
    const err = await httpApi.get('x').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 404, code: 'not_found', message: '없음' })
  })

  it('JSON 이 아닌 오류는 상태 코드로 설명한다', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('boom', { status: 502 })))
    await expect(httpApi.get('x')).rejects.toMatchObject({ status: 502, code: 'http_error' })
  })

  it('연결이 안 되면 status 0 오류를 낸다', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    await expect(httpApi.list({})).rejects.toMatchObject({ status: 0, code: 'network_error' })
  })

  it('삭제는 DELETE 를 보내고 204 를 받는다', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetch)
    await expect(httpApi.remove('a b')).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledWith('/api/media/a%20b', { method: 'DELETE' })
  })
})

describe('모델·태그·라벨', () => {
  it('모델 목록은 items 를 꺼내고, 추가·라벨 저장은 JSON 을 보낸다', async () => {
    const person = {
      id: 'p1',
      name: '하루',
      instagram: 'haru',
      x: '',
      note: '',
      mediaCount: 2,
      createdAt: '',
    }
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(200, { items: [person] }))
      .mockResolvedValueOnce(jsonResponse(201, person))
      .mockResolvedValueOnce(jsonResponse(200, media))
    vi.stubGlobal('fetch', fetch)

    await expect(httpApi.people('count')).resolves.toEqual([person])
    expect(fetch.mock.calls[0][0]).toBe('/api/people?sort=count')

    await httpApi.createPerson({ name: '하루', instagram: '@haru', x: '', note: '' })
    expect(fetch.mock.calls[1][0]).toBe('/api/people')
    expect(fetch.mock.calls[1][1]).toMatchObject({ method: 'POST' })
    expect(JSON.parse(fetch.mock.calls[1][1].body as string)).toMatchObject({ instagram: '@haru' })

    await httpApi.setLabels('m 1', { caption: 'c', people: ['p1'], tags: [] })
    expect(fetch.mock.calls[2][0]).toBe('/api/media/m%201/labels')
    expect(fetch.mock.calls[2][1]).toMatchObject({ method: 'PUT' })
  })

  it('태그 목록은 kind 로 거른다', async () => {
    const fetch = vi.fn().mockImplementation(async () => jsonResponse(200, { items: [] }))
    vi.stubGlobal('fetch', fetch)
    await httpApi.tags('character')
    await httpApi.tags()
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(['/api/tags?kind=character', '/api/tags'])
  })
})

describe('health', () => {
  it('서버가 응답하면 true, 연결이 안 되면 false', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(jsonResponse(200, { status: 'ok' })))
    await expect(httpApi.health()).resolves.toBe(true)
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    await expect(httpApi.health()).resolves.toBe(false)
  })
})

/** 업로드 진행률 때문에 쓰는 XHR 을 흉내 냅니다. */
class FakeXHR {
  static last: FakeXHR
  method = ''
  url = ''
  body: FormData | null = null
  status = 0
  response: unknown = null
  responseType = ''
  upload: { onprogress: ((e: ProgressEvent) => void) | null } = { onprogress: null }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null

  constructor() {
    FakeXHR.last = this
  }
  open(method: string, url: string) {
    this.method = method
    this.url = url
  }
  send(body: FormData) {
    this.body = body
  }
  abort() {
    this.onabort?.()
  }
  progress(loaded: number, total: number) {
    this.upload.onprogress?.({ lengthComputable: true, loaded, total } as ProgressEvent)
  }
  respond(status: number, response: unknown) {
    this.status = status
    this.response = response
    this.onload?.()
  }
}

describe('upload', () => {
  const file = new File(['0123456789'], '여행.mp4', { type: 'video/mp4' })

  it('files 필드로 보내고 진행률과 결과를 돌려준다', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const onProgress = vi.fn()
    const done = httpApi.upload(file, { onProgress })
    const xhr = FakeXHR.last

    expect(xhr.method).toBe('POST')
    expect(xhr.url).toBe('/api/media')
    expect((xhr.body!.get('files') as File).name).toBe('여행.mp4')

    xhr.progress(4, 10)
    expect(onProgress).toHaveBeenCalledWith(4, 10)

    xhr.respond(201, { items: [media] })
    await expect(done).resolves.toEqual(media)
  })

  it('대치할 때는 바꿀 id 를 붙이고 결과를 돌려준다', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const done = httpApi.replace('01J', file, { different: true })
    expect(FakeXHR.last.url).toBe('/api/media?replace=01J&different=1')
    FakeXHR.last.respond(201, { items: [media], replace: { result: 'kept' } })
    await expect(done).resolves.toEqual({ media, result: 'kept' })
  })

  it('이름이 같은 파일과 비교할 때는 앞부분만 보낸다', async () => {
    const fetch = vi.fn().mockResolvedValue(jsonResponse(200, { media, kind: 'same', count: 1 }))
    vi.stubGlobal('fetch', fetch)
    const big = new File([new Uint8Array(COMPARE_HEAD + 5)], 'a b.jpg')
    await expect(httpApi.compareUpload(big)).resolves.toEqual({ media, kind: 'same', count: 1 })
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe(`/api/media/compare?name=a+b.jpg&size=${COMPARE_HEAD + 5}`)
    expect((init.body as Blob).size).toBe(COMPARE_HEAD)

    fetch.mockResolvedValue(jsonResponse(200, { media: null, count: 0 }))
    await expect(httpApi.compareUpload(big)).resolves.toBeNull()
  })

  it('이미 있는 이름을 물어본다', async () => {
    const fetch = vi.fn().mockResolvedValue(jsonResponse(200, { taken: ['a.jpg'] }))
    vi.stubGlobal('fetch', fetch)
    await expect(httpApi.takenNames(['a.jpg', 'b.jpg'])).resolves.toEqual(['a.jpg'])
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ names: ['a.jpg', 'b.jpg'] })
  })

  it('413 은 본문이 없어도 한도 초과로 알려준다', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const done = httpApi.upload(file)
    FakeXHR.last.respond(413, null)
    await expect(done).rejects.toMatchObject({ status: 413, code: 'too_large' })
  })

  it('signal 로 취소하면 UploadCanceledError', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const controller = new AbortController()
    const done = httpApi.upload(file, { signal: controller.signal })
    controller.abort()
    await expect(done).rejects.toBeInstanceOf(UploadCanceledError)
  })

  it('이미 취소된 signal 이면 보내지 않는다', async () => {
    const ctor = vi.fn()
    vi.stubGlobal('XMLHttpRequest', ctor)
    const controller = new AbortController()
    controller.abort()
    await expect(httpApi.upload(file, { signal: controller.signal })).rejects.toBeInstanceOf(
      UploadCanceledError,
    )
    expect(ctor).not.toHaveBeenCalled()
  })
})

describe('썸네일과 공개 설정', () => {
  it('썸네일 주소는 /thumb.jpg 로 끝난다', () => {
    expect(httpApi.thumbUrl({ id: '01J/x' })).toBe('/api/media/01J%2Fx/thumb.jpg')
  })

  it('공개 여부를 읽는다', async () => {
    const fetch = vi.fn().mockResolvedValue(jsonResponse(200, { public: false }))
    vi.stubGlobal('fetch', fetch)

    await expect(httpApi.getPublic('01J')).resolves.toEqual({ public: false })
    expect(fetch.mock.calls[0][0]).toBe('/api/media/01J/public')
  })

  it('공개는 PUT, 공개 취소는 DELETE 로 보낸다', async () => {
    const item = {
      id: '01J',
      width: 2048,
      height: 1365,
      publishedAt: '2026-12-13T07:00:00Z',
      thumbUrl: '/api/gallery/01J/thumb.jpg',
      imageUrl: '/api/gallery/01J/display.jpg',
    }
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(200, { public: true, item }))
      .mockResolvedValueOnce(jsonResponse(200, { public: false }))
    vi.stubGlobal('fetch', fetch)

    await expect(httpApi.setPublic('01J', true)).resolves.toEqual({ public: true, item })
    await expect(httpApi.setPublic('01J', false)).resolves.toEqual({ public: false })
    expect(fetch.mock.calls.map(([url, init]) => [url, (init as RequestInit).method])).toEqual([
      ['/api/media/01J/public', 'PUT'],
      ['/api/media/01J/public', 'DELETE'],
    ])
  })

  it('공개할 수 없는 형식이면 not_publishable 오류를 준다', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          jsonResponse(422, { error: { code: 'not_publishable', message: '공개할 수 없음' } }),
        ),
    )
    const err = await httpApi.setPublic('01J', true).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'not_publishable' })
  })
})
