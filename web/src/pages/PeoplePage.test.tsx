/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

const names = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)

describe('모델 화면', () => {
  it('모델을 이름순·사진 많은 순으로 보여주고, 사진 보기는 그 모델로 거른 보관함으로 간다', async () => {
    const user = userEvent.setup()
    localStorage.clear()
    const { router } = renderApp(api, '/people')
    await screen.findByRole('heading', { name: '하루', level: 2 })
    expect(names()).toEqual(['Aki', '미오', '하루'])

    await user.click(screen.getByRole('radio', { name: '사진 많은 순' }))
    await vi.waitFor(() => expect(names()[2]).toBe('Aki'))
    const haru = screen.getByRole('heading', { name: '하루', level: 2 }).closest('li')!
    expect(haru).toHaveTextContent('사진 2장')
    expect(within(haru).getByRole('link', { name: '하루 X 열기' })).toHaveAttribute(
      'href',
      'https://x.com/haru_cos',
    )

    await user.click(within(haru).getByRole('link', { name: '사진 보기' }))
    expect(router.state.location.search).toBe('?person=person-001')
    expect(await screen.findByText('모두 2개')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: '모델' })).toHaveValue('person-001')
  })

  it('모델을 추가하면 SNS 주소에서 아이디만 남기고, 같은 이름은 알려준다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/people')
    await screen.findByRole('heading', { name: '하루', level: 2 })
    await user.click(screen.getByRole('button', { name: '모델 추가' }))
    const form = screen.getByRole('form', { name: '모델 추가' })
    await user.type(within(form).getByRole('textbox', { name: '활동명' }), '하루')
    await user.click(within(form).getByRole('button', { name: '저장' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('같은 이름이 이미 있습니다')

    await user.clear(within(form).getByRole('textbox', { name: '활동명' }))
    await user.type(within(form).getByRole('textbox', { name: '활동명' }), '레이')
    await user.type(
      within(form).getByRole('textbox', { name: '인스타그램' }),
      'https://instagram.com/rei.cos/',
    )
    await user.click(within(form).getByRole('button', { name: '저장' }))
    const card = (await screen.findByRole('heading', { name: '레이', level: 2 })).closest('li')!
    expect(within(card).getByRole('link', { name: '레이 인스타그램 열기' })).toHaveTextContent(
      'IG @rei.cos',
    )
  })

  it('지우기는 한 번 더 확인한다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/people')
    const card = (await screen.findByRole('heading', { name: 'Aki', level: 2 })).closest('li')!
    await user.click(within(card).getByRole('button', { name: '삭제' }))
    const dialog = await screen.findByRole('alertdialog', { name: 'Aki 모델을 지울까요?' })
    await user.click(within(dialog).getByRole('button', { name: '삭제' }))
    await vi.waitFor(() =>
      expect(screen.queryByRole('heading', { name: 'Aki', level: 2 })).not.toBeInTheDocument(),
    )
  })
})
