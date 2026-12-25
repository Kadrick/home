// 서버 상태·설정 API 모양 (backend/internal/httpapi/serverinfo.go, internal/settings).

import type { MediaType } from './types'

export interface ServerStatus {
  version: string
  /** service = OS 서비스, terminal = 터미널에서 home run, dev = 개발용 .env 실행 */
  mode: 'service' | 'terminal' | 'dev'
  os: string
  arch: string
  hostname: string
  /** 서버 실행 파일 위치 */
  executable: string
  /** RFC 3339. 다시 시작하면 바뀝니다 */
  startedAt: string
  uptimeSeconds: number
  memoryBytes: number
  port: number
  /** 0 이면 공개 갤러리 서버가 꺼져 있음 */
  galleryPort: number
  logPath?: string
  /** 서비스 로그. 서비스가 아니거나 예전 서버면 없음 */
  logs?: {
    files: number
    bytes: number
    /** 가장 오래된 로그의 날짜 (YYYY-MM-DD) */
    oldest?: string
    /** 이 날수가 지나면 저절로 지움. 0 이면 지우지 않음 */
    keepDays: number
  }
  media: { type: MediaType; count: number; bytes: number }[]
  databaseBytes: number
  /** 사진과 데이터 폴더가 같은 디스크면 한 줄 */
  disks: ServerDisk[]
  storage: { kind: 'local' | 's3' | 'ftp'; state: 'checking' | 'ok' | 'error' }
  autotag: { enabled: boolean; analyzer: string; pending: number; failed: number }
  autoAdjust: 'builtin' | 'command'
  canRestart: boolean
  lastRestart?: {
    at: string
    /** 새 설정으로 시작하지 못해 이전 설정으로 되돌렸음 */
    rolledBack: boolean
  }
}

/** GET /api/autotag */
export interface AutotagStatus {
  enabled: boolean
  /** 켜진 분석기 이름 (예: builtin+command) */
  analyzer: string
  counts: Partial<Record<'pending' | 'done' | 'failed' | 'skipped', number>>
  /** 실패한 사진이 있을 때 가장 최근 이유 */
  lastError?: string
  /** 예전 서버에는 없음 */
  learning?: TagLearning
}

/** 직접 고친 자동 분류 태그를 배우는 상태 */
export interface TagLearning {
  /** 이 PC의 AI(command 분석기)가 켜져 있음 */
  supported: boolean
  training: boolean
  /** 직접 단 태그와 지운 자동 태그 수 */
  labels: number
  learned?: {
    labels: number
    /** 기본 AI 보다 나아져서 쓰고 있는 태그 */
    tags: string[]
    trainedAt: string | null
    /** 정답 일부를 숨기고 시험한 결과 (맞힌 수) */
    metrics?: { tested: number; before: number; after: number }
  }
  error?: string
}

/** GET /api/ai: 서버가 쓰는 AI 모델과 연산 장치 (backend/internal/httpapi/ai.go) */
export interface AiStatus {
  /** 이 PC의 NVIDIA 그래픽카드. 없으면 null */
  gpu: { name: string; memoryMB: number; driver: string } | null
  models: AiModel[]
  /** 웹에서 태깅 AI를 GPU용으로 바꿀 수 있음 */
  canSetupGpu: boolean
  /** 설치된 것을 보고 지울 수 있음 (aiFiles). 예전 서버에는 없음 */
  canClean?: boolean
  setup: {
    running: boolean
    /** 1 준비, 2 내려받기, 3 모델 확인, 4 시험, 5 다시 시작 */
    step: number
    error?: string
  }
}

/** 설치해 둔 AI 모델이나 Python 환경 하나 */
export interface AiFile {
  id: string
  tool: AiModel['id']
  kind: 'env' | 'model' | 'leftover'
  path: string
  bytes: number
  /** 지금 설정이 쓰는 것 */
  used: boolean
  /** 서버가 실행하거나 읽을 수 없는 것 */
  broken: boolean
  /** 방금 바뀐 파일이 있어 설치하는 중일 수 있음 */
  recent: boolean
  removable: boolean
  python?: string
  pythonHome?: string
}

export interface AiModel {
  id: 'autotag' | 'autoadjust' | 'cutout'
  state: 'off' | 'idle' | 'loading' | 'ready' | 'error'
  /** 장치를 고르는 설정. 없으면 CPU 로만 도는 모델 */
  setting?: SettingKey
  choice?: 'auto' | 'cpu' | 'gpu'
  runtime?: {
    device: 'cpu' | 'cuda' | 'dml'
    deviceName?: string
    /** GPU를 쓰려고 했지만 CPU로 도는 이유 */
    reason?: 'cpu_build' | 'no_gpu' | 'gpu_failed'
    detail?: string
    library?: string
    model?: string
    /** 마지막 사진 한 장에 걸린 시간 */
    photoMs?: number
  }
  error?: string
}

export interface ServerDisk {
  uses: ('media' | 'data')[]
  path: string
  total: number
  free: number
  error?: boolean
}

/** 웹에서 바꿀 수 있는 설정 키 (서버의 settings.Fields 와 같음) */
export type SettingKey =
  | 'SERVER_PORT'
  | 'GALLERY_PORT'
  | 'MAX_UPLOAD_MB'
  | 'AUTOTAG_ANALYZERS'
  | 'AUTOTAG_MIN_CONFIDENCE'
  | 'AUTOTAG_DEVICE'
  | 'CUTOUT_DEVICE'
  | 'AUTOADJUST'
  | 'AUTOADJUST_PRIOR'
  | 'AUTOADJUST_RETRAIN_EVERY'
  | 'AUTOADJUST_TEACHER'
  | 'LOG_KEEP_DAYS'

export interface ServerSetting {
  key: SettingKey
  /** multi 는 쉼표로 나눈 여러 값, 하나도 없으면 "off" */
  kind: 'int' | 'number' | 'choice' | 'multi'
  value: string
  default: string
  min?: number
  max?: number
  options?: { value: string; blocked?: 'needs_command' | 'needs_api_key' }[]
  /** 환경 변수로 정해져 있어 여기서 바꿀 수 없음 */
  fixed: boolean
  /** 저장했지만 아직 다시 시작하지 않음 */
  pending: boolean
}

export interface ServerSettings {
  /** false 면 개발용 실행이라 바꿀 수 없음 */
  editable: boolean
  configPath?: string
  pending: boolean
  items: ServerSetting[]
}

export type SettingValues = Partial<Record<SettingKey, string>>
