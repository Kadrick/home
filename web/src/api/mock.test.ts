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

describe('mock api 공개 설정', () => {
  it('사진은 공개하고 취소할 수 있다', async () => {
    const api = createMockApi({ latency: 0 })
    // mock-002 는 처음엔 비공개인 사진
    await expect(api.getPublic('mock-002')).resolves.toEqual({ public: false })
    const on = await api.setPublic('mock-002', true)
    expect(on).toMatchObject({ public: true, item: { id: 'mock-002' } })
    await expect(api.getPublic('mock-002')).resolves.toMatchObject({ public: true })
    await expect(api.setPublic('mock-002', false)).resolves.toEqual({ public: false })
  })

  it('사진이 아니면 422 not_publishable', async () => {
    const api = createMockApi({ latency: 0 })
    const { items } = await api.list({ type: 'video' })
    await expect(api.setPublic(items[0].id, true)).rejects.toMatchObject({
      status: 422,
      code: 'not_publishable',
    })
  })

  it('몇 장은 처음부터 공개돼 있다', async () => {
    const api = createMockApi({ latency: 0 })
    await expect(api.getPublic('mock-005')).resolves.toMatchObject({ public: true })
  })
})
