/** @vitest-environment jsdom */
import { act, fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { emptyMask, type Mask } from '../lib/edit/background'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
vi.mock('../lib/edit/render', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/edit/render')>()),
  loadImage: async () => ({ naturalWidth: 400, naturalHeight: 300 }) as HTMLImageElement,
  drawEdited: () => true,
}))
// jsdom 에는 canvas 가 없어서 PNG 대신 마스크를 글자로 바꿔 확인합니다: 가로 10칸의 가운데 줄을 읽습니다.
const found = vi.hoisted(() => ({ mask: null as unknown }))
vi.mock('../lib/edit/maskImage', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/edit/maskImage')>()),
  readSubject: async () => found.mask,
  encodeMask: async ({ data, w, h }: Mask) =>
    Array.from({ length: 10 }, (_, i) => {
      const o = ((h >> 1) * w + Math.floor(((i + 0.5) * w) / 10)) * 4
      return data[o + 1] > 127 ? 'x' : data[o] > 127 ? 'P' : '.'
    }).join(''),
}))

/** 왼쪽 from 칸부터 to 칸 전까지 인물인 400x300 마스크 */
function person(from: number, to: number): Mask {
  const mask = emptyMask(400, 300)
  for (let i = 0; i < 400 * 300; i++) {
    if (i % 400 >= from * 40 && i % 400 < to * 40) mask.data[i * 4] = 255
  }
  return mask
}

beforeEach(() => {
  found.mask = person(4, 6)
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((cb) => cb(new Blob()))
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
})

const button = (name: string) => screen.getByRole('button', { name })
const slider = (name: string) => screen.getByRole('slider', { name })

/** 배경 탭을 엽니다. 사진은 화면의 (0, 0) ~ (400, 300) 에 있는 것으로 봅니다. */
async function open() {
  const user = userEvent.setup()
  renderApp(api, '/media/mock-001/edit')
  const tab = await screen.findByRole('tab', { name: '배경' })
  await vi.waitFor(() => expect(tab).toBeEnabled())
  await user.click(tab)
  return { user, photo: await surface() }
}
async function surface() {
  const photo = await screen.findByRole('application')
  photo.setPointerCapture = () => {}
  photo.getBoundingClientRect = () => new DOMRect(0, 0, 400, 300)
  return photo
}
function drag(photo: HTMLElement, ...points: Array<[number, number]>) {
  const at = ([clientX, clientY]: [number, number]) => ({
    clientX,
    clientY,
    pointerId: 1,
    button: 0,
  })
  fireEvent.pointerDown(photo, at(points[0]))
  for (const p of points.slice(1)) fireEvent.pointerMove(photo, at(p))
  fireEvent.pointerUp(photo, at(points.at(-1)!))
}
async function saved(user: ReturnType<typeof userEvent.setup>) {
  const saveEdit = vi.spyOn(api, 'saveEdit')
  await user.click(button('사본으로 저장'))
  await vi.waitFor(() => expect(saveEdit).toHaveBeenCalled())
  return saveEdit.mock.lastCall![1]
}

