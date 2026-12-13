import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api'
import { ChevronLeftIcon, DownloadIcon } from '../components/Icon'
import { MediaViewer } from '../components/MediaViewer'
import { displayTitle, formatBytes, formatDateTime, TYPE_LABEL } from '../lib/format'
import p from './Page.module.css'
import s from './MediaPage.module.css'

export function MediaPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [confirming, setConfirming] = useState(false)

  const query = useQuery({
    queryKey: ['media', 'item', id],
    queryFn: ({ signal }) => api.get(id, signal),
    retry: (count, err) => !(err instanceof ApiError && err.status === 404) && count < 1,
  })

  const remove = useMutation({
    mutationFn: () => api.remove(id),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: ['media', 'item', id] })
      await queryClient.invalidateQueries({ queryKey: ['media', 'list'] })
      void navigate('/', { replace: true })
    },
  })

  const back = (
    <Link to="/" className={s.back}>
      <ChevronLeftIcon />
      보관함
    </Link>
  )

  if (query.isPending) {
    return (
      <div className={p.page} aria-busy="true">
        {back}
        <p className={p.lede}>불러오는 중</p>
      </div>
    )
  }

  if (query.isError) {
    const notFound = query.error instanceof ApiError && query.error.status === 404
    return (
      <div className={p.page}>
        {back}
        <div className={p.notice} role="alert">
          <p>
            {notFound
              ? '이 미디어를 찾을 수 없어요. 이미 삭제됐을 수 있어요.'
              : '미디어 정보를 불러오지 못했어요. 서버가 켜져 있는지 확인한 뒤 다시 시도하세요.'}
          </p>
          {!notFound && (
            <button type="button" className="btn" onClick={() => void query.refetch()}>
              다시 시도
            </button>
          )}
        </div>
      </div>
    )
  }

  const media = query.data
  const src = api.contentUrl(media)

  return (
    <div className={p.page}>
      <title>{`${media.name} - 홈 미디어`}</title>
      {back}
      <MediaViewer media={media} />

      <div className={s.info}>
        <div>
          <h1 className={s.name}>{displayTitle(media.name)}</h1>
          <p className={s.file}>{media.name}</p>
          <dl className={s.facts}>
            <div>
              <dt>종류</dt>
              <dd>{TYPE_LABEL[media.type]}</dd>
            </div>
            <div>
              <dt>크기</dt>
              <dd>{formatBytes(media.size)}</dd>
            </div>
            <div>
              <dt>형식</dt>
              <dd>{media.mimeType}</dd>
            </div>
            <div>
              <dt>올린 날</dt>
              <dd>
                <time dateTime={media.createdAt}>{formatDateTime(media.createdAt)}</time>
              </dd>
            </div>
          </dl>
        </div>

        {confirming ? (
          <div className={s.confirm} role="group" aria-label="삭제 확인">
            <p>삭제하면 서버에서 원본까지 지워지고 되돌릴 수 없어요.</p>
            {remove.isError && <p className={s.error}>삭제하지 못했어요. 다시 시도하세요.</p>}
            <div className={s.confirmActions}>
              <button
                type="button"
                className="btn btn-danger btn-small"
                disabled={remove.isPending}
                onClick={() => remove.mutate()}
              >
                {remove.isPending ? '삭제하는 중' : '삭제'}
              </button>
              <button
                type="button"
                className="btn btn-small"
                disabled={remove.isPending}
                onClick={() => setConfirming(false)}
              >
                취소
              </button>
            </div>
          </div>
        ) : (
          <div className={s.actions}>
            {src && (
              <a className="btn btn-primary" href={src} download={media.name}>
                <DownloadIcon />
                원본 받기
              </a>
            )}
            <button type="button" className="btn btn-quiet" onClick={() => setConfirming(true)}>
              삭제
            </button>
          </div>
        )}
      </div>
    </div>
  )
}
