/** @vitest-environment jsdom */
import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

// jsdom 은 이미지를 불러오거나 canvas 에 그리지 못하므로 가로 400 x 세로 300 사진으로 흉내 냅니다.
vi.mock('../lib/edit/render', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/edit/render')>()),
  loadImage: async () => ({ naturalWidth: 400, naturalHeight: 300 }) as HTMLImageElement,
  drawEdited: () => true,
}))

beforeEach(() => {
  // 목업 저장이 쓰는 canvas 는 jsdom 에 없어서, 이미지를 못 만든 것으로 처리합니다 (원본 주소를 그대로 씀).
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((cb) => cb(null))
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
})

const slider = (name: string) => screen.getByRole('slider', { name: new RegExp(`^${name}`) })

describe('사진 편집', () => {
  it('상세 화면에서 자동 보정을 누르면 분석한 값이 바로 적용된다', async () => {
    const user = userEvent.setup()
    const autoAdjust = vi.spyOn(api, 'autoAdjust')
    const { router } = renderApp(api, '/media/mock-005')
    await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })

    await user.click(screen.getByRole('link', { name: '자동 보정' }))
    expect(router.state.location.pathname).toBe('/media/mock-005/edit')
    const off = await screen.findByRole('button', { name: '자동 보정 끄기' })
    expect(off).toHaveAttribute('aria-pressed', 'true')
    expect(autoAdjust).toHaveBeenCalledTimes(1)
    const auto = await autoAdjust.mock.results[0].value
    expect(slider('대비')).toHaveValue(String(Math.round(auto.adjust.contrast * 100)))
    expect(slider('채도')).toHaveValue(String(Math.round(auto.adjust.saturation * 100)))

    // 끄면 0 으로 돌아가고, 다시 켜면 값을 새로 받는다.
    await user.click(off)
    expect(slider('대비')).toHaveValue('0')
    await user.click(screen.getByRole('button', { name: '자동 보정' }))
    expect(await screen.findByRole('button', { name: '자동 보정 끄기' })).toBeInTheDocument()
    expect(autoAdjust).toHaveBeenCalledTimes(2)
  })

  it('조정·회전·자르기 후 사본으로 저장하면 편집본 화면으로 간다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    const { router } = renderApp(api, '/media/mock-001/edit')
    const save = await screen.findByRole('button', { name: '사본으로 저장' })
    expect(save).toBeDisabled()

    fireEvent.change(slider('밝기'), { target: { value: '25' } })
    expect(screen.getByText('+25')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '오른쪽으로' }))
    await user.click(screen.getByRole('button', { name: '자르기' }))
    // 90° 돌린 사진은 세로(300 x 400)라서 비율 이름도 세로로 보인다
    const ratios = screen.getByRole('radiogroup', { name: '자르기 비율' })
    expect(within(ratios).getByRole('radio', { name: '3:4' })).toBeInTheDocument()
    await user.click(within(ratios).getByRole('radio', { name: '1:1' }))
    await user.click(screen.getByRole('button', { name: '자르기 끝내기' }))

    await user.click(save)
    expect(saveEdit).toHaveBeenCalledWith('mock-001', {
      rotate: 90,
      flipH: false,
      crop: { x: 0, y: 0.125, width: 1, height: 0.75 },
      adjust: { brightness: 0.25, contrast: 0, saturation: 0, warmth: 0 },
      frame: null,
    })

    const created = await saveEdit.mock.results[0].value
    await vi.waitFor(() => expect(router.state.location.pathname).toBe(`/media/${created.id}`))
    expect(
      await screen.findByRole('heading', { name: '서울 야경 남산 편집본', level: 1 }),
    ).toBeVisible()
    await user.click(screen.getByRole('link', { name: '원본 보기' }))
    expect(router.state.location.pathname).toBe('/media/mock-001')
    // 원본은 그대로 남아 있다
    expect(await screen.findByRole('heading', { name: '서울 야경 남산', level: 1 })).toBeVisible()
  })

  it('좌우 반전 뒤에 돌리면 화면에서 본 방향대로 저장된다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    await user.click(await screen.findByRole('button', { name: '좌우 반전' }))
    await user.click(screen.getByRole('button', { name: '오른쪽으로' }))
    await user.click(screen.getByRole('button', { name: '사본으로 저장' }))
    // 회전 → 반전 순서라서 반전된 상태의 오른쪽 회전은 270° 로 저장된다
    expect(saveEdit).toHaveBeenCalledWith(
      'mock-001',
      expect.objectContaining({ rotate: 270, flipH: true, crop: null }),
    )
  })

  it('EXIF 프레임은 사진의 촬영 정보로 채워지고, 고친 글자로 저장된다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    const styles = await screen.findByRole('radiogroup', { name: '프레임 모양' })
    expect(within(styles).getByRole('radio', { name: '없음' })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    await user.click(within(styles).getByRole('radio', { name: '아래 두 줄' }))

    expect(screen.getByRole('textbox', { name: '카메라' })).toHaveValue('Sony ILCE-7M4')
    expect(screen.getByRole('textbox', { name: '렌즈' })).toHaveValue('FE 24-70mm F2.8 GM II')
    const settings = screen.getByRole('textbox', { name: '촬영 정보' })
    expect(settings).toHaveValue('35mm  f/2.8  1/60s  ISO 3200')
    expect(screen.getByText(/EXIF에서 채웠어요/)).toBeInTheDocument()

    await user.clear(settings)
    await user.type(settings, '35mm f/2.8 1/60s ISO 3200 서울')
    await user.click(
      within(screen.getByRole('radiogroup', { name: '프레임 색' })).getByRole('radio', {
        name: '검은색',
      }),
    )
    // 글꼴과 글자 크기
    const fonts = screen.getByRole('radiogroup', { name: '프레임 글꼴' })
    expect(within(fonts).getByRole('radio', { name: /산뜻한/ })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    await user.click(within(fonts).getByRole('radio', { name: /명조/ }))
    fireEvent.change(screen.getByRole('slider', { name: '글자 크기' }), {
      target: { value: '70' },
    })
    expect(screen.getByText('70%')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '사본으로 저장' }))
    expect(saveEdit).toHaveBeenCalledWith('mock-001', {
      rotate: 0,
      flipH: false,
      crop: null,
      adjust: { brightness: 0, contrast: 0, saturation: 0, warmth: 0 },
      frame: {
        style: 'classic',
        background: 'black',
        camera: 'Sony ILCE-7M4',
        lens: 'FE 24-70mm F2.8 GM II',
        settings: '35mm f/2.8 1/60s ISO 3200', // 글꼴에 없는 한글은 빠진다
        font: 'serif',
        textScale: 0.7,
      },
    })
  })

  it('EXIF 가 없는 사진은 직접 적으라고 안내한다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-009/edit')
    const styles = await screen.findByRole('radiogroup', { name: '프레임 모양' })
    await user.click(within(styles).getByRole('radio', { name: '양쪽 정렬' }))
    expect(screen.getByRole('textbox', { name: '카메라' })).toHaveValue('')
    expect(screen.getByText(/읽은 촬영 정보가 없어요/)).toBeInTheDocument()
  })

  it('원본과 편집본을 나란히 보여준다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-001/edit')
    fireEvent.change(await screen.findByRole('slider', { name: /^밝기/ }), {
      target: { value: '30' },
    })
    expect(screen.queryByRole('img', { name: /원본$/ })).not.toBeInTheDocument()

    const compare = screen.getByRole('button', { name: '원본과 나란히 보기' })
    await user.click(compare)
    // 원본과 편집 미리보기가 함께 보인다
    expect(screen.getByRole('img', { name: '서울_야경_남산.jpg 원본' })).toBeInTheDocument()
    expect(
      screen.getByRole('img', { name: '서울_야경_남산.jpg 편집 미리보기' }),
    ).toBeInTheDocument()
    expect(screen.getByText('원본', { selector: 'figcaption' })).toBeInTheDocument()
    expect(screen.getByText('편집', { selector: 'figcaption' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '비교 닫기' }))
    expect(screen.queryByRole('img', { name: '서울_야경_남산.jpg 원본' })).not.toBeInTheDocument()
  })

  it('초기화하면 모든 편집이 사라진다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-001/edit')
    fireEvent.change(await screen.findByRole('slider', { name: /^채도/ }), {
      target: { value: '-40' },
    })
    await user.click(screen.getByRole('button', { name: '초기화' }))
    expect(slider('채도')).toHaveValue('0')
    expect(screen.getByRole('button', { name: '사본으로 저장' })).toBeDisabled()
  })

  it('사진이 아니면 편집 화면 대신 안내를 보여주고, 상세 화면에도 편집 버튼이 없다', async () => {
    renderApp(api, '/media/mock-004/edit')
    expect(await screen.findByRole('alert')).toHaveTextContent('사진만 편집할 수 있어요')

    renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    expect(screen.queryByRole('group', { name: '사진 편집' })).not.toBeInTheDocument()
  })
})
