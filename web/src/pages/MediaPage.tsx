import { useMutation, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError, type Media, type MediaPage as MediaPageData } from '../api'
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  SlidersIcon,
  WandIcon,
} from '../components/Icon'
import { isEditable } from '../lib/edit/editable'
import { mediaHref, type MediaLinkState } from '../lib/links'
import { MediaViewer } from '../components/MediaViewer'
import { displayTitle, formatBytes, formatDateTime, TYPE_LABEL } from '../lib/format'
import s from './MediaPage.module.css'
import p from './Page.module.css'

/** 보관함에서 불러 둔 목록을 기준으로 앞뒤 항목을 찾습니다. 바로 들어온 경우에는 없습니다. */
function useNeighbors(id: string, from: string) {
  const queryClient = useQueryClient()
  const data = queryClient.getQueryData<InfiniteData<MediaPageData>>(['media', 'list', from])
  const items = data?.pages.flatMap((page) => page.items) ?? []
  const index = items.findIndex((m) => m.id === id)
  if (index < 0) return { prev: undefined, next: undefined }
  return {
    prev: items[index - 1] as Media | undefined,
    next: items[index + 1] as Media | undefined,
  }
}

function isTyping(target: EventTarget | null) {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      ['INPUT', 'TEXTAREA', 'SELECT', 'VIDEO', 'AUDIO'].includes(target.tagName))
  )
}

export function MediaPage() {
  const { id = '' } = useParams()
  const location = useLocation()
  const from = (location.state as MediaLinkState | null)?.from ?? 'all'
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const { prev, next } = useNeighbors(id, from)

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

  const go = (target: Media | undefined) => {
    if (!target) return
    setConfirming(false)
    void navigate(mediaHref(target), { state: { from } satisfies MediaLinkState })
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.ctrlKey || e.metaKey || isTyping(e.target)) return
      if (e.key === 'ArrowLeft' && prev) go(prev)
      if (e.key === 'ArrowRight' && next) go(next)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const top = (
    <div className={s.top}>
      <Link to={from === 'all' ? '/' : `/?type=${from}`} className={s.back}>
        <ChevronLeftIcon />
        보관함
      </Link>
      {(prev || next) && (
        <div className={s.steps}>
          <button
            type="button"
            className="btn btn-small"
            disabled={!prev}
            onClick={() => go(prev)}
            aria-label="이전 항목"
            title="이전 항목 (←)"
          >
            <ChevronLeftIcon size={16} />
            이전
          </button>
          <button
            type="button"
            className="btn btn-small"
            disabled={!next}
            onClick={() => go(next)}
            aria-label="다음 항목"
            title="다음 항목 (→)"
          >
            다음
            <ChevronRightIcon size={16} />
          </button>
        </div>
      )}
    </div>
  )

  if (query.isPending) {
    return (
      <div className={p.page} aria-busy="true">
        {top}
        <p className={p.lede}>불러오는 중</p>
      </div>
    )
  }

  if (query.isError) {
    const notFound = query.error instanceof ApiError && query.error.status === 404
    return (
      <div className={p.page}>
        {top}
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
      {top}
      <div className={s.layout}>
        <MediaViewer key={media.id} media={media} />

        <aside className={s.panel} aria-label="파일 정보">
          <div>
            <h1 className={s.name}>{displayTitle(media.name)}</h1>
            <p className={s.file}>{media.name}</p>
          </div>

          <dl className={s.facts}>
            <dt>종류</dt>
            <dd>{TYPE_LABEL[media.type]}</dd>
            <dt>크기</dt>
            <dd>{formatBytes(media.size)}</dd>
            <dt>형식</dt>
            <dd>{media.mimeType}</dd>
            <dt>올린 날</dt>
            <dd>
              <time dateTime={media.createdAt}>{formatDateTime(media.createdAt)}</time>
            </dd>
            {media.sourceId && (
              <>
                <dt>편집본</dt>
                <dd>
                  <Link to={mediaHref({ id: media.sourceId })} className={s.sourceLink}>
                    원본 보기
                  </Link>
                </dd>
              </>
            )}
          </dl>

          {isEditable(media) && (
            <div className={s.edit} role="group" aria-label="사진 편집">
              <Link className="btn" to={`${mediaHref(media)}/edit?auto=1`}>
                <WandIcon />
                자동 보정
              </Link>
              <Link className="btn" to={`${mediaHref(media)}/edit`}>
                <SlidersIcon />
                편집
              </Link>
            </div>
          )}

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

          {(prev || next) && <p className={s.hint}>← → 키로 앞뒤 항목을 넘겨볼 수 있어요.</p>}
        </aside>
      </div>
    </div>
  )
}
