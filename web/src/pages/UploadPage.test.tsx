/** @vitest-environment jsdom */
import { act, createEvent, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError, UploadCanceledError } from '../api'
import { takeSharedFiles } from '../pwa/sharedFiles'
import { renderApp } from '../test/renderApp'
import { pretendScreen, restoreScreen } from '../test/screen'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
vi.mock('../pwa/sharedFiles', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../pwa/sharedFiles')>()),
  takeSharedFiles: vi.fn(async () => []),
}))

const file = (name: string, type: string, size = 1024) =>
  new File([new Uint8Array(size)], name, { type })

function fileInput(container: HTMLElement) {
  return container.querySelector<HTMLInputElement>('input[type=file]')!
}

function row(name: string) {
  return screen.getByText(name).closest('li')!
}

describe('올리기', () => {
  it('고른 파일을 올리고, 끝나면 알림을 띄우고 보관함에 나타난다', async () => {
    pretendScreen('wide') // 사이드바 메뉴에 올리는 개수가 숫자로 보이는 폭
    const user = userEvent.setup()
    const { container } = renderApp(api, '/upload')

    await user.upload(fileInput(container), [
      file('가족모임.mp4', 'video/mp4'),
      file('트리.jpg', 'image/jpeg'),
    ])

    expect(screen.getByRole('heading', { name: '올리는 파일' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /올리기/ })).toHaveTextContent('2')
    await vi.waitFor(() => expect(row('트리.jpg')).toHaveTextContent('올렸어요'), {
      timeout: 4000,
    })
    await vi.waitFor(() => expect(row('가족모임.mp4')).toHaveTextContent('올렸어요'), {
      timeout: 4000,
    })
    expect(within(row('트리.jpg')).getByRole('link', { name: '보기' })).toBeInTheDocument()
    expect(await screen.findByText('2개를 올렸어요')).toBeInTheDocument()
    restoreScreen()

    await user.click(screen.getByRole('link', { name: '보관함' }))
    expect(await screen.findByRole('link', { name: '트리.jpg' })).toBeInTheDocument()
  })

  it('한도보다 큰 파일은 이유를 보여주고 다시 올릴 수 있다', async () => {
    const user = userEvent.setup()
    const upload = vi
      .spyOn(api, 'upload')
      .mockRejectedValueOnce(new ApiError(413, 'too_large', 'too large'))
    const { container } = renderApp(api, '/upload')

    await user.upload(fileInput(container), file('큰영상.mkv', 'video/x-matroska'))

    await vi.waitFor(() =>
      expect(row('큰영상.mkv')).toHaveTextContent('서버 업로드 한도보다 큰 파일이에요.'),
    )
    // 어느 화면에 있든 알 수 있게 알림도 뜹니다.
    expect(await screen.findByText('올리지 못했어요: 큰영상.mkv')).toBeInTheDocument()
    await user.click(within(row('큰영상.mkv')).getByRole('button', { name: '다시 올리기' }))
    await vi.waitFor(() => expect(upload).toHaveBeenCalledTimes(2))
  })

  it('올리는 중에 취소할 수 있다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'upload').mockImplementation(
      (_file, options) =>
        new Promise((_resolve, reject) => {
          options?.signal?.addEventListener('abort', () => reject(new UploadCanceledError()))
        }),
    )
    const { container } = renderApp(api, '/upload')

    await user.upload(fileInput(container), file('긴영상.mp4', 'video/mp4'))
    await user.click(within(row('긴영상.mp4')).getByRole('button', { name: '취소' }))

    expect(row('긴영상.mp4')).toHaveTextContent('취소했어요')
    expect(within(row('긴영상.mp4')).getByRole('button', { name: '다시 올리기' })).toBeVisible()
  })

  it('끌어다 놓은 파일도 올리고, 끌어오는 동안 안내 문구가 바뀐다', async () => {
    const upload = vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    renderApp(api, '/upload')
    const screenEl = screen.getByText('파일을 여기로 끌어다 놓으세요').parentElement!
    const dropped = file('드론.mp4', 'video/mp4')
    const dataTransfer = { types: ['Files'], files: [dropped], dropEffect: 'none' }

    fireEvent(screenEl, Object.assign(createEvent.dragEnter(screenEl), { dataTransfer }))
    expect(screen.getByText('놓으면 바로 올라가요')).toBeInTheDocument()

    fireEvent(screenEl, Object.assign(createEvent.drop(screenEl), { dataTransfer }))
    expect(screen.getByText('파일을 여기로 끌어다 놓으세요')).toBeInTheDocument()
    expect(screen.getByText('드론.mp4')).toBeInTheDocument()
    await vi.waitFor(() => expect(upload).toHaveBeenCalledWith(dropped, expect.anything()))
  })

  it('빈 보관함에 파일을 고르면 올리기 화면으로 넘어간다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'list').mockResolvedValue({ items: [], nextCursor: null })
    vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    const { container, router } = renderApp(api, '/')
    await screen.findByText('첫 파일을 올려서 보관함을 채워 보세요')

    await user.upload(fileInput(container), file('첫사진.jpg', 'image/jpeg'))

    expect(router.state.location.pathname).toBe('/upload')
    expect(await screen.findByText('첫사진.jpg')).toBeInTheDocument()
  })

  it('휴대폰에서는 사진·영상 고르기와 카메라 버튼을 따로 준다', async () => {
    const user = userEvent.setup()
    const upload = vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    const { container } = renderApp(api, '/upload')
    const inputs = [...container.querySelectorAll<HTMLInputElement>('input[type=file]')]

    const photos = inputs.find((i) => i.accept === 'image/*,video/*' && !i.hasAttribute('capture'))
    const camera = inputs.find((i) => i.getAttribute('capture') === 'environment')
    expect(photos?.multiple).toBe(true)
    expect(camera?.accept).toBe('image/*,video/*')
    expect(screen.getByRole('button', { name: '사진·영상 고르기' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '카메라로 찍기' })).toBeInTheDocument()

    await user.upload(camera!, file('IMG_0042.HEIC', 'image/heic'))
    expect(screen.getByText('IMG_0042.HEIC')).toBeInTheDocument()
    expect(upload).toHaveBeenCalledTimes(1)
  })
})

