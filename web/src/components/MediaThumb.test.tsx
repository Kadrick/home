/** @vitest-environment jsdom */
import { fireEvent, render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { api, type Media } from '../api'
import { MediaThumb } from './MediaThumb'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

const photo: Media = {
  id: 'p1',
  name: '바다.heic',
  mimeType: 'image/heic',
  type: 'image',
  size: 10,
  createdAt: '2026-12-13T00:00:00Z',
}

describe('MediaThumb', () => {
  it('사진은 서버 썸네일을 먼저 쓴다', () => {
    vi.spyOn(api, 'thumbUrl').mockReturnValue('/thumb/p1.jpg')
    vi.spyOn(api, 'contentUrl').mockReturnValue('/content/p1')
    const { container } = render(<MediaThumb media={photo} />)
    expect(container.querySelector('img')).toHaveAttribute('src', '/thumb/p1.jpg')
  })

  it('썸네일이 없으면(404) 원본으로, 원본도 못 그리면 자리 표시로 바꾼다', () => {
    vi.spyOn(api, 'thumbUrl').mockReturnValue('/thumb/p1.jpg')
    vi.spyOn(api, 'contentUrl').mockReturnValue('/content/p1')
    const { container } = render(<MediaThumb media={photo} />)

    fireEvent.error(container.querySelector('img')!)
    expect(container.querySelector('img')).toHaveAttribute('src', '/content/p1')

    fireEvent.error(container.querySelector('img')!)
    expect(container.querySelector('img')).toBeNull()
    expect(container).toHaveTextContent('heic')
  })

  it('영상에는 썸네일을 요청하지 않는다', () => {
    const thumbUrl = vi.spyOn(api, 'thumbUrl')
    render(<MediaThumb media={{ ...photo, type: 'video', mimeType: 'video/mp4' }} />)
    expect(thumbUrl).not.toHaveBeenCalled()
  })
})
