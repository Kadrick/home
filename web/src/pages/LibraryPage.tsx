import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { api, type Media, type MediaType } from '../api'
import { DropScreen } from '../components/DropScreen'
import { FeaturedHero } from '../components/FeaturedHero'
import { MediaTile } from '../components/MediaTile'
import { groupByPeriod, isMediaType, TYPE_LABEL } from '../lib/format'
import { useUploadQueue } from '../upload-queue/context'
import s from './LibraryPage.module.css'
import p from './Page.module.css'

const PAGE_SIZE = 24
const FILTERS: Array<MediaType | undefined> = [undefined, 'video', 'image', 'audio', 'other']

/** 맨 위에 크게 띄울 항목: 가장 최근 영상, 없으면 가장 최근 사진 */
function pickFeatured(items: Media[]): Media | undefined {
  const viewable = items.filter((m) => api.contentUrl(m))
  return viewable.find((m) => m.type === 'video') ?? viewable.find((m) => m.type === 'image')
}

export function LibraryPage() {
  const [params] = useSearchParams()
  const raw = params.get('type')
  const type = isMediaType(raw) ? raw : undefined
  const queue = useUploadQueue()
  const navigate = useNavigate()

  const query = useInfiniteQuery({
    queryKey: ['media', 'list', type ?? 'all'],
    queryFn: ({ pageParam, signal }) =>
      api.list({ type, cursor: pageParam, limit: PAGE_SIZE }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })

  const items = query.data?.pages.flatMap((page) => page.items) ?? []
  const featured = type ? undefined : pickFeatured(query.data?.pages[0]?.items ?? [])

  const startUpload = (files: File[]) => {
    queue.add(files)
    void navigate('/upload')
  }

  return (
    <>
      <title>보관함 - 홈 미디어</title>
      {featured && <FeaturedHero media={featured} />}

      <div className={p.page}>
        <div className={s.bar}>
          <h1 className={featured ? 'visually-hidden' : p.title}>보관함</h1>
          <nav aria-label="종류별 보기">
            <ul className={s.filters}>
              {FILTERS.map((f) => {
                const selected = f === type
                return (
                  <li key={f ?? 'all'}>
                    <Link
                      to={f ? `/?type=${f}` : '/'}
                      className={s.filter}
                      aria-current={selected ? 'page' : undefined}
                    >
                      {f ? TYPE_LABEL[f] : '전체'}
                    </Link>
                  </li>
                )
              })}
            </ul>
          </nav>
        </div>

        {query.isPending ? (
          <ul className={`${s.grid} ${s.group}`} aria-busy="true" aria-label="불러오는 중">
            {Array.from({ length: 8 }, (_, i) => (
              <li key={i} className={s.skeleton} />
            ))}
          </ul>
        ) : query.isError ? (
          <div className={`${p.notice} ${s.group}`} role="alert">
            <p>보관함을 불러오지 못했어요. 서버가 켜져 있는지 확인한 뒤 다시 시도하세요.</p>
            <button type="button" className="btn" onClick={() => void query.refetch()}>
              다시 시도
            </button>
          </div>
        ) : items.length === 0 ? (
          type ? (
            <div className={`${p.notice} ${s.group}`}>
              <p>{TYPE_LABEL[type]} 항목이 아직 없어요.</p>
              <Link to="/" className="btn btn-small">
                전체 보기
              </Link>
            </div>
          ) : (
            <div className={s.empty}>
              <DropScreen lead="첫 파일을 올려서 보관함을 채워 보세요" onFiles={startUpload} />
            </div>
          )
        ) : (
          <>
            {groupByPeriod(items).map((group) => (
              <section key={group.key} className={s.group} aria-labelledby={`g-${group.key}`}>
                <h2 id={`g-${group.key}`} className={s.groupTitle}>
                  {group.label}
                </h2>
                <ul className={s.grid}>
                  {group.items.map((m) => (
                    <li key={m.id}>
                      <MediaTile media={m} />
                    </li>
                  ))}
                </ul>
              </section>
            ))}
            {query.hasNextPage && (
              <div className={s.more}>
                <button
                  type="button"
                  className="btn"
                  disabled={query.isFetchingNextPage}
                  onClick={() => void query.fetchNextPage()}
                >
                  {query.isFetchingNextPage ? '불러오는 중' : '더 보기'}
                </button>
              </div>
            )}
          </>
        )}
      </div>
    </>
  )
}
