import { httpApi } from './http'
import type { MediaApi } from './types'

export const isMockMode = import.meta.env.MODE === 'mock' || import.meta.env.MODE === 'preview'

// 목업은 목업/미리보기 모드에서만 불러와서 실제 서버용 빌드에는 들어가지 않게 합니다.
export const api: MediaApi = isMockMode ? (await import('./mock')).createMockApi() : httpApi

export * from './types'
