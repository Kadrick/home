/// <reference types="node" />
import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'

// CSS ?raw 는 vitest 가 CSS 처리기로 넘겨 빈 값이 되므로 파일을 직접 읽습니다.
const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const globalCss = read('./global.css')
const pageCss = read('../pages/Page.module.css')
const mediaCss = read('../pages/MediaPage.module.css')

/** CSS 블록 하나를 선택자로 찾아 안쪽 글을 돌려줍니다. */
function block(css: string, selector: string): string {
  const start = css.indexOf(`${selector} {`)
  expect(start, `${selector} 블록이 있어야 합니다`).toBeGreaterThanOrEqual(0)
  return css.slice(start, css.indexOf('}', start))
}

describe('화면 위쪽 여백 (--page-top)', () => {
  it('본문 틀(.page)이 위쪽 여백을 줍니다', () => {
    expect(block(pageCss, '.page')).toMatch(/padding:\s*var\(--page-top\)/)
  })

  it('태블릿 이상에서는 휴대폰보다 넉넉합니다', () => {
    const base = /:root \{\s*--page-top:\s*([\d.]+)rem;/.exec(globalCss)
    expect(base).not.toBeNull()
    const wide =
      /@media \(min-width: 48rem\) \{\s*:root \{\s*--page-top:\s*clamp\(([\d.]+)rem/.exec(globalCss)
    expect(wide).not.toBeNull()
    expect(Number(wide![1])).toBeGreaterThanOrEqual(1)
    expect(Number(wide![1])).toBeGreaterThan(Number(base![1]))
  })

  it('테마 블록에 들어 있지 않아서, 어둡게 고정한 영역에서도 값이 안 바뀝니다', () => {
    expect(block(globalCss, "[data-theme='dark']")).not.toContain('--page-top')
    expect(block(globalCss, "[data-theme='light']")).not.toContain('--page-top')
  })

  it('상세 화면의 사진 높이 계산이 늘어난 여백만큼 줄어듭니다', () => {
    expect(mediaCss).toMatch(/--stage-h:\s*calc\(100dvh - var\(--page-top\)/)
  })
})

describe('좁은 화면 틀 (.narrow, 올리기)', () => {
  it('폭만 줄이고 다른 화면처럼 왼쪽에서 시작합니다', () => {
    const narrow = block(pageCss, '.narrow')
    expect(narrow).toMatch(/max-width:\s*60rem/)
    expect(narrow).not.toMatch(/margin(-inline|-left)?:[^;]*auto/)
  })
})
