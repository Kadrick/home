import { useQuery } from '@tanstack/react-query'
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent,
} from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError, type GalleryItem } from '../api'
import type { GalleryLinkState } from './GalleryPage'
import { PhotoInfo } from './PhotoInfo'
import { fitInside, useGalleryList, useViewportSize } from './useGallery'
import { useT } from '../i18n'
import s from './PhotoViewer.module.css'

/** 배경 없이 그대로 놓는 각진 선 모양 (‹ › ×) */
function LineIcon({ path, size }: { path: string; size: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path
        d={path}
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="square"
        strokeLinejoin="miter"
        strokeMiterlimit="10"
      />
    </svg>
  )
}
const LEFT = 'M15.5 4 7.5 12l8 8'
const RIGHT = 'M8.5 4l8 8-8 8'
const CROSS = 'M5 5l14 14M19 5 5 19'

/** 아래 막대 높이 (px). 사진 크기를 정할 때 이만큼 빼 둡니다. */
const BAR_WIDE = 64
const BAR_NARROW = 52
/** 이만큼(px) 밀면 넘어갑니다 */
const SWIPE = 50

/**
 * 사진 하나를 화면 가득 보여줍니다. 격자 위에 겹쳐 뜨고, 닫으면 보던 자리로 돌아갑니다.
 * 밀기, ← → 키, 양옆 화살표는 앞뒤 사진으로 가고, 아래 막대는 이 사진과 정보 사이를 오갑니다.
 */
