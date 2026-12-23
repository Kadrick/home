import { api, ApiError, type Media } from '../api'
import type { MessageKey } from '../i18n'

/**
 * 보관함에서 고른 여러 항목에 한 번에 하는 일. 새 일(태그 달기 등)은 BULK_ACTIONS 에 하나 더하면
 * 버튼·확인 창·진행 표시·실패 처리가 그대로 붙습니다.
 */
export interface BulkAction {
  key: 'publish' | 'unpublish' | 'delete'
  label: MessageKey
  /** 확인 창 제목·설명과 하는 중·끝난 뒤의 문구. {n} 은 개수, {done} 은 끝난 개수 */
  title: MessageKey
  text: MessageKey
  busy: MessageKey
  done: MessageKey
  danger?: boolean
  /** 이 일을 할 수 있는 항목인지. 못 하는 항목은 빼고 합니다. */
  applies: (media: Media) => boolean
  run: (media: Media) => Promise<unknown>
  /** 끝난 뒤 다시 불러올 react-query 키 */
  refresh: string[][]
}

/** 서버가 공개용 사본을 만들 수 있는 형식 (backend internal/preview 와 같음) */
const PUBLISHABLE_MIME = ['image/jpeg', 'image/png', 'image/webp', 'image/gif']
const isPublishable = (m: Media) => PUBLISHABLE_MIME.includes(m.mimeType)

export const BULK_ACTIONS: BulkAction[] = [
  {
    key: 'publish',
    label: 'bulk.publish',
    title: 'bulk.publishTitle',
    text: 'bulk.publishText',
    busy: 'bulk.publishing',
    done: 'bulk.published',
    applies: isPublishable,
    run: (m) => api.setPublic(m.id, true),
    refresh: [['media', 'public'], ['gallery']],
  },
  {
    key: 'unpublish',
    label: 'bulk.unpublish',
    title: 'bulk.unpublishTitle',
    text: 'bulk.unpublishText',
    busy: 'bulk.unpublishing',
    done: 'bulk.unpublished',
    applies: isPublishable,
    run: (m) => api.setPublic(m.id, false),
    refresh: [['media', 'public'], ['gallery']],
  },
  {
    key: 'delete',
    label: 'common.delete',
    title: 'bulk.deleteTitle',
    text: 'bulk.deleteText',
    busy: 'bulk.deleting',
    done: 'bulk.deleted',
    danger: true,
    applies: () => true,
    run: async (m) => {
      try {
        await api.remove(m.id)
      } catch (err) {
        // 다른 화면에서 이미 지운 것이면 바라던 대로 된 것입니다.
        if (!(err instanceof ApiError && err.status === 404)) throw err
      }
    },
    refresh: [['media'], ['gallery'], ['people'], ['tags'], ['auto-adjust-status']],
  },
]

/**
 * 하나씩 차례로 하고, 실패한 항목을 돌려줍니다. 하나가 실패해도 나머지는 계속하지만,
 * 서버나 저장소에 닿지 않으면 거기서 멈추고 남은 것을 모두 실패로 돌려줍니다.
 */
export async function runBulk(
  items: Media[],
  run: (media: Media) => Promise<unknown>,
  onProgress: (done: number) => void,
): Promise<Media[]> {
  const failed: Media[] = []
  for (const [i, media] of items.entries()) {
    try {
      await run(media)
    } catch (err) {
      failed.push(media)
      if (err instanceof ApiError && (err.status === 0 || err.status === 503)) {
        return [...failed, ...items.slice(i + 1)]
      }
    }
    onProgress(i + 1)
  }
  return failed
}
