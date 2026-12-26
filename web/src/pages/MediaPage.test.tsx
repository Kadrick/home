/** @vitest-environment jsdom */
import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('상세 보기', () => {
  it('사진과 파일 정보를 보여준다', async () => {
    const { container } = renderApp(api, '/media/mock-005')
    expect(await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })).toBeVisible()
    expect(screen.getByRole('img', { name: '제주_협재해변.jpg' })).toBeInTheDocument()
    const facts = container.querySelector('dl')!
    expect(within(facts).getByText('사진')).toBeInTheDocument()
    expect(within(facts).getByText('jpg')).toBeInTheDocument()
    expect(within(facts).getByText('5.6 MB')).toBeInTheDocument()
    expect(within(facts).getByText('image/jpeg')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '원본 받기' })).toHaveAttribute(
      'download',
      '제주_협재해변.jpg',
    )
  })

  it('사진은 파일 크기와 함께 가로×세로 픽셀을 보여준다', async () => {
    renderApp(api, '/media/mock-001')
    await screen.findByRole('heading', { name: '서울 야경 남산', level: 1 })
    const term = screen.getByText('가로×세로', { selector: 'dt' })
    expect(term.nextElementSibling).toHaveTextContent('1,200 × 1,600 px (1.9MP)')
    expect(screen.getByText('크기', { selector: 'dt' }).nextElementSibling).toHaveTextContent(
      /MB|KB/,
    )
  })

  it('촬영 날짜와 업로드 날짜를 따로 보여준다', async () => {
    const first = renderApp(api, '/media/mock-005')
    await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })
    expect(screen.getByText('촬영 날짜', { selector: 'dt' }).nextElementSibling).toHaveTextContent(
      '2025년 8월 3일 오후 2:05',
    )
    const uploaded = screen.getByText('업로드 날짜', { selector: 'dt' }).nextElementSibling
    expect(uploaded).toHaveTextContent(/오전|오후/)
    expect(uploaded).not.toHaveTextContent('2025년 8월 3일')
    first.unmount()

    renderApp(api, '/media/mock-003')
    await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 })
    expect(screen.getByText('촬영 날짜', { selector: 'dt' }).nextElementSibling).toHaveTextContent(
      '사진에 기록 없음',
    )
  })

  it('영상은 재생 컨트롤이 있는 플레이어로 보여준다', async () => {
    const { container } = renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    const video = container.querySelector('video')
    expect(video).not.toBeNull()
    expect(video).toHaveAttribute('controls')
    expect(video?.getAttribute('src')).toBe(api.contentUrl({ id: 'mock-004' }))
  })

  it('브라우저가 재생하지 못하면 원본을 받으라고 안내한다', async () => {
    const { container } = renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    container.querySelector('video')!.dispatchEvent(new Event('error'))
    expect(await screen.findByText(/브라우저가 이 파일을 재생하지 못했어요/)).toBeInTheDocument()
  })

  it('없는 미디어는 찾을 수 없다고 알려준다', async () => {
    renderApp(api, '/media/nope')
    expect(await screen.findByRole('alert')).toHaveTextContent('이 미디어를 찾을 수 없어요')
    expect(screen.queryByRole('button', { name: '다시 시도' })).not.toBeInTheDocument()
  })

  it('삭제는 한 번 더 확인하고, 지우면 보관함으로 돌아간다', async () => {
    const user = userEvent.setup()
    const remove = vi.spyOn(api, 'remove')
    const { router } = renderApp(api, '/media/mock-002')
    await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 })

    await user.click(screen.getByRole('button', { name: '삭제' }))
    const confirm = await screen.findByRole('alertdialog', { name: '이 파일을 삭제할까요?' })
    expect(confirm).toHaveTextContent('되돌릴 수 없어요')
    // 초점은 창 안에 갇힙니다 (실제 브라우저에서는 취소 버튼에 먼저 갑니다. jsdom 은 레이아웃이 없어 창 자체에).
    expect(confirm.contains(document.activeElement)).toBe(true)
    expect(remove).not.toHaveBeenCalled()

    await user.click(within(confirm).getByRole('button', { name: '취소' }))
    await vi.waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())

    await user.click(screen.getByRole('button', { name: '삭제' }))
    await user.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: '삭제' }),
    )

    await vi.waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(await screen.findByText('삭제했어요')).toBeInTheDocument()
    expect(remove).toHaveBeenCalledWith('mock-002')
    await expect(api.get('mock-002')).rejects.toMatchObject({ status: 404 })
  })

  it('보관함에서 들어오면 이전/다음 버튼과 화살표 키로 넘겨본다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)

    await user.click(screen.getByRole('link', { name: '지우_돌잔치_케이크.jpg' }))
    expect(
      await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 }),
    ).toBeVisible()

    await user.click(screen.getByRole('button', { name: '다음 항목' }))
    expect(
      await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 }),
    ).toBeVisible()
    expect(router.state.location.pathname).toBe('/media/mock-004')

    await user.keyboard('{ArrowLeft}')
    expect(
      await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 }),
    ).toBeVisible()
  })

  it('주소로 바로 들어오면 이전/다음 버튼이 없다', async () => {
    renderApp(api, '/media/mock-005')
    await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })
    expect(screen.queryByRole('button', { name: '다음 항목' })).not.toBeInTheDocument()
  })
})

