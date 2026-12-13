import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { Link } from 'react-router'
import { api, ApiError, type Media } from '../api'
import s from './PublicToggle.module.css'

/**
 * 사진을 공개 갤러리에 올리거나 내리는 스위치. 사진에만 보입니다.
 * 공개 서버에는 원본 대신 위치 정보를 지운 사본만 나갑니다.
 */
export function PublicToggle({ media }: { media: Media }) {
  const labelId = useId()
  const queryClient = useQueryClient()
  const queryKey = ['media', 'public', media.id]
  // 공개를 취소한 직후에만 캐시 안내를 보여 줍니다.
  const [justHidden, setJustHidden] = useState(false)

  const status = useQuery({
    queryKey,
    queryFn: ({ signal }) => api.getPublic(media.id, signal),
  })
  const change = useMutation({
    mutationFn: (value: boolean) => api.setPublic(media.id, value),
    onSuccess: (data, value) => {
      queryClient.setQueryData(queryKey, data)
      void queryClient.invalidateQueries({ queryKey: ['gallery'] })
      setJustHidden(!value)
    },
  })

  // 공개 기능이 없는 서버(404)면 스위치를 숨깁니다.
  if (status.error instanceof ApiError && status.error.status === 404) return null

  const isPublic = status.data?.public ?? false
  const busy = status.isPending || change.isPending
  const notPublishable = change.error instanceof ApiError && change.error.code === 'not_publishable'

  let note: string
  if (change.isPending) note = change.variables ? '공개하는 중이에요.' : '공개를 취소하는 중이에요.'
  else if (status.isPending) note = '공개 여부를 확인하는 중이에요.'
  else if (isPublic) note = '누구나 볼 수 있어요. 위치 정보를 지운 사본만 나가요.'
  else note = '나만 볼 수 있어요.'

  return (
    <section className={s.box} aria-labelledby={labelId}>
      <div className={s.row}>
        <div>
          <h2 id={labelId} className={s.title}>
            갤러리에 공개
          </h2>
          <p className={s.note} aria-live="polite">
            {note}
          </p>
        </div>
        <button
          type="button"
          role="switch"
          className={s.switch}
          aria-checked={isPublic}
          aria-labelledby={labelId}
          disabled={busy || status.isError}
          onClick={() => change.mutate(!isPublic)}
        >
          <span className={s.knob} />
        </button>
      </div>

      {status.isError && (
        <p className={s.error}>
          공개 여부를 불러오지 못했어요.{' '}
          <button type="button" className={s.retry} onClick={() => void status.refetch()}>
            다시 시도
          </button>
        </p>
      )}
      {notPublishable && (
        <p className={s.error}>
          이 형식은 아직 공개할 수 없어요. JPEG, PNG, WebP, GIF 사진만 공개할 수 있어요.
        </p>
      )}
      {change.isError && !notPublishable && (
        <p className={s.error}>바꾸지 못했어요. 다시 시도하세요.</p>
      )}
      {isPublic && !change.isPending && (
        <Link to={`/gallery/photo/${encodeURIComponent(media.id)}`} className={s.link}>
          공개 갤러리에서 보기
        </Link>
      )}
      {justHidden && !change.isPending && (
        <p className={s.note}>이미 본 사람의 브라우저에는 하루 정도 남아 있을 수 있어요.</p>
      )}
    </section>
  )
}
