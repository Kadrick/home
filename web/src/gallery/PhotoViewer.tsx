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
import { ChevronLeftIcon, ChevronRightIcon } from '../components/Icon'
import type { GalleryLinkState } from './GalleryPage'
import { PhotoInfo } from './PhotoInfo'
import { fitInside, useGalleryList, useViewportSize } from './useGallery'
import { useT } from '../i18n'
import s from './PhotoViewer.module.css'

function CloseIcon() {
  return (
    <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  )
}

/** 아래 막대 높이 (px). 사진 크기를 정할 때 이만큼 빼 둡니다. */
const BAR_WIDE = 64
const BAR_NARROW = 52
/** 이만큼(px) 밀면 넘어갑니다 */
const SWIPE = 50

/**
 * 사진 하나를 화면 가득 보여줍니다. 격자 위에 겹쳐 뜨고, 닫으면 보던 자리로 돌아갑니다.
 * 장면은 [사진 1, 사진 1 정보, 사진 2, 사진 2 정보, …] 순서로 옆으로 이어지고,
 * 밀기, 아래 화살표, ← → 키가 모두 한 장면씩 움직입니다.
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
  // 지금 장면의 자리. 짝수는 사진, 홀수는 그 사진의 정보입니다.
  const pos = Math.max(index, 0) * 2 + (info ? 1 : 0)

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
  const show = useCallback(
    (target: GalleryItem | undefined, toInfo: boolean) => {
      if (!target) return
      setSliding(true)
      navigate(`../photo/${target.id}`, { replace: true, state: { ...state, info: toInfo } })
    },
    [navigate, state],
  )
  const back = useCallback(
    () => (info ? show(item, false) : show(prev, true)),
    [show, info, item, prev],
  )
  const forward = useCallback(
    () => (info ? show(next, false) : show(item, true)),
    [show, info, item, next],
  )
  const canBack = info || !!prev
  const canForward = info ? !!next : !!item

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
      else if (e.key === 'ArrowLeft') back()
      else if (e.key === 'ArrowRight') forward()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [close, back, forward])

  // 열려 있는 동안 뒤의 격자가 스크롤되지 않게 하고, 닫기 버튼에 초점을 둡니다.
  useEffect(() => {
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    closeRef.current?.focus()
    return () => {
      document.body.style.overflow = previous
    }
  }, [])

  // 휴대폰에서는 옆으로 밀어 넘깁니다. 미는 동안 장면이 손가락을 따라옵니다.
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
    // 더 넘길 장면이 없으면 조금만 따라옵니다.
    setDrag((dx > 0 ? canBack : canForward) ? dx : dx / 4)
  }
  const onPointerUp = (e: PointerEvent) => {
    const start = swipeStart.current
    swipeStart.current = null
    setDrag(0)
    if (!start || start.id !== e.pointerId) return
    setSliding(true)
    const dx = e.clientX - start.x
    if (Math.abs(dx) <= SWIPE || Math.abs(dx) <= Math.abs(e.clientY - start.y)) return
    if (dx > 0) back()
    else forward()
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

  // 앞뒤 두 장면까지 미리 그려 두어 넘길 때 바로 보입니다.
  const scenes: { at: number; photo: GalleryItem }[] = []
  for (let at = Math.max(pos - 2, 0); at <= pos + 2; at++) {
    const photo = index >= 0 ? items[at >> 1] : at < 2 ? item : undefined
    if (photo) scenes.push({ at, photo })
  }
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
            onTransitionEnd={(e) => {
              if (e.target === e.currentTarget) setSliding(false)
            }}
          >
            {scenes.map(({ at, photo }) => {
              const isInfo = at % 2 === 1
              const size = photoSize(photo)
              return (
                <div
                  key={`${photo.id}-${isInfo ? 'info' : 'photo'}`}
                  className={isInfo ? `${s.scene} ${s.infoScene}` : s.scene}
                  style={{ left: `${at * 100}%` }}
                  inert={at !== pos}
                  aria-hidden={at !== pos}
                  onClick={(e) => {
                    if (!isInfo && e.target === e.currentTarget) close()
                  }}
                >
                  {isInfo ? (
                    <PhotoInfo item={photo} />
                  ) : (
                    <img
                      className={s.photo}
                      src={photo.imageUrl}
                      alt={photo.title ?? ''}
                      width={size.width}
                      height={size.height}
                      style={{ backgroundImage: `url("${photo.thumbUrl}")` }}
                      draggable={false}
                    />
                  )}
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
      </div>

      {item && (
        <div className={s.bar} style={{ '--bar': `${bar}px` } as CSSProperties}>
          <button
            type="button"
            className={s.arrow}
            aria-label={t(info ? 'gallery.backToPhoto' : 'gallery.prevInfo')}
            disabled={!canBack}
            onClick={back}
          >
            <ChevronLeftIcon size={24} />
          </button>
          <div className={s.tabs}>
            <button type="button" aria-pressed={!info} onClick={() => show(item, false)}>
              {t('gallery.tabPhoto')}
            </button>
            <button type="button" aria-pressed={info} onClick={() => show(item, true)}>
              {t('gallery.tabInfo')}
            </button>
          </div>
          <button
            type="button"
            className={s.arrow}
            aria-label={t(info ? 'gallery.nextPhoto' : 'gallery.photoInfo')}
            disabled={!canForward}
            onClick={forward}
          >
            <ChevronRightIcon size={24} />
          </button>
        </div>
      )}

      <button
        ref={closeRef}
        type="button"
        className={s.close}
        aria-label={t('gallery.close')}
        onClick={close}
      >
        <CloseIcon />
      </button>
    </div>
  )
}
