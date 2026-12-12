import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { api, type MediaType } from '../api'
import { LightTable } from '../components/LightTable'
import { MediaFrame } from '../components/MediaFrame'
import { isMediaType, TYPE_LABEL } from '../lib/format'
import { useUploadQueue } from '../uploads/UploadContext'
import p from './Page.module.css'
import s from './LibraryPage.module.css'

const PAGE_SIZE = 24
const FILTERS: Array<MediaType | undefined> = [undefined, 'video', 'image', 'audio', 'other']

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

  const startUpload = (files: File[]) => {
    queue.add(files)
    void navigate('/upload')
  }

  return (
    <div className={p.page}>
      <title>보관함 - 홈 미디어</title>
      <div className={p.head}>
        <h1 className={p.title}>보관함</h1>
        <Link to="/upload" className="btn btn-primary">
          파일 올리기
        </Link>
      </div>

      <nav aria-label="종류별 보기">
        <ul className={s.filters}>
          {FILTERS.map((f) => {
            const selected = f === type
            return (
              <li key={f ?? 'all'}>
                <Link
                  to={f ? `/?type=${f}` : '/'}
                  className={`${s.filter} ${selected ? 'pencil-underline' : ''}`}
                  aria-current={selected ? 'page' : undefined}
                >
                  {f ? TYPE_LABEL[f] : '전체'}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>

      {query.isPending ? (
        <ul className={s.grid} aria-busy="true" aria-label="불러오는 중">
          {Array.from({ length: 8 }, (_, i) => (
            <li key={i} className={s.skeleton} />
          ))}
        </ul>
      ) : query.isError ? (
        <div className={p.notice} role="alert">
          <p>보관함을 불러오지 못했어요. 서버가 켜져 있는지 확인한 뒤 다시 시도하세요.</p>
          <button type="button" className="btn" onClick={() => void query.refetch()}>
            다시 시도
          </button>
        </div>
      ) : items.length === 0 ? (
        type ? (
          <div className={p.notice}>
            <p>{TYPE_LABEL[type]} 항목이 아직 없어요.</p>
            <Link to="/" className="btn btn-small">
              전체 보기
            </Link>
          </div>
        ) : (
          <div className={s.empty}>
            <p className={p.lede} style={{ marginBottom: '1.25rem' }}>
              아직 올린 미디어가 없어요. 첫 파일을 올려서 보관함을 채워 보세요.
            </p>
            <LightTable onFiles={startUpload} />
          </div>
        )
      ) : (
        <>
          <ul className={s.grid}>
            {items.map((m) => (
              <li key={m.id}>
                <MediaFrame media={m} />
              </li>
            ))}
          </ul>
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
  )
}
