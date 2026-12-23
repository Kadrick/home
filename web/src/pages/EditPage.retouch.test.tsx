/** @vitest-environment jsdom */
import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { sizeToRadius } from '../lib/edit/useRetouch'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
vi.mock('../lib/edit/render', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/edit/render')>()),
  loadImage: async () => ({ naturalWidth: 400, naturalHeight: 300 }) as HTMLImageElement,
  drawEdited: () => true,
}))

// jsdom 에는 canvas 가 없어서 덮을 자리는 늘 [0, 0] 입니다. 자리 찾기는 lib/edit/retouch.test.ts 에서 봅니다.
beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((cb) => cb(null))
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
})

/** 리터치 탭을 엽니다. 사진은 화면의 (0, 0) ~ (400, 300) 에 있는 것으로 봅니다. */
async function open() {
  const user = userEvent.setup()
  renderApp(api, '/media/mock-001/edit')
  const tab = await screen.findByRole('tab', { name: '리터치' })
  await vi.waitFor(() => expect(tab).toBeEnabled())
  await user.click(tab)
  const photo = await screen.findByRole('application')
  photo.setPointerCapture = () => {} // jsdom 은 가짜 두 번째 손가락을 모릅니다
  photo.getBoundingClientRect = () => new DOMRect(0, 0, 400, 300)
  return { user, photo }
}

const at = (x: number, y: number, pointerId = 1, more = {}) => ({
  clientX: x,
  clientY: y,
  pointerId,
  button: 0,
  pointerType: 'mouse',
  ...more,
})
function drag(photo: HTMLElement, ...points: Array<[number, number]>) {
  fireEvent.pointerDown(photo, at(...points[0]))
  for (const p of points.slice(1)) fireEvent.pointerMove(photo, at(...p))
  fireEvent.pointerUp(photo, at(...points.at(-1)!))
}

const button = (name: string) => screen.getByRole('button', { name })

async function savedStrokes(user: ReturnType<typeof userEvent.setup>) {
  const saveEdit = vi.spyOn(api, 'saveEdit')
  await user.click(button('사본으로 저장'))
  return saveEdit.mock.lastCall![1].retouch
}

describe('리터치', () => {
  it('누르면 잡티 지우기, 문지르면 부드럽게 획이 순서대로 저장된다', async () => {
    const { user, photo } = await open()
    expect(button('사본으로 저장')).toBeDisabled()
    drag(photo, [100, 150])
    await user.click(screen.getByText('피부 부드럽게'))
    fireEvent.change(screen.getByRole('slider', { name: '세기' }), { target: { value: '40' } })
    drag(photo, [200, 60], [240, 60], [280, 60])

    expect(await savedStrokes(user)).toEqual([
      {
        tool: 'heal',
        points: [[0.25, 0.5]],
        radius: expect.closeTo(sizeToRadius(32), 4),
        strength: 1,
        offset: [0, 0],
      },
      {
        tool: 'smooth',
        points: [
          [0.5, 0.2],
          [0.7, 0.2],
        ],
        radius: expect.closeTo(sizeToRadius(74), 4),
        strength: 0.4,
      },
    ])
  })

  it('복제 도장은 가져올 곳을 먼저 고르고, 다음 획도 같은 거리에서 가져온다', async () => {
    const { user, photo } = await open()
    await user.click(screen.getByText('복제 도장'))
    expect(screen.getByText('먼저 사진에서 가져올 곳을 누르세요.')).toBeInTheDocument()
    drag(photo, [40, 30])
    expect(button('되돌리기')).toBeDisabled() // 고르기만 했다
    drag(photo, [80, 90])
    drag(photo, [200, 90])
    const strokes = await savedStrokes(user)
    expect(strokes?.map((s) => s.offset)).toEqual([
      [-0.1, -0.2],
      [-0.1, -0.2],
    ])
  })

  it('돌리고 뒤집은 사진에서 칠해도 원본의 그 자리로 저장된다', async () => {
    const { user, photo } = await open()
    await user.click(screen.getByRole('tab', { name: '자르기' }))
    await user.click(button('오른쪽으로'))
    await user.click(screen.getByRole('tab', { name: '리터치' }))
    const turned = await screen.findByRole('application')
    turned.getBoundingClientRect = photo.getBoundingClientRect
    drag(turned, [100, 60])
    // 화면 (0.25, 0.2) → 시계 방향으로 돌리기 전 (0.2, 0.75)
    expect((await savedStrokes(user))?.[0].points).toEqual([[0.2, 0.75]])
  })

  it('되돌리기·다시 하기·초기화가 된다 (Ctrl+Z 포함)', async () => {
    const { user, photo } = await open()
    drag(photo, [100, 100])
    drag(photo, [150, 100])
    await user.click(button('되돌리기'))
    await user.keyboard('{Control>}z{/Control}')
    expect(button('되돌리기')).toBeDisabled()
    expect(button('사본으로 저장')).toBeDisabled()
    await user.click(button('다시 하기'))
    expect(await screen.findByRole('button', { name: '사본으로 저장' })).toBeEnabled()
    await user.click(button('초기화'))
    expect(button('되돌리기')).toBeDisabled()
    expect(button('다시 하기')).toBeDisabled()
  })

  it('두 손가락은 칠하지 않고 확대한다', async () => {
    const { photo } = await open()
    const touch = { pointerType: 'touch' }
    fireEvent.pointerDown(photo, at(180, 150, 1, touch))
    fireEvent.pointerDown(photo, at(220, 150, 2, touch))
    fireEvent.pointerMove(photo, at(140, 150, 1, touch))
    fireEvent.pointerMove(photo, at(260, 150, 2, touch))
    fireEvent.pointerUp(photo, at(140, 150, 1, touch))
    fireEvent.pointerUp(photo, at(260, 150, 2, touch))
    expect(screen.getByText('300%')).toBeInTheDocument()
    expect(button('되돌리기')).toBeDisabled()
  })

  it('확대한 화면에서도 가리킨 자리에 칠한다', async () => {
    const { user, photo } = await open()
    await user.click(button('확대')) // 가운데 기준 1.5배
    drag(photo, [0, 0])
    const [[x, y]] = (await savedStrokes(user))![0].points
    expect(x).toBeCloseTo(1 / 6, 4)
    expect(y).toBeCloseTo(1 / 6, 4)
  })

  it('키보드로도 옮기고 칠할 수 있다', async () => {
    const { user, photo } = await open()
    photo.focus()
    await user.keyboard('{ArrowRight}{Enter}')
    expect((await savedStrokes(user))?.[0].points).toEqual([[0.51, 0.5]])
  })
})