export function PhotoViewer() {
  const t = useT()
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const location = useLocation()
  const state = location.state as GalleryLinkState | null
  const viewport = useViewportSize()
  const closeRef = useRef<HTMLButtonElement>(null)

  const list = useGalleryList()
  const items = list.data?.pages.flatMap((page) => page.items) ?? []
  const index = items.findIndex((item) => item.id === id)
  // 주소로 바로 들어와 목록에 아직 없으면 사진 하나만 따로 불러옵니다.
  const single = useQuery({
    queryKey: ['gallery', 'item', id],
    queryFn: ({ signal }) => api.galleryItem(id, signal),
    enabled: index < 0 && !list.isPending,
  })
  const item: GalleryItem | undefined = index >= 0 ? items[index] : single.data
  const prev = index > 0 ? items[index - 1] : undefined
  const next = index >= 0 ? items[index + 1] : undefined
  const info = state?.info === true
  // 띠에서 지금 사진의 자리
  const pos = Math.max(index, 0)

  // 불러온 끝에 가까워지면 다음 묶음을 미리 받아 둡니다.
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = list
  useEffect(() => {
    if (index >= 0 && index >= items.length - 3 && hasNextPage && !isFetchingNextPage) {
      void fetchNextPage()
    }
  }, [index, items.length, hasNextPage, isFetchingNextPage, fetchNextPage])

  const close = useCallback(() => {
    if (state?.fromGrid) navigate(-1)
    else navigate('..')
  }, [navigate, state])

  // 직접 넘길 때만 미끄러지게 합니다. 목록이 바뀌어 자리 번호가 달라질 때는 바로 그립니다.
  const [sliding, setSliding] = useState(false)
  // 정보를 보다가 넘기면, 떠나는 사진은 화면에서 나갈 때까지 정보인 채로 둡니다.
  const [leaving, setLeaving] = useState<string | null>(null)
  const setInfo = useCallback(
    (on: boolean) => {
      setSliding(true)
      navigate('.', { replace: true, state: { ...state, info: on } })
    },
    [navigate, state],
  )
  const go = useCallback(
    (target: GalleryItem | undefined) => {
      if (!target) return
      setSliding(true)
      setLeaving(info ? id : null)
      navigate(`../photo/${target.id}`, { replace: true, state: { ...state, info: false } })
    },
    [navigate, state, info, id],
  )

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
      else if (e.key === 'ArrowLeft') go(prev)
      else if (e.key === 'ArrowRight') go(next)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [close, go, prev, next])

  // 열려 있는 동안 뒤의 격자가 스크롤되지 않게 하고, 닫기 버튼에 초점을 둡니다.
  useEffect(() => {
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    closeRef.current?.focus()
    return () => {
      document.body.style.overflow = previous
    }
  }, [])

  // 휴대폰에서는 옆으로 밀어 넘깁니다. 미는 동안 사진이 손가락을 따라옵니다.
  const swipeStart = useRef<{ id: number; x: number; y: number } | null>(null)
  const [drag, setDrag] = useState(0)
  const onPointerDown = (e: PointerEvent) => {
    if (e.pointerType === 'mouse') return
    // 두 손가락이면 확대하려는 것이므로 넘기지 않습니다.
    swipeStart.current = e.isPrimary ? { id: e.pointerId, x: e.clientX, y: e.clientY } : null
    setDrag(0)
  }
  const onPointerMove = (e: PointerEvent) => {
    const start = swipeStart.current
    if (!start || start.id !== e.pointerId) return
    const dx = e.clientX - start.x
    if (drag === 0 && (Math.abs(dx) < 8 || Math.abs(dx) < Math.abs(e.clientY - start.y))) return
    // 더 넘길 사진이 없으면 조금만 따라옵니다.
    setDrag((dx > 0 ? prev : next) ? dx : dx / 4)
  }
  const onPointerUp = (e: PointerEvent) => {
    const start = swipeStart.current
    swipeStart.current = null
    setDrag(0)
    if (!start || start.id !== e.pointerId) return
    setSliding(true)
    const dx = e.clientX - start.x
    if (Math.abs(dx) <= SWIPE || Math.abs(dx) <= Math.abs(e.clientY - start.y)) return
    go(dx > 0 ? prev : next)
  }
  const onPointerCancel = () => {
    swipeStart.current = null
    setSliding(true)
    setDrag(0)
  }

  const narrow = viewport.width < 640
  const bar = narrow ? BAR_NARROW : BAR_WIDE
  const padX = narrow ? 8 : 72
  const padY = narrow ? 8 : 24
  const photoSize = (photo: GalleryItem) =>
    fitInside(photo, viewport.width - padX * 2, viewport.height - padY * 2 - bar)

  // 앞뒤 사진까지 미리 그려 두어 넘길 때 바로 보입니다.
  const scenes = (index >= 0 ? [prev, item, next] : [undefined, item, undefined]).flatMap(
    (photo, i) => (photo ? [{ at: pos + i - 1, photo }] : []),
  )
  const missing = single.error instanceof ApiError && single.error.status === 404

  return (
    <div
      className={s.viewer}
      data-theme="dark"
      role="dialog"
      aria-modal="true"
      aria-label={t('gallery.viewer')}
    >
      <title>{`${t('gallery.photoTab')} - home`}</title>
      <div
        className={s.stage}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerCancel}
      >
        {item ? (
          <div
            // 목록에서 자리를 찾으면 새로 그려, 자리 번호가 바뀌어도 미끄러지지 않게 합니다.
            key={index >= 0 ? 'list' : 'single'}
            className={sliding && drag === 0 ? `${s.track} ${s.sliding}` : s.track}
            style={{ transform: `translateX(calc(${pos * -100}% + ${drag}px))` }}
            onTransitionEnd={() => {
              setSliding(false)
              setLeaving(null)
            }}
          >
            {scenes.map(({ at, photo }) => {
              const current = at === pos
              const onInfo = current ? info : photo.id === leaving
              const size = photoSize(photo)
              return (
                <div
                  key={photo.id}
                  className={s.scene}
                  style={{ left: `${at * 100}%` }}
                  inert={!current}
                  aria-hidden={!current}
                >
                  <div
                    className={sliding ? `${s.panes} ${s.sliding}` : s.panes}
                    style={{ transform: `translateX(${onInfo ? -100 : 0}%)` }}
                  >
                    <div
                      className={s.photoPane}
                      inert={onInfo}
                      aria-hidden={onInfo}
                      onClick={(e) => {
                        if (e.target === e.currentTarget) close()
                      }}
                    >
                      <img
                        className={s.photo}
                        src={photo.imageUrl}
                        alt={photo.title ?? ''}
                        width={size.width}
                        height={size.height}
                        style={{ backgroundImage: `url("${photo.thumbUrl}")` }}
                        draggable={false}
                      />
                    </div>
                    <div className={s.infoPane} inert={!onInfo} aria-hidden={!onInfo}>
                      <PhotoInfo item={photo} />
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        ) : missing ? (
          <p className={s.message} role="alert">
            {t('gallery.notPublic')}
          </p>
        ) : single.isError ? (
          <p className={s.message} role="alert">
            {t('gallery.photoFailed')}
          </p>
        ) : null}
        {prev && (
          <button
            type="button"
            className={`${s.nav} ${s.prev}`}
            aria-label={t('gallery.prevPhoto')}
            onClick={() => go(prev)}
          >
            <LineIcon path={LEFT} size={40} />
          </button>
        )}
        {next && (
          <button
            type="button"
            className={`${s.nav} ${s.next}`}
            aria-label={t('gallery.nextPhoto')}
            onClick={() => go(next)}
          >
            <LineIcon path={RIGHT} size={40} />
          </button>
        )}
      </div>

      {item && (
        <div className={s.bar} style={{ '--bar': `${bar}px` } as CSSProperties}>
          <div className={s.switcher}>
            <button
              type="button"
              className={s.arrow}
              aria-label={t('gallery.backToPhoto')}
              disabled={!info}
              onClick={() => setInfo(false)}
            >
              <LineIcon path={LEFT} size={18} />
            </button>
            <button type="button" aria-pressed={!info} onClick={() => setInfo(false)}>
              {t('gallery.tabPhoto')}
            </button>
            <button type="button" aria-pressed={info} onClick={() => setInfo(true)}>
              {t('gallery.tabInfo')}
            </button>
            <button
              type="button"
              className={s.arrow}
              aria-label={t('gallery.photoInfo')}
              disabled={info}
              onClick={() => setInfo(true)}
            >
              <LineIcon path={RIGHT} size={18} />
            </button>
          </div>
        </div>
      )}

      <button
        ref={closeRef}
        type="button"
        className={s.close}
        aria-label={t('gallery.close')}
        onClick={close}
      >
        <LineIcon path={CROSS} size={28} />
      </button>
    </div>
  )
}
