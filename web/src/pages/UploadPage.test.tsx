/** @vitest-environment jsdom */
import { createEvent, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError, UploadCanceledError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

const file = (name: string, type: string, size = 1024) =>
  new File([new Uint8Array(size)], name, { type })

function fileInput(container: HTMLElement) {
  return container.querySelector<HTMLInputElement>('input[type=file]')!
}

function row(name: string) {
  return screen.getByText(name).closest('li')!
}

describe('올리기', () => {
  it('고른 파일을 올리고, 끝나면 보관함에 나타난다', async () => {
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

    expect(await screen.findByText('서버 업로드 한도보다 큰 파일이에요.')).toBeInTheDocument()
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
    expect(upload).toHaveBeenCalledWith(dropped, expect.anything())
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
})
