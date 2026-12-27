import { useEffect, useRef, type CSSProperties } from 'react'
import { Link, useOutlet } from 'react-router'
import { itemWidth, justify, targetRowHeight } from './justify'
import { useElementWidth, useGalleryList } from './useGallery'
import { useT } from '../i18n'
import { SettingsMenu } from '../components/SettingsMenu'
import s from './GalleryPage.module.css'

export interface GalleryLinkState {
  /** 격자에서 열었으면 닫을 때 뒤로 가기로 돌아갑니다 (스크롤 위치 유지) */
  fromGrid?: boolean
  /** 크게 보기에서 사진 대신 그 사진의 정보를 보는 중 */
  info?: boolean
}

/**
 * 공개한 사진을 원래 비율 그대로 줄 맞춰 보여주는 보기 전용 화면.
 * 공개 서버에서는 첫 화면이고, 관리 화면에서는 /gallery 로 "방문자에게 보이는 모습"을 확인합니다.
 */
export function GalleryPage({ preview = false }: { preview?: boolean }) {
  const t = useT()
  const query = useGalleryList()
  // 크게 보기가 열려 있으면 그 화면이 제목을 정합니다.
  const viewer = useOutlet()
  const items = query.data?.pages.flatMap((page) => page.items) ?? []
  const { ref, width } = useElementWidth<HTMLDivElement>()
  const gap = width < 520 ? 3 : 6
  const rows = justify(items, { width, targetHeight: targetRowHeight(width), gap })

  // 맨 아래 근처에 오면 다음 묶음을 불러옵니다.
  const sentinel = useRef<HTMLDivElement>(null)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = query
  useEffect(() => {
    const el = sentinel.current
    if (!el || !hasNextPage || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting) && !isFetchingNextPage) void fetchNextPage()
      },
      { rootMargin: '600px' },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])

  let content
  if (query.isPending) {
    content = (
      <div className={s.loading} aria-label={t('gallery.loading')}>
        {[3, 2, 4, 3, 2].map((n, i) => (
          <span key={i} style={{ flexGrow: n }} />
        ))}
      </div>
    )
  } else if (query.isError) {
    content = (
      <div className={s.notice} role="alert">
        <p>{t('gallery.loadFailed')}</p>
        <button type="button" className="btn" onClick={() => void query.refetch()}>
          {t('common.retry')}
        </button>
      </div>
    )
  } else if (items.length === 0) {
    content = (
      <div className={s.notice}>
        <p>{t('gallery.empty')}</p>
        {preview && <p className={s.soft}>{t('gallery.emptyHint')}</p>}
      </div>
    )
  } else {
    const order = new Map(items.map((item, i) => [item.id, i + 1]))
    content = rows.map((row, r) => (
      <div key={r} className={s.row} style={{ height: row.height }}>
        {row.items.map((item) => {
          const w = itemWidth(item, row.height)
          // 가득 찬 줄은 비율대로 나눠 정확히 채우고, 마지막 줄은 원래 비율 너비로 둡니다.
          const size: CSSProperties = row.full ? { flex: `${w} 1 0` } : { width: w }
          return (
            <Link
              key={item.id}
              to={`photo/${item.id}`}
              state={{ fromGrid: true } satisfies GalleryLinkState}
              className={s.tile}
              style={size}
              aria-label={t('gallery.photoN', { n: order.get(item.id) ?? 0 })}
            >
              <img src={item.thumbUrl} alt="" loading="lazy" decoding="async" />
            </Link>
          )
        })}
      </div>
    ))
  }

  return (
    <div className={s.page}>
      {!viewer && <title>{preview ? `${t('gallery.previewTab')} - home` : 'home'}</title>}
      {preview && (
        <div className={s.previewBar}>
          <span>{t('gallery.previewBar')}</span>
          <Link to="/" className="btn btn-small">
            {t('gallery.toLibrary')}
          </Link>
        </div>
      )}
      <header className={s.head}>
        <h1 className={s.brand}>
          <span className={s.mark} aria-hidden="true" />
          home
        </h1>
        {!hasNextPage && items.length > 0 && (
          <p className={s.count}>{t('gallery.count', { n: items.length })}</p>
        )}
        <div className={s.headTools}>
          <SettingsMenu />
        </div>
      </header>
      <main className={s.wall}>
        <div ref={ref} className={s.grid} style={{ '--gap': `${gap}px` } as CSSProperties}>
          {content}
        </div>
        {hasNextPage && (
          <div ref={sentinel} className={s.more}>
            <button
              type="button"
              className="btn"
              disabled={isFetchingNextPage}
              onClick={() => void fetchNextPage()}
            >
              {isFetchingNextPage ? t('common.loading') : t('common.more')}
            </button>
          </div>
        )}
      </main>
      {viewer}
    </div>
  )
}