describe('상세 보기: 휴대폰', () => {
  it('사진을 옆으로 밀어 앞뒤 항목으로 넘긴다', async () => {
    const user = userEvent.setup()
    const { router, container } = renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)
    await user.click(screen.getByRole('link', { name: '지우_돌잔치_케이크.jpg' }))
    await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 })
    const start = router.state.location.pathname

    const viewer = () => container.querySelector('[data-swipe]')!
    const swipe = (from: number, to: number, dy = 0) => {
      fireEvent.pointerDown(viewer(), { pointerType: 'touch', clientX: from, clientY: 100 })
      fireEvent.pointerUp(viewer(), { pointerType: 'touch', clientX: to, clientY: 100 + dy })
    }

    // 너무 짧거나 세로로 더 많이 움직이면 넘기지 않는다
    swipe(200, 170)
    swipe(200, 100, 200)
    expect(router.state.location.pathname).toBe(start)

    swipe(300, 100) // 왼쪽으로 밀기 → 다음
    expect(
      await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 }),
    ).toBeVisible()

    // 영상은 재생 막대와 겹치므로 밀어 넘기기를 쓰지 않는다
    expect(container.querySelector('[data-swipe]')).toBeNull()
    await user.click(screen.getByRole('button', { name: '이전 항목' }))
    await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 })

    // 지금 사진은 맨 앞이라, 맨 끝 사진에서 오른쪽으로 밀어 이전으로 간다
    await router.navigate('/')
    await user.click(await screen.findByRole('link', { name: '제주_협재해변.jpg' }))
    await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })
    const last = router.state.location.pathname
    swipe(100, 300)
    await vi.waitFor(() => expect(router.state.location.pathname).not.toBe(last))
  })

  it('마우스 끌기는 넘기기로 보지 않는다', async () => {
    const user = userEvent.setup()
    const { router, container } = renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)
    await user.click(screen.getByRole('link', { name: '지우_돌잔치_케이크.jpg' }))
    await screen.findByRole('heading', { name: '지우 돌잔치 케이크', level: 1 })
    const start = router.state.location.pathname
    const viewer = container.querySelector('[data-swipe]')!
    fireEvent.pointerDown(viewer, { pointerType: 'mouse', clientX: 300, clientY: 100 })
    fireEvent.pointerUp(viewer, { pointerType: 'mouse', clientX: 50, clientY: 100 })
    expect(router.state.location.pathname).toBe(start)
  })
})
