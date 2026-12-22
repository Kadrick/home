import type { UpdateStatus } from './types'

const HOUR = 3_600_000

/** 목업의 서버 업데이트: 새 버전이 하나 있고, 상태를 물을 때마다 한 단계씩 나아갑니다. */
export function createMockUpdater() {
  const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
  const latest = {
    version: 'build-31',
    commit: 'e6d8b2107c52b1b0c6a8b9c7f0d4a3e2b1c0d9e8',
    time: ago(2 * HOUR),
    changes: [
      { commit: 'e6d8b21', title: '백엔드: 사진 저장소 어댑터 (#28)', time: ago(2 * HOUR) },
      { commit: 'e22ff33', title: '웹: 올리기 화면도 왼쪽 위에서 시작 (#27)', time: ago(5 * HOUR) },
    ],
  }
  const total = 32 * 1024 * 1024
  let st: UpdateStatus = {
    supported: true,
    startedAt: ago(72 * HOUR),
    current: {
      version: 'build-29',
      commit: '4d73c5938bd1f7a6e5c4b3a29180f7e6d5c4b3a2',
      time: ago(26 * HOUR),
    },
    latest,
    available: true,
    checkedAt: ago(HOUR),
    checkFailed: false,
    phase: 'idle',
    downloaded: 0,
    total: 0,
  }

  const step = (): UpdateStatus => {
    const last = { from: 'build-29', to: latest.version, at: new Date().toISOString() }
    switch (st.phase) {
      case 'downloading':
        return st.downloaded < total
          ? { ...st, downloaded: Math.min(total, st.downloaded + total / 4) }
          : { ...st, phase: 'installing' }
      case 'installing':
        return { ...st, phase: 'restarting' }
      case 'restarting':
        return {
          ...st,
          phase: 'verifying',
          startedAt: new Date().toISOString(),
          current: latest,
          latest: { ...latest, changes: [] },
          available: false,
          last: { ...last, status: 'pending' },
        }
      case 'verifying':
        return { ...st, phase: 'idle', last: { ...last, status: 'ok' } }
      default:
        return st
    }
  }

  return {
    status: () => (st = step()),
    check: () => (st = { ...st, checkedAt: new Date().toISOString(), checkFailed: false }),
    apply: () => (st = { ...st, phase: 'downloading', downloaded: 0, total }),
  }
}
