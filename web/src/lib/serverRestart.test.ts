import { describe, expect, it, vi } from 'vitest'
import type { ServerStatus } from '../api/types'
import { movedUrl, waitForRestart } from './serverRestart'

const at = (startedAt: string) => ({ startedAt }) as ServerStatus
const sleep = async () => {}

describe('movedUrl', () => {
  it('서버 포트로 바로 접속했을 때만 새 주소를 안다', () => {
    const loc = { protocol: 'http:', hostname: '192.168.0.10', port: '8080' }
    expect(movedUrl(loc, 8080, 9000)).toBe('http://192.168.0.10:9000')
    expect(movedUrl(loc, 8080, 8080)).toBeNull()
    // tailscale serve 처럼 앞에 다른 것이 있으면 모른다
    expect(
      movedUrl({ protocol: 'https:', hostname: 'pc.x.ts.net', port: '' }, 8080, 9000),
    ).toBeNull()
    expect(movedUrl({ protocol: 'http:', hostname: '[fd00::1]', port: '' }, 80, 81)).toBe(
      'http://[fd00::1]:81',
    )
  })
})

describe('waitForRestart', () => {
  it('내려가 있는 동안 기다렸다가 시작 시각이 바뀌면 끝난다', async () => {
    const status = vi
      .fn()
      .mockResolvedValueOnce(at('a'))
      .mockRejectedValueOnce(new Error('down'))
      .mockResolvedValue(at('b'))
    const out = await waitForRestart({ status, before: 'a', nextUrl: null, sleep })
    expect(out).toEqual({ kind: 'restarted', status: at('b') })
    expect(status).toHaveBeenCalledTimes(3)
  })

  it('포트가 바뀌면 새 주소가 답할 때, 되돌려졌으면 예전 주소에서 끝난다', async () => {
    const down = () => Promise.reject(new Error('down'))
    const probe = vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true)
    expect(
      await waitForRestart({ status: down, before: 'a', nextUrl: 'http://x:2', probe, sleep }),
    ).toEqual({ kind: 'moved', url: 'http://x:2' })
    expect(
      await waitForRestart({
        status: async () => at('b'),
        before: 'a',
        nextUrl: 'http://x:2',
        probe: async () => false,
        sleep,
      }),
    ).toMatchObject({ kind: 'restarted' })
  })

  it('끝내 답이 없으면 timeout', async () => {
    const down = () => Promise.reject(new Error('down'))
    expect(
      await waitForRestart({ status: down, before: 'a', nextUrl: null, sleep, tries: 3 }),
    ).toEqual({ kind: 'timeout' })
  })
})
