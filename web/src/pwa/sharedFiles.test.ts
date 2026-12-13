import { describe, expect, it } from 'vitest'
import { FakeCacheStorage } from '../test/fakeCaches'
import { parseShareParam, SHARE_CACHE, takeSharedFiles } from './sharedFiles'

function stored(body: string, name: string, type: string) {
  return new Response(new Blob([body], { type }), {
    headers: {
      'Content-Type': type,
      'X-File-Name': encodeURIComponent(name),
      'X-Last-Modified': '1700000000000',
    },
  })
}

describe('parseShareParam', () => {
  it('개수, 실패, 없음을 구분한다', () => {
    expect(parseShareParam(null)).toBeNull()
    expect(parseShareParam('3')).toEqual({ kind: 'files', count: 3 })
    expect(parseShareParam('failed')).toEqual({ kind: 'failed' })
    expect(parseShareParam('unavailable')).toEqual({ kind: 'failed' })
    expect(parseShareParam('abc')).toEqual({ kind: 'failed' })
  })
})

describe('takeSharedFiles', () => {
  it('보관해 둔 파일을 이름·형식 그대로 꺼내고 지운다', async () => {
    const storage = new FakeCacheStorage()
    const cache = await storage.open(SHARE_CACHE)
    await cache.put('/__shared/1-0', stored('a', 'DSC00012.JPG', 'image/jpeg'))
    await cache.put('/__shared/1-1', stored('bb', '바다 영상.mov', 'video/quicktime'))

    const files = await takeSharedFiles(storage.asCacheStorage())

    expect(files.map((f) => [f.name, f.type, f.size])).toEqual([
      ['DSC00012.JPG', 'image/jpeg', 1],
      ['바다 영상.mov', 'video/quicktime', 2],
    ])
    expect(files[0].lastModified).toBe(1700000000000)
    expect(await cache.keys()).toHaveLength(0)
    expect(await takeSharedFiles(storage.asCacheStorage())).toEqual([])
  })

  it('캐시가 없거나 쓸 수 없으면 빈 목록', async () => {
    expect(await takeSharedFiles(new FakeCacheStorage().asCacheStorage())).toEqual([])
    expect(await takeSharedFiles(undefined)).toEqual([])
  })
})