describe('보정값 올리기', () => {
  const values = new File(['{"items":[{"name":"a.jpg","adjust":{"brightness":0.2}}]}'], 'v.json')
  const missing = { matched: [], missing: ['a.jpg'] }
  const found = { matched: [{ name: 'a.jpg', mediaId: '1', mediaName: 'a.jpg' }], missing: [] }

  it('사진과 함께 놓으면 사진을 다 올린 뒤에 보정값을 보낸다', async () => {
    const user = userEvent.setup()
    let finish = () => {}
    const upload = vi.spyOn(api, 'upload').mockImplementation(
      (_file, options) =>
        new Promise((_resolve, reject) => {
          finish = () => reject(new UploadCanceledError())
          options?.signal?.addEventListener('abort', finish)
        }),
    )
    const send = vi.spyOn(api, 'importAnswers').mockResolvedValue(found)
    const { container, router } = renderApp(api, '/upload')
    let card = screen.getByRole('region', { name: '보정값 올리기' })

    await user.upload(fileInput(container), [file('a.jpg', 'image/jpeg'), values])
    expect(await within(card).findByText(/사진을 다 올린 뒤에/)).toBeInTheDocument()
    expect(send).not.toHaveBeenCalled()
    // 기다리는 동안 다른 화면에 다녀와도 잊지 않는다
    await act(() => router.navigate('/people'))
    finish()
    await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
    await act(() => router.navigate('/upload'))
    card = screen.getByRole('region', { name: '보정값 올리기' })
    expect(await within(card).findByText('1장의 보정값을 가져왔어요.')).toBeInTheDocument()
    expect(send).toHaveBeenCalledOnce()
    expect(upload).toHaveBeenCalledOnce() // JSON 은 파일로 올리지 않는다
  })

  it('이름이 같은 파일을 어떻게 할지 고르기 전에는 보내지 않는다', async () => {
    const user = userEvent.setup()
    const send = vi.spyOn(api, 'importAnswers').mockResolvedValue(found)
    const { container } = renderApp(api, '/upload')
    await user.upload(fileInput(container), [file('제주_협재해변.jpg', 'image/jpeg'), values])
    const dialog = await screen.findByRole('dialog')
    expect(await screen.findByText(/사진을 다 올린 뒤에/)).toBeInTheDocument()
    expect(send).not.toHaveBeenCalled()
    await user.click(within(dialog).getByRole('button', { name: '건너뛰기' }))
    await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
  })

  it('사진을 못 찾으면 이름을 알려주고 다시 찾을 수 있다', async () => {
    const user = userEvent.setup()
    const send = vi
      .spyOn(api, 'importAnswers')
      .mockResolvedValueOnce(missing)
      .mockResolvedValue(found)
    renderApp(api, '/upload')
    const card = screen.getByRole('region', { name: '보정값 올리기' })
    await user.upload(within(card).getByLabelText('가져올 보정값 파일'), values)
    expect(await within(card).findByText(/먼저 올려 주세요: a.jpg/)).toBeInTheDocument()
    await user.click(within(card).getByRole('button', { name: '다시 찾기' }))
    expect(await within(card).findByText('1장의 보정값을 가져왔어요.')).toBeInTheDocument()
    expect(send).toHaveBeenCalledTimes(2)
  })

  it('보정값이 아닌 JSON 은 보통 파일로 올린다', async () => {
    const user = userEvent.setup()
    const upload = vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    const { container } = renderApp(api, '/upload')
    await user.upload(fileInput(container), new File(['{"a":1}'], 'memo.json'))
    expect(await screen.findByText('memo.json')).toBeInTheDocument()
    expect(upload).toHaveBeenCalledOnce()
  })
})

