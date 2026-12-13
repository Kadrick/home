import { describe, expect, it } from 'vitest'
import { createMockApi } from './mock'

describe('mock api', () => {
  it('종류 필터와 커서 페이지 넘김을 흉내 낸다', async () => {
    const api = createMockApi({ latency: 0 })
    const first = await api.list({ limit: 5 })
    expect(first.items).toHaveLength(5)
    expect(first.nextCursor).not.toBeNull()

    const second = await api.list({ limit: 5, cursor: first.nextCursor! })
    expect(second.items[0].id).not.toBe(first.items[0].id)

    const videos = await api.list({ type: 'video' })
    expect(videos.items.every((m) => m.type === 'video')).toBe(true)
  })

  it('없는 항목은 404', async () => {
    const api = createMockApi({ latency: 0 })
    await expect(api.get('nope')).rejects.toMatchObject({ status: 404 })
  })
})
