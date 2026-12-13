import { describe, expect, it } from 'vitest'
import { shouldRegister } from './register'

const nav = { serviceWorker: {} } as Pick<Navigator, 'serviceWorker'>

describe('shouldRegister', () => {
  it('실서버 빌드 + HTTPS 에서만 서비스 워커를 등록한다', () => {
    expect(shouldRegister('production', nav, true)).toBe(true)
    expect(shouldRegister('production', nav, false)).toBe(false)
    expect(shouldRegister('preview', nav, true)).toBe(false)
    expect(shouldRegister('mock', nav, true)).toBe(false)
    expect(shouldRegister('development', nav, true)).toBe(false)
    expect(shouldRegister('production', {} as Pick<Navigator, 'serviceWorker'>, true)).toBe(false)
    expect(shouldRegister('production', undefined, true)).toBe(false)
  })
})
