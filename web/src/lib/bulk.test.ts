import { describe, expect, it, vi } from 'vitest'
import { ApiError, type Media } from '../api'
import { runBulk } from './bulk'

const items = ['a', 'b', 'c', 'd'].map((id) => ({ id }) as Media)

describe('runBulk', () => {
  it('하나가 실패해도 나머지는 계속한다', async () => {
    const progress = vi.fn()
    const failed = await runBulk(
      items,
      async (m) => {
        if (m.id === 'b') throw new ApiError(500, 'internal', '')
      },
      progress,
    )
    expect(failed.map((m) => m.id)).toEqual(['b'])
    expect(progress).toHaveBeenLastCalledWith(4)
  })

  it.each([0, 503])('서버나 저장소에 닿지 않으면(%i) 멈추고 남은 것을 돌려준다', async (status) => {
    const run = vi.fn(async (m: Media) => {
      if (m.id === 'b') throw new ApiError(status, 'x', '')
    })
    const failed = await runBulk(items, run, () => {})
    expect(failed.map((m) => m.id)).toEqual(['b', 'c', 'd'])
    expect(run).toHaveBeenCalledTimes(2)
  })
})