describe('이름이 같은 파일 올리기', () => {
  const NAME = '제주_협재해변.jpg'
  const open = async () => {
    const user = userEvent.setup()
    const app = renderApp(api, '/upload')
    return { user, ...app }
  }

  it('두 파일을 나란히 보여주고, 대치하면 옛 파일이 사라진다', async () => {
    const { user, container } = await open()
    const before = (await api.list({ limit: 200 })).items.find((m) => m.name === NAME)!
    await user.upload(fileInput(container), file(NAME, 'image/jpeg'))

    const dialog = await screen.findByRole('dialog', { name: '같은 이름의 파일이 이미 있어요' })
    expect(within(dialog).getByText('보관함에 있는 파일')).toBeInTheDocument()
    expect(within(dialog).getByText('지금 올리는 파일')).toBeInTheDocument()
    expect(dialog).toHaveTextContent('새 파일이 훨씬 작아요.')
    expect(within(dialog).queryByRole('checkbox')).not.toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: '대치하기' }))

    await vi.waitFor(() => expect(row(NAME)).toHaveTextContent('대치했어요'), { timeout: 4000 })
    const same = (await api.list({ limit: 200 })).items.filter((m) => m.name === NAME)
    expect(same).toHaveLength(1)
    expect(same[0].id).not.toBe(before.id)
  })

  it('나머지도 똑같이 건너뛸 수 있다', async () => {
    const { user, container } = await open()
    const upload = vi.spyOn(api, 'upload')
    const names = ['여의도_벚꽃길.jpg', '할머니댁_뒷산.jpg']
    await user.upload(
      fileInput(container),
      names.map((n) => file(n, 'image/jpeg')),
    )
    const dialog = await screen.findByRole('dialog')
    await user.click(
      within(dialog).getByRole('checkbox', { name: '같은 경우인 나머지 1개도 똑같이 하기' }),
    )
    await user.click(within(dialog).getByRole('button', { name: '건너뛰기' }))

    await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    for (const n of names) expect(row(n)).toHaveTextContent('건너뛰었어요')
    expect(upload).not.toHaveBeenCalled()
  })

  it('다른 사진이면 지워진다고 알리고, 창을 닫으면 목록에서 다시 고를 수 있다', async () => {
    const old = (await api.list({ limit: 1 })).items[0]
    vi.spyOn(api, 'takenNames').mockResolvedValue(['DSC1.JPG'])
    vi.spyOn(api, 'compareUpload').mockResolvedValue({ media: old, kind: 'different', count: 2 })
    const { user, container } = await open()
    await user.upload(fileInput(container), file('DSC1.JPG', 'image/jpeg'))

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('이름만 같은 다른 사진이에요.')
    expect(dialog).toHaveTextContent('되돌릴 수 없어요')
    await user.keyboard('{Escape}')
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await user.click(within(row('DSC1.JPG')).getByRole('button', { name: '고르기' }))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })
})

describe('공유 메뉴로 올리기', () => {
  it('갤러리에서 공유한 파일을 대기열에 넣고 주소에서 표시를 지운다', async () => {
    const upload = vi.spyOn(api, 'upload').mockImplementation(() => new Promise(() => {}))
    vi.mocked(takeSharedFiles).mockResolvedValueOnce([
      file('DSC00012.JPG', 'image/jpeg'),
      file('IMG_0001.MOV', 'video/quicktime'),
    ])
    const { router } = renderApp(api, '/upload?shared=2')

    expect(await screen.findByText('공유한 파일 2개를 올리고 있어요.')).toBeInTheDocument()
    expect(screen.getByText('DSC00012.JPG')).toBeInTheDocument()
    expect(screen.getByText('IMG_0001.MOV')).toBeInTheDocument()
    expect(upload).toHaveBeenCalledTimes(2)
    await vi.waitFor(() => expect(router.state.location.search).toBe(''))
    expect(takeSharedFiles).toHaveBeenCalledTimes(1)
  })

  it('공유를 받지 못했으면 다시 고르라고 안내한다', async () => {
    renderApp(api, '/upload?shared=failed')
    expect(
      await screen.findByText('공유한 파일을 받지 못했어요. 아래에서 다시 골라 주세요.'),
    ).toBeInTheDocument()
  })

  it('보관된 파일이 없으면 그렇게 알려준다', async () => {
    renderApp(api, '/upload?shared=1')
    expect(
      await screen.findByText('공유한 파일을 찾지 못했어요. 아래에서 다시 골라 주세요.'),
    ).toBeInTheDocument()
  })
})
