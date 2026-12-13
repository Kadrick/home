import type { Media } from '../../api/types'

/** 서버가 편집할 수 있는 형식 (backend imageedit.Supported 와 같음) */
export const EDITABLE_MIME = ['image/jpeg', 'image/png', 'image/webp']

export function isEditable(media: Pick<Media, 'type' | 'mimeType'>) {
  return media.type === 'image' && EDITABLE_MIME.includes(media.mimeType)
}