describe('배경 정리', () => {
  it('인물을 찾으면 배경이 정리되고, 값을 바꿔 저장할 수 있다', async () => {
    const { user } = await open()
    expect(slider('흐리기')).toBeDisabled()
    expect(button('사본으로 저장')).toBeDisabled()
    await user.click(button('인물 찾기'))
    expect(await screen.findByRole('button', { name: '인물 다시 찾기' })).toBeEnabled()
    fireEvent.change(slider('흐리기'), { target: { value: '70' } })
    fireEvent.change(slider('배경 밝기'), { target: { value: '-20' } })
    expect((await saved(user)).background).toEqual({
      mask: '....PP....',
      blur: 0.7,
      mute: 0.5,
      brightness: -0.2,
    })
  })

  it('브러시로 인물을 더하고 빼고, 거슬리는 것을 지운다', async () => {
    const { user, photo } = await open()
    await user.click(button('인물 찾기'))
    await screen.findByRole('button', { name: '인물 다시 찾기' })
    drag(photo, [260, 150])
    await user.click(screen.getByText('배경으로'))
    drag(photo, [180, 150])
    await user.click(screen.getByText('지우기'))
    drag(photo, [20, 150], [60, 150])
    expect((await saved(user)).background?.mask).toBe('xx...PP...')
  })

  it('인물이 없으면 지우기만 하고 사진 전체를 흐리지 않는다', async () => {
    const { user, photo } = await open()
    await user.click(screen.getByText('지우기'))
    drag(photo, [20, 150])
    expect((await saved(user)).background).toEqual({
      mask: 'x.........',
      blur: 0,
      mute: 0,
      brightness: 0,
    })
  })

  it('돌린 사진에서 칠해도 원본의 그 자리로 저장된다', async () => {
    const { user } = await open()
    await user.click(screen.getByRole('tab', { name: '자르기' }))
    await user.click(button('오른쪽으로'))
    await user.click(screen.getByRole('tab', { name: '배경' }))
    // 화면 (0.5, 0.15) → 시계 방향으로 돌리기 전 (0.15, 0.5)
    drag(await surface(), [200, 45])
    expect((await saved(user)).background?.mask).toBe('.P........')
  })

  it('되돌리기와 초기화가 된다', async () => {
    const { user, photo } = await open()
    await user.click(screen.getByText('지우기'))
    drag(photo, [20, 150])
    expect(button('사본으로 저장')).toBeEnabled()
    await user.click(button('되돌리기'))
    expect(button('사본으로 저장')).toBeDisabled()
    await user.click(button('인물 찾기'))
    await screen.findByRole('button', { name: '인물 다시 찾기' })
    await user.click(button('초기화'))
    expect(button('인물 찾기')).toBeEnabled()
    expect(button('사본으로 저장')).toBeDisabled()
  })

  it('서버에 없으면 설치 명령을 알려 주고, 직접 칠해서 쓸 수 있다', async () => {
    vi.spyOn(api, 'subjectMask').mockRejectedValue(new ApiError(409, 'cutout_off', '없음'))
    const { user, photo } = await open()
    await user.click(button('인물 찾기'))
    expect(
      await screen.findByText('& "C:\\Program Files\\HomeMedia\\home.exe" cutout install'),
    ).toBeInTheDocument()
    drag(photo, [180, 150])
    expect(slider('흐리기')).toBeEnabled()
    expect((await saved(user)).background).toMatchObject({ mask: '....P.....', blur: 0.5 })
  })

  describe('자동 보정의 배경 추천', () => {
    const background = { blur: 0.4, mute: 0.3, brightness: 0 }
    const adjust = { brightness: 0.1, contrast: 0, saturation: 0, warmth: 0 }
    async function auto() {
      vi.spyOn(api, 'autoAdjust').mockResolvedValue({
        adjust,
        background,
        method: 'personal-v1',
        samples: 13,
      })
      const user = userEvent.setup()
      renderApp(api, '/media/mock-001/edit')
      await user.click(await screen.findByRole('button', { name: '자동 보정' }))
      return user
    }

    it('인물을 찾아 배경까지 정리하고, 끄면 함께 되돌린다', async () => {
      const user = await auto()
      expect(await screen.findByText(/배경도 흐리기 40, 색 누르기 30으로/)).toBeInTheDocument()
      await user.click(button('자동 보정 끄기'))
      expect(screen.queryByText(/배경도 흐리기/)).not.toBeInTheDocument()
      expect(button('사본으로 저장')).toBeDisabled()
      await user.click(button('자동 보정'))
      expect(await screen.findByText(/배경도 흐리기 40/)).toBeInTheDocument()
      const recipe = await saved(user)
      expect(recipe.adjust.brightness).toBe(0.1)
      expect(recipe.background).toEqual({ mask: '....PP....', ...background })
    })

    it('인물을 찾는 동안에는 저장을 막고, 그사이 끄면 늦게 온 인물을 버린다', async () => {
      let finish = (_mask: Blob) => {}
      vi.spyOn(api, 'subjectMask').mockReturnValue(new Promise((r) => (finish = r)))
      const user = await auto()
      expect(await screen.findByText(/인물을 찾는 중이에요. 끝나면 저장/)).toBeInTheDocument()
      expect(button('사본으로 저장')).toBeDisabled()
      await user.click(button('자동 보정 끄기'))
      await act(async () => finish(new Blob()))
      expect(button('사본으로 저장')).toBeDisabled() // 바뀐 것이 없다
    })

    it('인물 찾기가 없어도 색 보정은 저장할 수 있다', async () => {
      vi.spyOn(api, 'subjectMask').mockRejectedValue(new ApiError(409, 'cutout_off', '없음'))
      const user = await auto()
      expect(await screen.findByText(/서버에 인물 찾기가 없어서/)).toBeInTheDocument()
      const recipe = await saved(user)
      expect(recipe.adjust.brightness).toBe(0.1)
      expect(recipe.background).toBeUndefined()
    })
  })

  it('인물이 없는 사진이면 직접 칠하라고 알려 준다', async () => {
    found.mask = person(0, 0)
    const { user } = await open()
    await user.click(button('인물 찾기'))
    expect(await screen.findByText(/이 사진에서 인물을 찾지 못했어요/)).toBeInTheDocument()
    expect(button('사본으로 저장')).toBeDisabled()
  })
})
