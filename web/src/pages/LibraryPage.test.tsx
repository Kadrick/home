/** @vitest-environment jsdom */
import { createEvent, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('보관함', () => {
  it('올린 날짜별로 묶어서 보여주고 전체 개수를 알려준다', async () => {
    renderApp(api)
    expect(await screen.findByText('모두 12개')).toBeInTheDocument()
    const days = within(screen.getByRole('main')).getAllByRole('region')
    expect(days.length).toBeGreaterThan(3)
    const tile = within(days[0]).getByRole('link', { name: '서울_야경_남산.jpg' })
    expect(within(tile).getByText('서울_야경_남산')).toBeInTheDocument()
    expect(within(tile).getByText('jpg')).toBeInTheDocument()
    expect(
      within(days[days.length - 1]).getByRole('link', { name: '강릉_안목해변_일출.jpg' }),
    ).toBeInTheDocument()
  })

  it('목록 보기로 바꾸면 확장자, 종류, 크기를 칸으로 나눠 보여주고, 고른 방식을 기억한다', async () => {
    const user = userEvent.setup()
    localStorage.clear()
    const first = renderApp(api)
    await screen.findByText('모두 12개')
    expect(screen.getByRole('radio', { name: '격자로 보기' })).toBeChecked()

    await user.click(screen.getByRole('radio', { name: '목록으로 보기' }))
    expect(screen.getByRole('radio', { name: '목록으로 보기' })).toBeChecked()
    for (const heading of ['이름', '확장자', '종류', '크기', '올린 시간']) {
      expect(screen.getByText(heading)).toBeInTheDocument()
    }
    const row = screen.getByText('제주_협재해변_드론').closest('a')!
    expect(row).toHaveAttribute('title', '제주_협재해변_드론.mp4')
    expect(within(row).getByText('mp4')).toBeInTheDocument()
    expect(row).toHaveTextContent('영상')
    expect(row).toHaveTextContent('1.8 GB')
    expect(localStorage.getItem('library-view')).toBe('list')

    first.unmount()
    renderApp(api)
    await screen.findByText('모두 12개')
    expect(screen.getByRole('radio', { name: '목록으로 보기' })).toBeChecked()
    localStorage.clear()
  })

  it('촬영 날짜순으로 바꾸면 촬영한 날로 묶고, 고른 정렬을 기억하며, 앞뒤 넘기기도 그 순서다', async () => {
    const user = userEvent.setup()
    localStorage.clear()
    const first = renderApp(api)
    await screen.findByText('모두 12개')
    expect(screen.queryByText(/촬영 날짜가 없는 항목은/)).not.toBeInTheDocument()

    await user.selectOptions(screen.getByRole('combobox', { name: '정렬' }), '촬영 날짜순')
    const day = await screen.findByRole('region', { name: '2025년 8월 3일 일요일' })
    expect(within(day).getByRole('link', { name: '제주_협재해변.jpg' })).toBeInTheDocument()
    expect(screen.getByText(/촬영 날짜가 없는 항목은/)).toBeInTheDocument()
    expect(localStorage.getItem('library-sort')).toBe('taken')

    // 가장 오래전에 찍은 사진이라 맨 끝이다: 다음은 없고 이전만 있다
    await user.click(within(day).getByRole('link', { name: '제주_협재해변.jpg' }))
    expect(await screen.findByRole('button', { name: '다음 항목' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: '이전 항목' }))
    expect(
      await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 }),
    ).toBeVisible()

    first.unmount()
    renderApp(api)
    expect(await screen.findByRole('combobox', { name: '정렬' })).toHaveValue('taken')
    localStorage.clear()
  })

  it('종류를 고르면 그 종류만 보여준다', async () => {
    const user = userEvent.setup()
    renderApp(api)
    await screen.findByText('모두 12개')

    await user.click(screen.getByRole('link', { name: '사진' }))

    expect(await screen.findByText('사진 7개')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '사진' })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('link', { name: '제주_협재해변_드론.mp4' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: '서울_야경_남산.jpg' })).toBeInTheDocument()
  })

  it('비어 있으면 파일을 올리는 화면을 보여준다', async () => {
    vi.spyOn(api, 'list').mockResolvedValueOnce({ items: [], nextCursor: null })
    renderApp(api)
    expect(await screen.findByText('첫 파일을 올려서 보관함을 채워 보세요')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '파일 고르기' })).toBeInTheDocument()
  })

  it('서버에 연결하지 못하면 다시 시도할 수 있다', async () => {
    const user = userEvent.setup()
    const list = vi
      .spyOn(api, 'list')
      .mockRejectedValueOnce(new ApiError(0, 'network_error', '서버에 연결하지 못했어요.'))
    renderApp(api)

    expect(await screen.findByRole('alert')).toHaveTextContent('보관함을 불러오지 못했어요')
    await user.click(screen.getByRole('button', { name: '다시 시도' }))

    expect(await screen.findByText('모두 12개')).toBeInTheDocument()
    expect(list).toHaveBeenCalledTimes(2)
  })

  it('다음 페이지가 있으면 더 보기로 이어서 불러온다', async () => {
    const user = userEvent.setup()
    const realList = api.list.bind(api)
    vi.spyOn(api, 'list').mockImplementation((params, signal) =>
      realList({ ...params, limit: 5 }, signal),
    )
    renderApp(api)
    await screen.findByRole('link', { name: '서울_야경_남산.jpg' })
    expect(screen.queryByRole('link', { name: '강릉_안목해변_일출.jpg' })).not.toBeInTheDocument()
    expect(screen.queryByText(/모두/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '더 보기' }))
    await screen.findByRole('link', { name: '할머니댁_뒷산.jpg' })
    await user.click(screen.getByRole('button', { name: '더 보기' }))

    expect(await screen.findByRole('link', { name: '강릉_안목해변_일출.jpg' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '더 보기' })).not.toBeInTheDocument()
    expect(screen.getByText('모두 12개')).toBeInTheDocument()
  })

  it('보관함 아무 곳에나 파일을 끌어다 놓으면 올리기로 넘어간다', async () => {
    vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    const { router } = renderApp(api)
    await screen.findByText('모두 12개')
    const page = screen.getByRole('heading', { name: '보관함', level: 1 }).closest('div')!
      .parentElement!.parentElement!
    const dropped = new File(['x'], '새영상.mp4', { type: 'video/mp4' })
    const dataTransfer = { types: ['Files'], files: [dropped] }

    fireEvent(page, Object.assign(createEvent.dragEnter(page), { dataTransfer }))
    expect(screen.getByText('놓으면 바로 올라가요')).toBeInTheDocument()

    fireEvent(page, Object.assign(createEvent.drop(page), { dataTransfer }))
    await vi.waitFor(() => expect(router.state.location.pathname).toBe('/upload'))
    expect(await screen.findByText('새영상.mp4')).toBeInTheDocument()
  })
})

