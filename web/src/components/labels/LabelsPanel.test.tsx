/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api } from '../../api'
import { renderApp } from '../../test/renderApp'

vi.mock('../../api', async () => (await import('../../test/mockApiModule')).mockApiModule())

const panel = () => screen.getByRole('region', { name: '모델·캡션·태그' })

describe('상세 화면의 모델·캡션·태그', () => {
  it('캡션, 모델과 SNS, 종류별 태그를 보여주고 누르면 모아 보기로 간다', async () => {
    renderApp(api, '/media/mock-001')
    await screen.findByRole('heading', { name: '서울 야경 남산', level: 1 })
    const p = panel()
    expect(within(p).getByText('코믹월드 끝나고 남산에서 야간 촬영')).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: '하루' })).toHaveAttribute(
      'href',
      '/?person=person-001',
    )
    expect(within(p).getByRole('link', { name: '하루 인스타그램 열기' })).toHaveAttribute(
      'href',
      'https://www.instagram.com/haru.cos/',
    )
    expect(within(p).getByRole('link', { name: '호시노 · 블루 아카이브' })).toBeInTheDocument()
    // 자동 분류는 번역된 이름 + "자동" 표시
    const night = within(p).getByRole('link', { name: /야간/ })
    expect(night).toHaveTextContent('자동')
    expect(night).toHaveAttribute('title', '자동 태깅이 붙였어요 (확신도 93%)')
  })

  it('고치기에서 자동 태그를 빼고, 모델을 고르고, 새 행사를 만들어 저장한다', async () => {
    const user = userEvent.setup()
    const setLabels = vi.spyOn(api, 'setLabels')
    renderApp(api, '/media/mock-001')
    await screen.findByRole('heading', { name: '서울 야경 남산', level: 1 })
    await user.click(within(panel()).getByRole('button', { name: '고치기' }))
    const form = await screen.findByRole('form', { name: '모델·캡션·태그 고치기' })

    const caption = within(form).getByRole('textbox', { name: '캡션' })
    await user.clear(caption)
    await user.type(caption, '남산 야간 촬영')

    await user.click(within(form).getByRole('button', { name: '도시 빼기' }))

    await user.type(within(form).getByRole('textbox', { name: '모델 찾기' }), '미')
    await user.click(await within(form).findByRole('button', { name: /미오/ }))

    await user.type(
      within(form).getByRole('textbox', { name: '행사 찾기' }),
      '남산 야간 출사{Enter}',
    )
    expect(await within(form).findByText('남산 야간 출사')).toBeInTheDocument()

    await user.click(within(form).getByRole('button', { name: '저장' }))
    await vi.waitFor(() => expect(setLabels).toHaveBeenCalled())
    const [, input] = setLabels.mock.calls[0]
    expect(input.caption).toBe('남산 야간 촬영')
    expect(input.people).toEqual(['person-001', 'person-002'])

    const p = await screen.findByRole('region', { name: '모델·캡션·태그' })
    expect(await within(p).findByText('남산 야간 촬영')).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: '미오' })).toBeInTheDocument()
    expect(within(p).getByRole('link', { name: '남산 야간 출사' })).toBeInTheDocument()
    expect(within(p).queryByRole('link', { name: /도시/ })).not.toBeInTheDocument()
  })

  it('작품을 고른 뒤 만든 캐릭터는 그 작품 아래로 들어간다', async () => {
    const user = userEvent.setup()
    const createTag = vi.spyOn(api, 'createTag')
    renderApp(api, '/media/mock-002')
    await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 })
    expect(within(panel()).getByText('아직 모델, 캡션, 태그가 없어요.')).toBeInTheDocument()
    await user.click(within(panel()).getByRole('button', { name: '고치기' }))
    const form = await screen.findByRole('form', { name: '모델·캡션·태그 고치기' })
    expect(
      within(form).getByText('작품을 먼저 고르면 그 작품의 캐릭터로 만들어요.'),
    ).toBeInTheDocument()

    await user.type(within(form).getByRole('textbox', { name: '작품 찾기' }), '원')
    await user.click(await within(form).findByRole('button', { name: '원신' }))
    await user.type(within(form).getByRole('textbox', { name: '캐릭터 찾기' }), '나히다')
    await user.click(
      await within(form).findByRole('button', { name: '“나히다” 새로 만들기 · 원신' }),
    )
    await vi.waitFor(() =>
      expect(createTag).toHaveBeenCalledWith(
        expect.objectContaining({
          kind: 'character',
          name: '나히다',
          parentId: expect.any(String),
        }),
      ),
    )
    expect(await within(form).findByText('나히다 · 원신')).toBeInTheDocument()
  })
})
