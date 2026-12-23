/** @vitest-environment jsdom */
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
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

/** 도구 탭을 엽니다. 자르기 탭은 사진을 불러온 뒤에 열립니다. */
async function openTab(user: ReturnType<typeof userEvent.setup>, name: string) {
  const tab = await screen.findByRole('tab', { name })
  await vi.waitFor(() => expect(tab).toBeEnabled())
  await user.click(tab)
  expect(tab).toHaveAttribute('aria-selected', 'true')
}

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

  it('자동 보정이 내 편집을 배운 값이면 몇 장을 배웠는지 알려 준다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'autoAdjust').mockResolvedValueOnce({
      adjust: { brightness: 0.3, contrast: -0.1, saturation: 0, warmth: 0 },
      method: 'personal-v1',
      samples: 12,
    })
    renderApp(api, '/media/mock-001/edit')
    expect(
      await screen.findByText(/사진을 분석해서 알맞게|밝기 분포와 색을 분석/),
    ).toBeInTheDocument()

    await user.click(await screen.findByRole('button', { name: '자동 보정' }))
    expect(await screen.findByText(/내가 저장한 편집 12장을 배워서 맞췄어요/)).toBeInTheDocument()
    expect(slider('밝기')).toHaveValue('30')
    expect(slider('대비')).toHaveValue('-10')
  })

  it('배운 편집이 없으면 Claude 에게 처음 10장을 맡길 수 있다', async () => {
    const user = userEvent.setup()
    const bootstrap = vi.spyOn(api, 'bootstrapAutoAdjust')
    renderApp(api, '/media/mock-001/edit')

    await user.click(await screen.findByRole('button', { name: 'Claude에게 10장 맡기기' }))
    expect(bootstrap).toHaveBeenCalledWith(10)
    expect(await screen.findByText(/Claude가 정해 준 \d+장으로 먼저 배웠어요/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Claude에게 10장 맡기기' })).not.toBeInTheDocument()
  })

  it('이미 편집한 사진이 많아도 Claude 의 정답을 받은 적이 없으면 맡길 수 있다', async () => {
    vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({
      mode: 'command',
      method: 'personal-v1',
      samples: 12,
      available: 12,
      seeds: 0,
      training: false,
      teacher: 'claude-opus-5-5',
    })
    renderApp(api, '/media/mock-001/edit')
    expect(
      await screen.findByRole('button', { name: 'Claude에게 10장 맡기기' }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/아직 배운 편집이 없어요/)).not.toBeInTheDocument()
  })

  it('Claude 의 정답과 편집을 이미 충분히 배웠으면 버튼을 다시 보이지 않는다', async () => {
    const status = vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({
      mode: 'command',
      method: 'personal-v1',
      samples: 22,
      available: 22,
      seeds: 10,
      training: false,
      teacher: 'claude-opus-5-5',
    })
    renderApp(api, '/media/mock-001/edit')
    await screen.findByRole('button', { name: '자동 보정' })
    await waitFor(() => expect(status).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('button', { name: /Claude에게/ })).not.toBeInTheDocument()
  })

  it('편집이 많은데 Claude 가 모두 실패하면 이유와 함께 다시 시도할 수 있다', async () => {
    vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({
      mode: 'command',
      method: 'personal-v1',
      samples: 12,
      available: 12,
      seeds: 0,
      training: false,
      teacher: 'claude-opus-5-5',
      bootstrap: { running: false, total: 10, done: 0, failed: 10, error: 'claude api 401' },
    })
    renderApp(api, '/media/mock-001/edit')
    expect(await screen.findByText(/Claude에게 받지 못했어요: claude api 401/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Claude에게 10장 맡기기' })).toBeEnabled()
    expect(screen.queryByText(/먼저 배웠어요|함께 배웠어요/)).not.toBeInTheDocument()
  })

  it('보정값을 파일로 저장하고 불러온다', async () => {
    const user = userEvent.setup()
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    renderApp(api, '/media/mock-001/edit')
    const save = await screen.findByRole('button', { name: '파일로 저장' })
    expect(save).toBeDisabled()

    const pick = (text: string) =>
      user.upload(
        screen.getByLabelText('불러올 보정값 파일'),
        new File([text], 'v.json', { type: 'application/json' }),
      )
    await pick('{"items":[{"name":"x.jpg","adjust":{"brightness":0.3},"grade":{"exposure":0.2}}]}')
    await waitFor(() => expect(slider('밝기')).toHaveValue('30'))
    expect(slider('노출')).toHaveValue('20')
    await waitFor(() => expect(save).toBeEnabled())
    await user.click(save)
    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toMatch(/-보정값\.json$/)

    await pick('{"items":[{"name":"x.jpg","adjust":{}},{"name":"y.jpg","adjust":{}}]}')
    expect(await screen.findByText(/이 사진의 보정값이 없어요/)).toBeInTheDocument()
    expect(slider('밝기')).toHaveValue('30')
  })

  it('학습기나 Claude 가 꺼져 있으면 Claude 버튼을 보이지 않는다', async () => {
    vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({
      mode: 'builtin',
      method: 'auto-levels-v1',
      samples: 0,
      available: 0,
      seeds: 0,
      training: false,
    })
    renderApp(api, '/media/mock-001/edit')
    await screen.findByRole('button', { name: '자동 보정' })
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('button', { name: /Claude에게/ })).not.toBeInTheDocument()
  })

  it('Claude 가 정답을 만드는 중이면 진행 막대를 보여 준다', async () => {
    vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({
      mode: 'command',
      method: 'auto-levels-v1',
      samples: 0,
      available: 3,
      seeds: 3,
      training: false,
      teacher: 'claude-opus-5-5',
      bootstrap: { running: true, total: 10, done: 3, failed: 1 },
    })
    renderApp(api, '/media/mock-001/edit')
    const bar = await screen.findByRole('progressbar', { name: 'Claude 처음 정답 만들기' })
    expect(bar).toHaveAttribute('aria-valuenow', '40')
    expect(screen.getByText(/\(4\/10\)/)).toBeInTheDocument()
  })

  it('조정·회전·자르기 후 사본으로 저장하면 편집본 화면으로 간다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    const { router } = renderApp(api, '/media/mock-001/edit')
    const save = await screen.findByRole('button', { name: '사본으로 저장' })
    expect(save).toBeDisabled()

    fireEvent.change(slider('밝기'), { target: { value: '25' } })
    expect(screen.getByText('+25')).toBeInTheDocument()

    await openTab(user, '자르기')
    await user.click(screen.getByRole('button', { name: '오른쪽으로' }))
    // 90° 돌린 사진은 세로(300 x 400)라서 비율 이름도 세로로 보인다
    const ratios = screen.getByRole('radiogroup', { name: '자르기 비율' })
    expect(within(ratios).getByRole('radio', { name: '3:4' })).toBeInTheDocument()
    await user.click(within(ratios).getByRole('radio', { name: '1:1' }))

    await user.click(save)
    expect(saveEdit).toHaveBeenCalledWith('mock-001', {
      rotate: 90,
      flipH: false,
      crop: { x: 0, y: 0.125, width: 1, height: 0.75 },
      adjust: { brightness: 0.25, contrast: 0, saturation: 0, warmth: 0 },
      frame: null,
      resize: null,
      output: null,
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

  it('전문 보정: 톤·색상별·곡선 값이 grade 로 저장되고 기본 값은 그대로다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    const save = await screen.findByRole('button', { name: '사본으로 저장' })

    fireEvent.change(slider('노출'), { target: { value: '25' } })
    expect(screen.getByText('+0.50')).toBeInTheDocument() // EV 로 보여 준다
    fireEvent.change(slider('하이라이트'), { target: { value: '-40' } })
    fireEvent.change(slider('틴트'), { target: { value: '10' } })
    fireEvent.change(slider('틴트'), { target: { value: '0' } }) // 되돌린 값은 보내지 않는다

    // 색상별은 피부색인 주황으로 시작한다
    await user.click(screen.getByText('색상별'))
    const colors = await screen.findByRole('radiogroup', { name: '조정할 색' })
    expect(within(colors).getByRole('radio', { name: '주황' })).toBeChecked()
    fireEvent.change(slider('밝기'), { target: { value: '30' } })
    await user.click(within(colors).getByRole('radio', { name: '파랑' }))
    fireEvent.change(slider('채도'), { target: { value: '-20' } })
    expect(within(colors).getByRole('radio', { name: '주황 (바꿈)' })).toBeInTheDocument()

    // 곡선: 화살표 키로 끝점을 옮긴다
    await user.click(screen.getByText('곡선'))
    const point = await screen.findByRole('slider', { name: '곡선 점 1' })
    fireEvent.keyDown(point, { key: 'ArrowUp', shiftKey: true })
    expect(point).toHaveAttribute('aria-valuetext', '입력 0, 출력 5')

    await vi.waitFor(() => expect(save).toBeEnabled())
    await user.click(save)
    expect(saveEdit.mock.calls[0][1]).toMatchObject({
      adjust: { brightness: 0, contrast: 0, saturation: 0, warmth: 0 },
      grade: {
        exposure: 0.25,
        highlights: -0.4,
        mixer: { orange: { luminance: 0.3 }, blue: { saturation: -0.2 } },
        curves: {
          rgb: [
            { x: 0, y: 0.05 },
            { x: 1, y: 1 },
          ],
        },
      },
    })
    expect(saveEdit.mock.calls[0][1].grade).not.toHaveProperty('tint')
  })

  it('자동 보정이 전문 보정까지 추천하면 함께 넣고, 끄면 그 전 값으로 돌아간다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'autoAdjust').mockResolvedValue({
      adjust: { brightness: 0.05, contrast: 0, saturation: 0, warmth: 0 },
      grade: { exposure: 0.3, highlights: -0.2 },
      method: 'personal-v1',
      samples: 12,
    })
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    const on = await screen.findByRole('button', { name: '자동 보정' })
    fireEvent.change(slider('그림자'), { target: { value: '45' } })
    await user.click(on)
    const off = await screen.findByRole('button', { name: '자동 보정 끄기' })
    expect(slider('노출')).toHaveValue('30')
    expect(slider('그림자')).toHaveValue('0')
    await user.click(off)
    expect(slider('노출')).toHaveValue('0')
    expect(slider('그림자')).toHaveValue('45')

    await user.click(screen.getByRole('button', { name: '자동 보정' }))
    await screen.findByRole('button', { name: '자동 보정 끄기' })
    fireEvent.change(slider('노출'), { target: { value: '40' } }) // 더 다듬으면 자동 상태가 아니다
    expect(screen.getByRole('button', { name: '자동 보정' })).toBeInTheDocument()
    const save = screen.getByRole('button', { name: '사본으로 저장' })
    await vi.waitFor(() => expect(save).toBeEnabled())
    await user.click(save)
    expect(saveEdit.mock.calls[0][1]).toMatchObject({
      adjust: { brightness: 0.05 },
      grade: { exposure: 0.4, highlights: -0.2 },
    })
  })

  it('빠른 보정을 끄면 그 전에 맞춘 값으로 돌아간다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-001/edit')
    const look = await screen.findByRole('button', { name: '피부 밝게' })
    fireEvent.change(slider('그림자'), { target: { value: '45' } })
    await user.click(look)
    expect(look).toHaveAttribute('aria-pressed', 'true')
    expect(slider('그림자')).toHaveValue('20')
    expect(slider('하이라이트')).toHaveValue('-20')
    await user.click(look)
    expect(slider('그림자')).toHaveValue('45')
    expect(slider('하이라이트')).toHaveValue('0')
    await user.click(screen.getByRole('button', { name: '초기화' }))
    expect(slider('그림자')).toHaveValue('0')
  })

  it('좌우 반전 뒤에 돌리면 화면에서 본 방향대로 저장된다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    await openTab(user, '자르기')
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
    await openTab(user, '프레임')
    const kinds = await screen.findByRole('radiogroup', { name: '프레임 종류' })
    const positions = screen.getByRole('radiogroup', { name: 'EXIF 정보 위치' })
    expect(within(kinds).getByRole('radio', { name: '없음' })).toBeChecked()
    expect(within(positions).getByRole('radio', { name: '넣지 않기' })).toBeChecked()
    expect(screen.queryByRole('textbox', { name: '카메라' })).not.toBeInTheDocument()

    // 흰색을 고르면 기본으로 사진 아래에 촬영 정보를 넣는다
    await user.click(within(kinds).getByRole('radio', { name: '흰색' }))
    expect(within(positions).getByRole('radio', { name: '아래' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: '카메라' })).toHaveValue('Sony ILCE-7M4')
    expect(screen.getByRole('textbox', { name: '렌즈' })).toHaveValue('FE 24-70mm F2.8 GM II')
    const settings = screen.getByRole('textbox', { name: '촬영 정보' })
    expect(settings).toHaveValue('35mm  f/2.8  1/60s  ISO 3200')
    expect(screen.getByText(/EXIF에서 채웠어요/)).toBeInTheDocument()

    await user.clear(settings)
    await user.type(settings, '35mm f/2.8 1/60s ISO 3200 서울')
    await user.click(within(kinds).getByRole('radio', { name: '검은색' }))
    await user.click(within(positions).getByRole('radio', { name: '위' }))
    const aligns = screen.getByRole('radiogroup', { name: '정렬' })
    expect(within(aligns).getByRole('radio', { name: '가운데' })).toBeChecked()
    await user.click(within(aligns).getByRole('radio', { name: '왼쪽' }))
    fireEvent.change(screen.getByRole('slider', { name: '테두리 두께' }), {
      target: { value: '0' },
    })
    expect(screen.getByRole('slider', { name: '테두리 두께' })).toHaveAttribute(
      'aria-valuetext',
      '테두리 없이 글자 띠만',
    )
    // 글꼴과 글자 크기
    const fonts = screen.getByRole('radiogroup', { name: '프레임 글꼴' })
    expect(within(fonts).getByRole('radio', { name: /산뜻한/ })).toBeChecked()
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
        background: 'black',
        position: 'top',
        align: 'left',
        camera: 'Sony ILCE-7M4',
        lens: 'FE 24-70mm F2.8 GM II',
        settings: '35mm f/2.8 1/60s ISO 3200', // 글꼴에 없는 한글은 빠진다
        font: 'serif',
        textScale: 0.7,
        padding: 0,
      },
      resize: null,
      output: null,
    })
  })

  it('패널은 탭으로 나뉘어 한 번에 한 묶음만 보이고, 원본 크기와 파일 크기를 보여 준다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-001/edit')
    const info = await screen.findByLabelText('원본 정보')
    await vi.waitFor(() => expect(info).toHaveTextContent('400 × 300 px'))
    expect(info).toHaveTextContent(/MB|KB/)
    expect(info).toHaveTextContent('JPEG')

    // 처음엔 색 탭만: 프레임·자르기 도구는 없다
    expect(slider('밝기')).toBeInTheDocument()
    expect(screen.queryByRole('radiogroup', { name: '프레임 종류' })).not.toBeInTheDocument()
    expect(screen.queryByRole('radiogroup', { name: '자르기 비율' })).not.toBeInTheDocument()
    await openTab(user, '프레임')
    await vi.waitFor(() =>
      expect(screen.queryByRole('slider', { name: /^밝기/ })).not.toBeInTheDocument(),
    )
    expect(screen.getByRole('radiogroup', { name: '프레임 종류' })).toBeInTheDocument()
    // 저장 줄은 탭과 상관없이 늘 보이고, 저장할 크기·형식을 알려 준다
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('400 × 300 px')
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('JPEG 92')
  })

  it('픽셀 크기로 자르면 그 비율로 틀을 맞추고 그 크기로 저장한다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    await openTab(user, '자르기')
    // 지금 자른 영역(전체)이 입력 칸의 안내 값으로 보인다
    const width = screen.getByRole('textbox', { name: '가로' })
    const height = screen.getByRole('textbox', { name: '세로' })
    expect(width).toHaveAttribute('placeholder', '400')
    expect(height).toHaveAttribute('placeholder', '300')

    // 200 x 200: 정사각형으로 가운데를 잘라 줄여서 저장
    await user.type(width, '200')
    await user.type(height, '2x00') // 숫자가 아닌 글자는 빠진다
    expect(height).toHaveValue('200')
    expect(screen.getByText(/자른 영역 300 × 300 px → 200 × 200 px로 줄여서/)).toBeInTheDocument()
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('200 × 200 px')

    // 가로·세로 바꾸기, 자주 쓰는 크기
    await user.click(screen.getByRole('button', { name: /인스타 세로/ }))
    expect(screen.getByRole('button', { name: /인스타 세로/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    await user.click(screen.getByRole('button', { name: '가로 세로 바꾸기' }))
    expect(width).toHaveValue('1350')
    expect(screen.getByText(/키워서/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '사본으로 저장' }))
    const recipe = saveEdit.mock.calls[0][1]
    expect(recipe.resize).toEqual({ width: 1350, height: 1080 })
    // 1350:1080 = 1.25 → 400 x 300 사진에서 375 x 300
    expect(recipe.crop?.width).toBeCloseTo(375 / 400, 3)
    expect(recipe.crop?.height).toBe(1)
  })

  it('비율을 고르면 픽셀 크기 지정이 풀린다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-001/edit')
    await openTab(user, '자르기')
    await user.click(screen.getByRole('button', { name: /정사각형/ }))
    expect(screen.getByRole('button', { name: '크기 지정 끄기' })).toBeInTheDocument()
    const ratios = screen.getByRole('radiogroup', { name: '자르기 비율' })
    await user.click(within(ratios).getByRole('radio', { name: '4:3' }))
    expect(screen.queryByRole('button', { name: '크기 지정 끄기' })).not.toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: '가로' })).toHaveValue('')
  })

  it('저장 형식·품질과 긴 변 크기를 골라 변환만 해도 저장할 수 있다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    const { router } = renderApp(api, '/media/mock-001/edit')
    const save = await screen.findByRole('button', { name: '사본으로 저장' })
    await openTab(user, '형식·크기')
    const formats = screen.getByRole('radiogroup', { name: '저장 형식' })
    expect(within(formats).getByRole('radio', { name: 'JPEG' })).toBeChecked()
    expect(save).toBeDisabled()

    await user.click(within(formats).getByRole('radio', { name: 'WebP' }))
    expect(save).toBeEnabled()
    expect(screen.getByText(/촬영 정보\(EXIF\)는 빠져요/)).toBeInTheDocument()
    expect(slider('품질')).toHaveValue('90')
    fireEvent.change(slider('품질'), { target: { value: '75' } })

    // 긴 변 직접 입력: 원본보다 크면 키우지 않는다
    const long = screen.getByRole('textbox', { name: /긴 변 직접 입력/ })
    await user.type(long, '1000')
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('400 × 300 px')
    await user.clear(long)
    await user.type(long, '200')
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('200 × 150 px')
    expect(screen.getByLabelText('저장할 사진')).toHaveTextContent('WebP 75')

    // PNG 는 품질이 없다
    await user.click(within(formats).getByRole('radio', { name: 'PNG' }))
    expect(screen.queryByRole('slider', { name: /^품질/ })).not.toBeInTheDocument()
    await user.click(within(formats).getByRole('radio', { name: 'WebP' }))

    await user.click(save)
    expect(saveEdit).toHaveBeenCalledWith(
      'mock-001',
      expect.objectContaining({
        crop: null,
        resize: { width: 200, height: 150 },
        output: { format: 'webp', quality: 90 },
      }),
    )
    const created = await saveEdit.mock.results[0].value
    expect(created.name).toBe('서울_야경_남산 편집본.webp')
    expect(created.mimeType).toBe('image/webp')
    await vi.waitFor(() => expect(router.state.location.pathname).toBe(`/media/${created.id}`))
  })

  it('테두리 없이 사진 위에 글자만 얹거나, 글자 없이 테두리만 넣을 수 있다', async () => {
    const user = userEvent.setup()
    const saveEdit = vi.spyOn(api, 'saveEdit')
    renderApp(api, '/media/mock-001/edit')
    await openTab(user, '프레임')
    const kinds = await screen.findByRole('radiogroup', { name: '프레임 종류' })
    const positions = screen.getByRole('radiogroup', { name: 'EXIF 정보 위치' })
    const save = screen.getByRole('button', { name: '사본으로 저장' })
    expect(save).toBeDisabled()

    // 흰색 + 넣지 않기: 글자 칸은 숨고 테두리만
    await user.click(within(kinds).getByRole('radio', { name: '흰색' }))
    await user.click(within(positions).getByRole('radio', { name: '넣지 않기' }))
    expect(save).toBeEnabled()
    expect(screen.queryByRole('textbox', { name: '카메라' })).not.toBeInTheDocument()
    expect(screen.queryByRole('radiogroup', { name: '정렬' })).not.toBeInTheDocument()
    const padding = screen.getByRole('slider', { name: '테두리 두께' })
    // 테두리 0 에 글자도 없으면 프레임이 빠지지만, 두께는 다시 올릴 수 있다
    fireEvent.change(padding, { target: { value: '0' } })
    expect(save).toBeDisabled()
    expect(screen.getByText(/테두리 두께가 0이고/)).toBeInTheDocument()
    fireEvent.change(screen.getByRole('slider', { name: '테두리 두께' }), {
      target: { value: '100' },
    })
    expect(save).toBeEnabled()

    // 없음 + 넣지 않기: 프레임을 넣지 않는다
    await user.click(within(kinds).getByRole('radio', { name: '없음' }))
    expect(save).toBeDisabled()
    expect(screen.getByText(/고르면 바로 미리 보여요/)).toBeInTheDocument()

    // 프레임 없음 + 아래: 사진 위에 글자. 테두리 두께는 없다.
    await user.click(within(positions).getByRole('radio', { name: '아래' }))
    expect(within(kinds).getByRole('radio', { name: '없음' })).toBeChecked()
    expect(screen.queryByRole('slider', { name: '테두리 두께' })).not.toBeInTheDocument()
    await user.click(
      within(screen.getByRole('radiogroup', { name: '정렬' })).getByRole('radio', {
        name: '양쪽',
      }),
    )
    await user.click(save)
    expect(saveEdit).toHaveBeenCalledWith(
      'mock-001',
      expect.objectContaining({
        frame: expect.objectContaining({ background: 'none', position: 'bottom', align: 'split' }),
      }),
    )
  })

  it('EXIF 가 없는 사진은 직접 적으라고 안내한다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-009/edit')
    await openTab(user, '프레임')
    const kinds = await screen.findByRole('radiogroup', { name: '프레임 종류' })
    await user.click(within(kinds).getByRole('radio', { name: '검은색' }))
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
