import { useMutation, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { useEffect, useRef, useState, type PointerEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError, type Media, type MediaPage as MediaPageData } from '../api'
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  SlidersIcon,
  TrashIcon,
  WandIcon,
} from '../components/Icon'
import { isEditable } from '../lib/edit/editable'
import { mediaHref, type MediaLinkState } from '../lib/links'
import { MediaViewer } from '../components/MediaViewer'
import { useT } from '../i18n'
import { formatMegapixels, formatPixels, mediaPixels } from '../lib/edit/output'
import {
  displayTitle,
  formatBytes,
  formatDateTime,
  splitName,
  takenWallTime,
  typeLabel,
} from '../lib/format'
import s from './MediaPage.module.css'
import p from './Page.module.css'
import { PublicToggle } from '../components/PublicToggle'
import { LabelsPanel } from '../components/labels/LabelsPanel'
import { filterFromKey, filterHref } from '../lib/libraryFilter'
import { PageToolbar } from '../components/PageToolbar'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { Tip } from '../components/ui/Tip'
import { toaster } from '../components/ui/toaster'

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

/** 옆으로 민 거리가 이보다 길고, 세로로 움직인 것보다 뚜렷하면 넘깁니다. */
const SWIPE_MIN = 60

/** 터치로 사진을 옆으로 밀어 앞뒤 항목으로 넘깁니다. 영상·오디오는 재생 막대와 겹쳐서 쓰지 않습니다. */
function useSwipe(onLeft: () => void, onRight: () => void) {
  const start = useRef<{ x: number; y: number } | null>(null)
  return {
    onPointerDown: (e: PointerEvent) => {
      if (e.pointerType === 'mouse') return
      start.current = { x: e.clientX, y: e.clientY }
    },
    onPointerUp: (e: PointerEvent) => {
      const from = start.current
      start.current = null
      if (!from) return
      const dx = e.clientX - from.x
      const dy = e.clientY - from.y
      if (Math.abs(dx) < SWIPE_MIN || Math.abs(dx) < Math.abs(dy) * 1.5) return
      if (dx < 0) onLeft()
      else onRight()
    },
    onPointerCancel: () => {
      start.current = null
    },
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
  const t = useT()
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
      setConfirming(false)
      queryClient.removeQueries({ queryKey: ['media', 'item', id] })
      await queryClient.invalidateQueries({ queryKey: ['media', 'list'] })
      toaster.create({ type: 'success', title: t('toast.deleted') })
      void navigate('/', { replace: true })
    },
  })

  const go = (target: Media | undefined) => {
    if (!target) return
    setConfirming(false)
    void navigate(mediaHref(target), { state: { from } satisfies MediaLinkState })
  }

  // 왼쪽으로 밀면 다음, 오른쪽으로 밀면 이전 (사진 앱과 같은 방향)
  const swipe = useSwipe(
    () => go(next),
    () => go(prev),
  )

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
    <PageToolbar
      start={
        <Link to={filterHref(filterFromKey(from))} className={s.back}>
          <ChevronLeftIcon />
          {t('media.back')}
        </Link>
      }
      end={
        (prev || next) && (
          <div className={s.steps}>
            <Tip label={`${t('media.prevItem')} (←)`}>
              <button
                type="button"
                className="btn btn-small"
                disabled={!prev}
                onClick={() => go(prev)}
                aria-label={t('media.prevItem')}
              >
                <ChevronLeftIcon size={16} />
                <span className={s.stepLabel}>{t('media.prev')}</span>
              </button>
            </Tip>
            <Tip label={`${t('media.nextItem')} (→)`}>
              <button
                type="button"
                className="btn btn-small"
                disabled={!next}
                onClick={() => go(next)}
                aria-label={t('media.nextItem')}
              >
                <span className={s.stepLabel}>{t('media.next')}</span>
                <ChevronRightIcon size={16} />
              </button>
            </Tip>
          </div>
        )
      }
    />
  )

  if (query.isPending) {
    return (
      <div className={p.page} aria-busy="true">
        {top}
        <p className={p.lede}>{t('common.loading')}</p>
      </div>
    )
  }

  if (query.isError) {
    const notFound = query.error instanceof ApiError && query.error.status === 404
    return (
      <div className={p.page}>
        {top}
        <div className={p.notice} role="alert">
          <p>{notFound ? t('media.notFound') : t('media.loadFailed')}</p>
          {!notFound && (
            <button type="button" className="btn" onClick={() => void query.refetch()}>
              {t('common.retry')}
            </button>
          )}
        </div>
      </div>
    )
  }

  const media = query.data
  const pixels = mediaPixels(media)
  const taken = takenWallTime(media)
  const src = api.contentUrl(media)

  return (
    <div className={p.page}>
      <title>{`${media.name} - home`}</title>
      {top}
      <div className={s.layout}>
        <div
          className={s.viewer}
          {...(media.type === 'image' && (prev || next) ? swipe : {})}
          data-swipe={media.type === 'image' && (prev || next) ? '' : undefined}
        >
          <MediaViewer key={media.id} media={media} />
        </div>

        <aside className={s.panel} aria-label={t('media.info')}>
          <div>
            <h1 className={s.name}>{displayTitle(media.name)}</h1>
            <p className={s.file}>{media.name}</p>
          </div>

          <dl className={s.facts}>
            <dt>{t('media.type')}</dt>
            <dd>{typeLabel(media.type)}</dd>
            <dt>{t('media.ext')}</dt>
            <dd>{splitName(media.name).ext.toLowerCase() || t('common.none')}</dd>
            <dt>{t('media.size')}</dt>
            <dd>{formatBytes(media.size)}</dd>
            {pixels && (
              <>
                <dt>{t('media.pixels')}</dt>
                <dd>
                  {formatPixels(pixels)} px
                  {formatMegapixels(pixels) && ` (${formatMegapixels(pixels)})`}
                </dd>
              </>
            )}
            <dt>{t('media.format')}</dt>
            <dd>{media.mimeType}</dd>
            {(taken || media.type === 'image') && (
              <>
                <dt>{t('media.taken')}</dt>
                <dd>
                  {taken ? (
                    <time dateTime={taken}>{formatDateTime(taken)}</time>
                  ) : (
                    t('media.takenUnknown')
                  )}
                </dd>
              </>
            )}
            <dt>{t('media.uploaded')}</dt>
            <dd>
              <time dateTime={media.createdAt}>{formatDateTime(media.createdAt)}</time>
            </dd>
            {media.sourceId && (
              <>
                <dt>{t('media.editedFrom')}</dt>
                <dd>
                  <Link to={mediaHref({ id: media.sourceId })} className={s.sourceLink}>
                    {t('media.viewOriginal')}
                  </Link>
                </dd>
              </>
            )}
          </dl>

          <LabelsPanel key={media.id} media={media} />

          {isEditable(media) && (
            <div className={s.edit} role="group" aria-label={t('media.editGroup')}>
              <Link className="btn" to={`${mediaHref(media)}/edit?auto=1`}>
                <WandIcon />
                {t('media.autoFix')}
              </Link>
              <Link className="btn" to={`${mediaHref(media)}/edit`}>
                <SlidersIcon />
                {t('media.edit')}
              </Link>
            </div>
          )}

          <div className={s.actions}>
            {src && (
              <a className="btn btn-primary" href={src} download={media.name}>
                <DownloadIcon />
                {t('media.download')}
              </a>
            )}
            <button
              type="button"
              className={`btn btn-quiet ${s.deleteButton}`}
              onClick={() => {
                remove.reset()
                setConfirming(true)
              }}
            >
              <TrashIcon size={17} />
              {t('common.delete')}
            </button>
          </div>
          <ConfirmDialog
            open={confirming}
            onOpenChange={(open) => !remove.isPending && setConfirming(open)}
            title={t('media.confirmTitle')}
            description={t('media.confirmText')}
            confirmLabel={remove.isPending ? t('media.deleting') : t('common.delete')}
            cancelLabel={t('common.cancel')}
            busy={remove.isPending}
            error={remove.isError ? t('media.deleteFailed') : null}
            onConfirm={() => remove.mutate()}
          />
          {media.type === 'image' && <PublicToggle media={media} />}

          {(prev || next) && (
            <p className={s.hint}>
              <span className={s.pointerOnly}>{t('media.hintKeys')}</span>
              <span className={s.touchOnly}>
                {media.type === 'image' ? t('media.hintSwipe') : t('media.hintButtons')}
              </span>
            </p>
          )}
        </aside>
      </div>
    </div>
  )
}