describe('서버 상태', () => {
  it('서버가 응답하면 연결됨, 아니면 연결할 수 없다고 보여준다', async () => {
    const first = renderApp(api)
    expect(await screen.findByText('집 서버에 연결됨')).toBeInTheDocument()
    first.unmount()

    vi.spyOn(api, 'health').mockResolvedValue(false)
    renderApp(api)
    expect(await screen.findByText('서버에 연결할 수 없어요')).toBeInTheDocument()
  })
})

describe('보관함 모델·태그로 거르기', () => {
  it('작품 태그를 고르면 그 작품의 캐릭터 사진까지 모으고, 상세에서 돌아와도 조건이 남는다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api)
    await screen.findByText('모두 12개')
    const tagSelect = await screen.findByRole('combobox', { name: '태그' })
    const work = within(tagSelect).getByRole('option', {
      name: /^블루 아카이브 \(/,
    }) as HTMLOptionElement
    await user.selectOptions(tagSelect, work)
    expect(router.state.location.search).toBe(`?tag=${work.value}`)
    expect(await screen.findByText('모두 2개')).toBeInTheDocument()

    await user.click(screen.getByRole('link', { name: '서울_야경_남산.jpg' }))
    await screen.findByRole('heading', { name: '서울 야경 남산', level: 1 })
    const back = screen
      .getAllByRole('link', { name: '보관함' })
      .find((a) => a.getAttribute('href') === `/?tag=${work.value}`)
    expect(back).toBeDefined()
    await user.click(back!)
    expect(router.state.location.search).toBe(`?tag=${work.value}`)

    await user.click(await screen.findByRole('link', { name: '조건 지우기' }))
    expect(await screen.findByText('모두 12개')).toBeInTheDocument()
  })

  it('맞는 항목이 없으면 조건을 지우라고 안내한다', async () => {
    renderApp(api, '/?type=video&person=person-001')
    expect(await screen.findByText('조건에 맞는 항목이 없어요.')).toBeInTheDocument()
  })
})
