import { useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, type PointerEvent } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError, type GalleryItem } from '../api'
import { ChevronLeftIcon, ChevronRightIcon } from '../components/Icon'
import type { GalleryLinkState } from './GalleryPage'
import { fitInside, useGalleryList, useViewportSize } from './useGallery'
import { useT } from '../i18n'
import { instagramUrl, tagLabel, xUrl } from '../lib/labels'
import s from './PhotoViewer.module.css'

function CloseIcon() {
  return (
    <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
      <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  )
}

/** 사진 하나를 화면 가득 보여줍니다. 격자 위에 겹쳐 뜨고, 닫으면 보던 자리로 돌아갑니다. */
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

  const go = useCallback(
    (target: GalleryItem | undefined) => {
      if (target) navigate(`../photo/${target.id}`, { replace: true, state })
    },
    [navigate, state],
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

  // 휴대폰에서는 옆으로 밀어 넘깁니다.
  const swipeStart = useRef<{ x: number; y: number } | null>(null)
  const onPointerDown = (e: PointerEvent) => {
    if (e.pointerType !== 'mouse') swipeStart.current = { x: e.clientX, y: e.clientY }
  }
  const onPointerUp = (e: PointerEvent) => {
    const start = swipeStart.current
    swipeStart.current = null
    if (!start) return
    const dx = e.clientX - start.x
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(e.clientY - start.y)) go(dx > 0 ? prev : next)
  }

  const pad = viewport.width < 640 ? 8 : 72
  const credits = item && hasCredits(item)
  // 아래에 캡션·크레딧 줄이 있으면 사진이 그 줄에 가리지 않게 그만큼 줄입니다.
  const creditsH = credits ? (viewport.width < 640 ? 96 : 64) : 0
  const size = item
    ? fitInside(item, viewport.width - pad * 2, viewport.height - pad * 2 - creditsH)
    : null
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
        onPointerUp={onPointerUp}
        onClick={(e) => {
          if (e.target === e.currentTarget) close()
        }}
      >
        {item && size ? (
          <img
            key={item.id}
            className={s.photo}
            src={item.imageUrl}
            alt=""
            width={size.width}
            height={size.height}
            style={{ backgroundImage: `url("${item.thumbUrl}")` }}
            draggable={false}
          />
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

      {item && credits && <Credits item={item} />}

      <button
        ref={closeRef}
        type="button"
        className={s.close}
        aria-label={t('gallery.close')}
        onClick={close}
      >
        <CloseIcon />
      </button>
      {prev && (
        <button
          type="button"
          className={`${s.nav} ${s.prev}`}
          aria-label={t('gallery.prevPhoto')}
          onClick={() => go(prev)}
        >
          <ChevronLeftIcon size={28} />
        </button>
      )}
      {next && (
        <button
          type="button"
          className={`${s.nav} ${s.next}`}
          aria-label={t('gallery.nextPhoto')}
          onClick={() => go(next)}
        >
          <ChevronRightIcon size={28} />
        </button>
      )}
    </div>
  )
}

function hasCredits(item: GalleryItem) {
  return !!item.caption || (item.people?.length ?? 0) > 0 || (item.tags?.length ?? 0) > 0
}

/** 사진 아래 캡션, 모델 이름과 SNS(크레딧), 작품·캐릭터·행사 태그 */
function Credits({ item }: { item: GalleryItem }) {
  const t = useT()
  const people = item.people ?? []
  const tags = item.tags ?? []
  return (
    <div className={s.credits}>
      {item.caption && <p className={s.caption}>{item.caption}</p>}
      {(people.length > 0 || tags.length > 0) && (
        <p className={s.creditLine}>
          {people.length > 0 && (
            <span className={s.people} aria-label={t('gallery.credits')}>
              {people.map((p) => (
                <span key={p.id} className={s.person}>
                  <span className={s.personName}>{p.name}</span>
                  {p.instagram && (
                    <a href={instagramUrl(p.instagram)} target="_blank" rel="noopener noreferrer">
                      IG @{p.instagram}
                    </a>
                  )}
                  {p.x && (
                    <a href={xUrl(p.x)} target="_blank" rel="noopener noreferrer">
                      X @{p.x}
                    </a>
                  )}
                </span>
              ))}
            </span>
          )}
          {tags.length > 0 && (
            <span className={s.tags}>{tags.map((tag) => `#${tagLabel(tag)}`).join(' ')}</span>
          )}
        </p>
      )}
    </div>
  )
}
