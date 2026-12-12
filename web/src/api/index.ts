import { httpApi } from './http'
import { createMockApi } from './mock'
import type { MediaApi } from './types'

export const isMockMode = import.meta.env.MODE === 'mock' || import.meta.env.MODE === 'preview'

export const api: MediaApi = isMockMode ? createMockApi() : httpApi

export * from './types'
