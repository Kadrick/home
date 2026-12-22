import type { ServerStatus } from '../api/types'

export type RestartOutcome =
  | { kind: 'restarted'; status: ServerStatus }
  /** 포트가 바뀌어 새 주소에서 서버가 응답함 */
  | { kind: 'moved'; url: string }
  | { kind: 'timeout' }

/**
 * 관리용 포트를 바꾼 뒤 열어야 할 주소. 지금 주소가 서버 포트로 바로 접속한 것이 아니면
 * (tailscale serve, 리버스 프록시, 개발 서버) 새 주소를 알 수 없으므로 null 입니다.
 */
export function movedUrl(
  loc: Pick<Location, 'protocol' | 'hostname' | 'port'>,
  oldPort: number,
  newPort: number,
): string | null {
  const port = loc.port || (loc.protocol === 'https:' ? '443' : '80')
  if (oldPort === newPort || port !== String(oldPort)) return null
  return `${loc.protocol}//${loc.hostname}:${newPort}`
}

/** 다른 주소의 서버가 응답하는지만 봅니다 (출처가 달라 내용은 읽을 수 없습니다). */
export async function answers(url: string): Promise<boolean> {
  try {
    await fetch(`${url}/api/health`, { mode: 'no-cors', signal: AbortSignal.timeout(2000) })
    return true
  } catch {
    return false
  }
}

/** 서버가 다시 뜰 때까지 기다립니다. 시작 시각(startedAt)이 바뀌면 다시 뜬 것입니다. */
export async function waitForRestart({
  status,
  before,
  nextUrl,
  probe = answers,
  sleep = (ms) => new Promise((r) => setTimeout(r, ms)),
  tries = 60,
}: {
  status: (signal: AbortSignal) => Promise<ServerStatus>
  before: string
  nextUrl: string | null
  probe?: (url: string) => Promise<boolean>
  sleep?: (ms: number) => Promise<unknown>
  tries?: number
}): Promise<RestartOutcome> {
  for (let i = 0; i < tries; i++) {
    try {
      const now = await status(AbortSignal.timeout(3000))
      if (now.startedAt !== before) return { kind: 'restarted', status: now }
    } catch {
      // 내려가 있는 동안에는 연결 오류가 납니다.
    }
    if (nextUrl && (await probe(nextUrl))) return { kind: 'moved', url: nextUrl }
    await sleep(1000)
  }
  return { kind: 'timeout' }
}
