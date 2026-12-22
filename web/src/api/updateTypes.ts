// 서버 업데이트 API(/api/update) 모양. backend/internal/update 의 Status 와 같습니다.

export interface ServerBuild {
  /** main 에서 자동으로 만든 빌드는 "build-12", 직접 빌드하면 "dev" */
  version: string
  commit?: string
  /** 커밋 시각 (RFC 3339) */
  time?: string
}

export type UpdatePhase = 'idle' | 'downloading' | 'installing' | 'restarting' | 'verifying'

export interface UpdateStatus {
  /** 서비스로 설치한 서버만 스스로 업데이트할 수 있습니다 */
  supported: boolean
  /** 서버가 켜진 시각. 바뀌면 다시 시작한 것입니다 */
  startedAt: string
  current: ServerBuild
  latest?: ServerBuild & {
    /** 지금 버전 뒤에 들어온 변경, 최신 순 */
    changes: { commit: string; title: string; time: string }[]
  }
  available: boolean
  checkedAt?: string
  checkFailed: boolean
  phase: UpdatePhase
  downloaded: number
  total: number
  /** 설치하지 못한 이유. 서버는 지금 버전으로 계속 돕니다 */
  error?: string
  /** 마지막 업데이트 결과 */
  last?: {
    /** rolled_back 이면 새 버전이 뜨지 않아 이전 버전으로 되돌린 것 */
    status: 'pending' | 'ok' | 'rolled_back'
    from: string
    to: string
    at: string
    error?: string
  }
}
