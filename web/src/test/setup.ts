import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { MotionGlobalConfig } from 'motion/react'
import { setLang } from '../i18n'

// jsdom 에서는 애니메이션이 흘러가지 않으니 끝 상태로 바로 그립니다 (opacity 0 에 멈추지 않게).
MotionGlobalConfig.skipAnimations = true

// 기존 테스트는 한국어 문구로 찾습니다. 영어는 i18n 테스트에서 따로 확인합니다.
beforeEach(() => {
  setLang('ko')
})

afterEach(() => {
  if (typeof document !== 'undefined') cleanup()
  vi.restoreAllMocks()
})

// jsdom 에는 object URL 이 없어서 업로드 미리보기와 목업 업로드용으로 흉내 냅니다.
if (typeof URL.createObjectURL !== 'function') {
  let n = 0
  URL.createObjectURL = () => `blob:test/${++n}`
  URL.revokeObjectURL = () => {}
}

// jsdom 에는 ResizeObserver 가 없습니다. Ark UI(팝오버·툴팁 위치 계산)가 열릴 때 부르므로 빈 구현을 둡니다.
if (typeof globalThis.ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
}
