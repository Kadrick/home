/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { publicRoutes } from '../router'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('공개 갤러리 (공개 서버)', () => {
  it('공개한 사진만 보여주고 관리 메뉴는 없다', async () => {
    renderApp(api, '/', publicRoutes)
    expect(await screen.findByText('사진 5장')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'home', level: 1 })).toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: /^사진 \d+$/ })).toHaveLength(5)
    expect(screen.queryByRole('link', { name: /올리기|보관함/ })).not.toBeInTheDocument()
    // 파일 이름은 나오지 않는다
    expect(screen.queryByText(/\.jpg/)).not.toBeInTheDocument()
  })

  it('사진을 누르면 크게 보고, 화살표로 넘기고, Esc 로 닫는다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/', publicRoutes)
    await screen.findByText('사진 5장')

    await user.click(screen.getByRole('link', { name: '사진 1' }))
    const dialog = await screen.findByRole('dialog', { name: '사진 크게 보기' })
    const first = router.state.location.pathname
    expect(first).toMatch(/^\/photo\//)
    expect(within(dialog).queryByRole('button', { name: '이전 사진' })).not.toBeInTheDocument()

    await user.keyboard('{ArrowRight}')
    expect(router.state.location.pathname).not.toBe(first)
    expect(within(dialog).getByRole('button', { name: '이전 사진' })).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: '이전 사진' }))
    expect(router.state.location.pathname).toBe(first)

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/')
  })

  it('사진 주소로 바로 들어와도 크게 보고, 닫으면 갤러리로 간다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/photo/mock-005', publicRoutes)
    const dialog = await screen.findByRole('dialog', { name: '사진 크게 보기' })
    await vi.waitFor(() => expect(dialog.querySelector('img')).not.toBeNull())

    await user.click(within(dialog).getByRole('button', { name: '닫기' }))
    expect(router.state.location.pathname).toBe('/')
  })

  it('공개하지 않은 사진 주소는 없다고 알려준다', async () => {
    renderApp(api, '/photo/mock-003', publicRoutes)
    expect(await screen.findByRole('alert')).toHaveTextContent('공개되어 있지 않거나 지워졌어요')
  })

  it('공개한 사진이 없으면 안내한다', async () => {
    vi.spyOn(api, 'galleryList').mockResolvedValue({ items: [], nextCursor: null })
    renderApp(api, '/', publicRoutes)
    expect(await screen.findByText('아직 공개한 사진이 없어요.')).toBeInTheDocument()
  })

  it('목록을 못 불러오면 다시 시도할 수 있다', async () => {
    const user = userEvent.setup()
    const realList = api.galleryList.bind(api)
    vi.spyOn(api, 'galleryList')
      .mockRejectedValueOnce(new ApiError(500, 'internal', '오류'))
      .mockImplementation(realList)
    renderApp(api, '/', publicRoutes)
    await user.click(await screen.findByRole('button', { name: '다시 시도' }))
    expect(await screen.findByText('사진 5장')).toBeInTheDocument()
  })

  it('없는 주소는 갤러리로 돌아가는 링크를 준다', async () => {
    renderApp(api, '/media/mock-001', publicRoutes)
    expect(await screen.findByRole('heading', { name: '없는 화면이에요' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '사진 보러 가기' })).toHaveAttribute('href', '/')
  })
})

describe('공개 갤러리 미리 보기 (관리 화면)', () => {
  it('/gallery 에서 방문자 화면을 보고 보관함으로 돌아간다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/gallery')
    expect(await screen.findByText(/방문자에게 보이는 화면이에요/)).toBeInTheDocument()
    await screen.findByText('사진 5장')
    expect(screen.getByRole('link', { name: '사진 1' })).toHaveAttribute(
      'href',
      expect.stringMatching(/^\/gallery\/photo\//),
    )

    await user.click(screen.getByRole('link', { name: '보관함으로' }))
    expect(router.state.location.pathname).toBe('/')
  })

  it('공개한 사진 상세에서 공개 갤러리로 바로 간다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/media/mock-005')
    await user.click(await screen.findByRole('link', { name: '공개 갤러리에서 보기' }))
    expect(router.state.location.pathname).toBe('/gallery/photo/mock-005')
    expect(await screen.findByRole('dialog', { name: '사진 크게 보기' })).toBeInTheDocument()
  })
})

describe('공개 갤러리 크레딧', () => {
  it('크게 보기에 캡션, 모델 이름과 SNS, 태그가 나오고 자동 분류는 안 나온다', async () => {
    renderApp(api, '/photo/mock-001', publicRoutes)
    const dialog = await screen.findByRole('dialog', { name: '사진 크게 보기' })
    expect(
      await within(dialog).findByText('코믹월드 끝나고 남산에서 야간 촬영'),
    ).toBeInTheDocument()
    expect(within(dialog).getByText('하루')).toBeInTheDocument()
    expect(within(dialog).getByRole('link', { name: 'IG @haru.cos' })).toHaveAttribute(
      'href',
      'https://www.instagram.com/haru.cos/',
    )
    expect(dialog).toHaveTextContent('#호시노 · 블루 아카이브')
    expect(dialog).not.toHaveTextContent('#야간')
  })
})
