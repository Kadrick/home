import { useEffect, useRef, type CSSProperties } from 'react'
import { Link, useOutlet } from 'react-router'
import { itemWidth, justify, targetRowHeight } from './justify'
import { useElementWidth, useGalleryList } from './useGallery'
import s from './GalleryPage.module.css'

export interface GalleryLinkState {
  /** 격자에서 열었으면 닫을 때 뒤로 가기로 돌아갑니다 (스크롤 위치 유지) */
  fromGrid: true
}

/**
 * 공개한 사진을 원래 비율 그대로 줄 맞춰 보여주는 보기 전용 화면.
 * 공개 서버에서는 첫 화면이고, 관리 화면에서는 /gallery 로 "방문자에게 보이는 모습"을 확인합니다.
 */
export function GalleryPage({ preview = false }: { preview?: boolean }) {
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
      <div className={s.loading} aria-label="사진을 불러오는 중">
        {[3, 2, 4, 3, 2].map((n, i) => (
          <span key={i} style={{ flexGrow: n }} />
        ))}
      </div>
    )
  } else if (query.isError) {
    content = (
      <div className={s.notice} role="alert">
        <p>사진을 불러오지 못했어요. 잠시 뒤에 다시 시도하세요.</p>
        <button type="button" className="btn" onClick={() => void query.refetch()}>
          다시 시도
        </button>
      </div>
    )
  } else if (items.length === 0) {
    content = (
      <div className={s.notice}>
        <p>아직 공개한 사진이 없어요.</p>
        {preview && (
          <p className={s.soft}>
            보관함에서 사진을 열고 &ldquo;갤러리에 공개&rdquo;를 켜면 여기에 나와요.
          </p>
        )}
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
              aria-label={`사진 ${order.get(item.id)}`}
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
      {!viewer && <title>{preview ? '공개 갤러리 - home' : 'home'}</title>}
      {preview && (
        <div className={s.previewBar}>
          <span>방문자에게 보이는 화면이에요. 사진만 보이고 파일 이름과 위치는 나가지 않아요.</span>
          <Link to="/" className="btn btn-small">
            보관함으로
          </Link>
        </div>
      )}
      <header className={s.head}>
        <h1 className={s.brand}>
          <span className={s.mark} aria-hidden="true" />
          home
        </h1>
        {!hasNextPage && items.length > 0 && <p className={s.count}>사진 {items.length}장</p>}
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
              {isFetchingNextPage ? '불러오는 중' : '더 보기'}
            </button>
          </div>
        )}
      </main>
      {viewer}
    </div>
  )
}
