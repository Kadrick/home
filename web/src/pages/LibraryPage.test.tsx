/** @vitest-environment jsdom */
import { createEvent, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { toaster } from '../components/ui/toaster'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('보관함', () => {
  it('촬영 날짜별로 묶어서 보여주고 전체 개수를 알려준다', async () => {
    renderApp(api)
    expect(await screen.findByText('모두 12개')).toBeInTheDocument()
    const days = within(screen.getByRole('main')).getAllByRole('region')
    expect(days.length).toBeGreaterThan(3)
    const tile = within(days[0]).getByRole('link', { name: '지우_돌잔치_케이크.jpg' })
    expect(within(tile).getByText('지우_돌잔치_케이크')).toBeInTheDocument()
    expect(within(tile).getByText('jpg')).toBeInTheDocument()
    expect(
      within(days[days.length - 1]).getByRole('link', { name: '제주_협재해변.jpg' }),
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
    for (const heading of ['이름', '확장자', '종류', '크기', '촬영 시간']) {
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

  it('처음에는 촬영 날짜순이고 앞뒤 넘기기도 그 순서이며, 업로드 날짜순으로 바꾸면 기억한다', async () => {
    const user = userEvent.setup()
    localStorage.clear()
    const first = renderApp(api)
    await screen.findByText('모두 12개')
    expect(screen.getByRole('combobox', { name: '정렬' })).toHaveValue('taken')
    const day = await screen.findByRole('region', { name: '2025년 8월 3일 일요일' })
    expect(within(day).getByRole('link', { name: '제주_협재해변.jpg' })).toBeInTheDocument()
    expect(screen.getByText(/촬영 날짜가 없는 항목은/)).toBeInTheDocument()

    // 가장 오래전에 찍은 사진이라 맨 끝이다: 다음은 없고 이전만 있다
    await user.click(within(day).getByRole('link', { name: '제주_협재해변.jpg' }))
    expect(await screen.findByRole('button', { name: '다음 항목' })).toBeDisabled()
    await user.click(screen.getByRole('button', { name: '이전 항목' }))
    expect(
      await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 }),
    ).toBeVisible()

    first.unmount()
    const second = renderApp(api)
    await user.selectOptions(await screen.findByRole('combobox', { name: '정렬' }), '업로드 날짜순')
    await screen.findByText('모두 12개')
    const days = within(screen.getByRole('main')).getAllByRole('region')
    expect(within(days[0]).getByRole('link', { name: '서울_야경_남산.jpg' })).toBeInTheDocument()
    expect(screen.queryByText(/촬영 날짜가 없는 항목은/)).not.toBeInTheDocument()

    second.unmount()
    renderApp(api)
    expect(await screen.findByRole('combobox', { name: '정렬' })).toHaveValue('uploaded')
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
    await screen.findByRole('link', { name: '지우_돌잔치_케이크.jpg' })
    expect(screen.queryByRole('link', { name: '제주_협재해변.jpg' })).not.toBeInTheDocument()
    expect(screen.queryByText(/모두/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '더 보기' }))
    await screen.findByRole('link', { name: '할머니댁_뒷산.jpg' })
    await user.click(screen.getByRole('button', { name: '더 보기' }))

    expect(await screen.findByRole('link', { name: '제주_협재해변.jpg' })).toBeInTheDocument()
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

describe('보관함에서 여러 개 고르기', () => {
  // 알림은 한 번에 4개까지만 떠서, 앞 테스트의 것을 치웁니다.
  afterEach(() => toaster.remove())

  async function startSelecting() {
    const user = userEvent.setup()
    renderApp(api)
    await screen.findByText(/^모두 \d+개$/)
    await user.click(screen.getByRole('button', { name: '선택' }))
    return { user, bar: within(screen.getByRole('region', { name: '고른 항목에 할 일' })) }
  }

  it('Shift 로 사이를 모두 고르고, 날짜별·전체로도 고르고, Esc 로 끝낸다', async () => {
    const { user, bar } = await startSelecting()
    const boxes = screen.getAllByRole('checkbox')
    await user.click(boxes[1])
    await user.keyboard('{Shift>}')
    await user.click(boxes[4])
    await user.keyboard('{/Shift}')
    expect(bar.getByText('4개 선택')).toBeInTheDocument()

    await user.click(bar.getByRole('button', { name: '모두 선택' }))
    expect(bar.getByText(`${boxes.length}개 선택`)).toBeInTheDocument()
    await user.click(bar.getByRole('button', { name: '선택 해제' }))
    expect(bar.getByText('0개 선택')).toBeInTheDocument()

    const day = within(screen.getByRole('main'))
      .getAllByRole('region')
      .find((r) => r.tagName === 'SECTION')!
    await user.click(within(day).getByRole('button', { name: /모두 선택/ }))
    const inDay = within(day).getAllByRole('checkbox')
    expect(bar.getByText(`${inDay.length}개 선택`)).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('checkbox', { name: /jpg/ })).not.toBeInTheDocument()
  })

  it('필터를 바꿔서 안 보이는 것은 세지도 지우지도 않는다', async () => {
    const { user, bar } = await startSelecting()
    await user.click(bar.getByRole('button', { name: '모두 선택' }))
    await user.click(screen.getByRole('link', { name: '사진' }))
    await screen.findByText(/^사진 \d+개$/)
    const shown = screen.getAllByRole('checkbox').length
    const now = within(screen.getByRole('region', { name: '고른 항목에 할 일' }))
    expect(now.getByText(`${shown}개 선택`)).toBeInTheDocument()
  })

  it('한 번에 공개하고 비공개로 바꾼다. 공개할 수 없는 형식은 뺀다', async () => {
    const setPublic = vi.spyOn(api, 'setPublic')
    const { user, bar } = await startSelecting()
    const total = screen.getAllByRole('checkbox').length
    await user.click(bar.getByRole('button', { name: '모두 선택' }))
    await user.click(bar.getByRole('button', { name: '공개' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    const n = Number(/^(\d+)개를 갤러리에/.exec(dialog.getByRole('heading').textContent!)![1])
    expect(n).toBeGreaterThan(0)
    expect(dialog.getByText(new RegExp(`형식 ${total - n}개는 빼고`))).toBeInTheDocument()
    await user.click(dialog.getByRole('button', { name: '공개' }))
    expect(await screen.findByText(`${n}개를 갤러리에 공개했어요`)).toBeInTheDocument()
    expect(setPublic).toHaveBeenCalledTimes(n)
    expect(setPublic.mock.calls.every(([, value]) => value)).toBe(true)
    const [id] = setPublic.mock.calls[0]

    await user.click(screen.getByRole('button', { name: '선택' }))
    const again = within(screen.getByRole('region', { name: '고른 항목에 할 일' }))
    await user.click(again.getByRole('button', { name: '모두 선택' }))
    await user.click(again.getByRole('button', { name: '비공개' }))
    const off = within(await screen.findByRole('alertdialog'))
    await user.click(off.getByRole('button', { name: '비공개' }))
    expect(await screen.findByText(`${n}개를 비공개로 바꿨어요`)).toBeInTheDocument()
    expect((await api.getPublic(id)).public).toBe(false)
  })

  it('일부가 실패하면 실패한 것만 고른 채로 남겨 다시 해 볼 수 있다', async () => {
    const { user, bar } = await startSelecting()
    const [a, b] = screen.getAllByRole('checkbox')
    await user.click(a)
    await user.click(b)
    vi.spyOn(api, 'remove')
      .mockRejectedValueOnce(new ApiError(500, 'internal', '서버 오류'))
      .mockResolvedValueOnce(undefined)
      .mockResolvedValueOnce(undefined)
    await user.click(bar.getByRole('button', { name: '삭제' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    await user.click(dialog.getByRole('button', { name: '삭제' }))
    expect(await dialog.findByRole('alert')).toHaveTextContent('1개는 하지 못했어요')
    expect(bar.getByText('1개 선택')).toBeInTheDocument()

    await user.click(dialog.getByRole('button', { name: '삭제' }))
    await vi.waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  // 목업에서 정말로 지우므로 마지막에 둡니다.
  it('고른 것만 몇 개인지 확인받고 지운다. 취소하면 그대로 둔다', async () => {
    const remove = vi.spyOn(api, 'remove')
    const { user, bar } = await startSelecting()
    expect(bar.getByRole('button', { name: '삭제' })).toBeDisabled()

    await user.click(screen.getByRole('checkbox', { name: '서울_야경_남산.jpg' }))
    await user.click(screen.getByRole('checkbox', { name: '할머니댁_뒷산.jpg' }))
    expect(screen.getByRole('checkbox', { name: '할머니댁_뒷산.jpg' })).toBeChecked()
    expect(bar.getByText('2개 선택')).toBeInTheDocument()

    await user.click(bar.getByRole('button', { name: '삭제' }))
    let dialog = within(await screen.findByRole('alertdialog', { name: '2개를 삭제할까요?' }))
    await user.click(dialog.getByRole('button', { name: '취소' }))
    expect(remove).not.toHaveBeenCalled()

    await user.click(bar.getByRole('button', { name: '삭제' }))
    dialog = within(await screen.findByRole('alertdialog', { name: '2개를 삭제할까요?' }))
    await user.click(dialog.getByRole('button', { name: '삭제' }))

    expect(await screen.findByText('모두 10개')).toBeInTheDocument()
    expect(remove).toHaveBeenCalledTimes(2)
    expect(await screen.findByText('2개를 삭제했어요')).toBeInTheDocument()
    // 끝나면 다시 상세로 가는 링크가 된다.
    expect(screen.queryByRole('checkbox', { name: /jpg/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: '서울_야경_남산.jpg' })).not.toBeInTheDocument()
  })
})
