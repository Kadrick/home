import { useInfiniteQuery } from '@tanstack/react-query'
import { useRef, useState, type CSSProperties, type DragEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { api, type MediaType } from '../api'
import { DropScreen } from '../components/DropScreen'
import { GridIcon, ListIcon, PlusIcon } from '../components/Icon'
import { MediaRow, MediaRowHeader } from '../components/MediaRow'
import { MediaTile } from '../components/MediaTile'
import { useT } from '../i18n'
import { groupByDay, isMediaType, typeLabel } from '../lib/format'
import { useStoredState } from '../lib/useStoredState'
import { useUploadQueue } from '../upload-queue/context'
import s from './LibraryPage.module.css'
import p from './Page.module.css'

const PAGE_SIZE = 48
const FILTERS: Array<MediaType | undefined> = [undefined, 'video', 'image', 'audio', 'other']
const VIEWS = ['grid', 'list'] as const

function hasFiles(e: DragEvent) {
  return Array.from(e.dataTransfer.types).includes('Files')
}

export function LibraryPage() {
  const t = useT()
  const [params] = useSearchParams()
  const raw = params.get('type')
  const type = isMediaType(raw) ? raw : undefined
  const listKey = type ?? 'all'
  const queue = useUploadQueue()
  const navigate = useNavigate()
  const [view, setView] = useStoredState('library-view', 'grid', VIEWS)
  const [dragging, setDragging] = useState(false)
  const depth = useRef(0)

  const query = useInfiniteQuery({
    queryKey: ['media', 'list', listKey],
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

  const dropHandlers = {
    onDragEnter: (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth.current += 1
      setDragging(true)
    },
    onDragOver: (e: DragEvent) => {
      if (hasFiles(e)) e.preventDefault()
    },
    onDragLeave: () => {
      depth.current = Math.max(0, depth.current - 1)
      if (depth.current === 0) setDragging(false)
    },
    onDrop: (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth.current = 0
      setDragging(false)
      const files = Array.from(e.dataTransfer.files)
      if (files.length) startUpload(files)
    },
  }

  let content
  if (query.isPending) {
    content = (
      <ul className={`${s.grid} ${s.day}`} aria-busy="true" aria-label={t('common.loading')}>
        {Array.from({ length: 12 }, (_, i) => (
          <li key={i} className={s.skeleton} />
        ))}
      </ul>
    )
  } else if (query.isError) {
    content = (
      <div className={`${p.notice} ${s.day}`} role="alert">
        <p>{t('library.loadFailed')}</p>
        <button type="button" className="btn" onClick={() => void query.refetch()}>
          {t('common.retry')}
        </button>
      </div>
    )
  } else if (items.length === 0 && type) {
    content = (
      <div className={`${p.notice} ${s.day}`}>
        <p>{t('library.emptyType', { type: typeLabel(type) })}</p>
        <Link to="/" className="btn btn-small">
          {t('library.showAll')}
        </Link>
      </div>
    )
  } else if (items.length === 0) {
    content = (
      <div className={s.empty}>
        <DropScreen lead={t('library.firstLead')} onFiles={startUpload} />
      </div>
    )
  } else {
    content = (
      <>
        <div className={view === 'grid' ? s.days : undefined}>
          {view === 'list' && <MediaRowHeader />}
          {groupByDay(items).map((group) => (
            <section
              key={group.key}
              className={s.day}
              aria-labelledby={`d-${group.key}`}
              style={{ '--n': group.items.length } as CSSProperties}
            >
              <div className={s.dayHead}>
                <h2 id={`d-${group.key}`} className={s.dayTitle}>
                  {group.label}
                </h2>
                <span className={s.dayCount}>{t('library.items', { n: group.items.length })}</span>
              </div>
              <ul className={view === 'grid' ? s.grid : s.list}>
                {group.items.map((m, i) => (
                  <li key={m.id} style={{ '--i': i } as CSSProperties}>
                    {view === 'grid' ? (
                      <MediaTile media={m} from={listKey} />
                    ) : (
                      <MediaRow media={m} from={listKey} />
                    )}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
        {query.hasNextPage && (
          <div className={s.more}>
            <button
              type="button"
              className="btn"
              disabled={query.isFetchingNextPage}
              onClick={() => void query.fetchNextPage()}
            >
              {query.isFetchingNextPage ? t('common.loading') : t('common.more')}
            </button>
          </div>
        )}
      </>
    )
  }

  return (
    <div className={p.page} {...dropHandlers}>
      <title>{`${t('library.title')} - home`}</title>
      <div className={s.head}>
        <div>
          <h1 className={p.title}>{t('library.title')}</h1>
          {query.isSuccess && items.length > 0 && !query.hasNextPage && (
            <p className={s.count}>
              {t('library.count', {
                label: type ? typeLabel(type) : t('library.countAll'),
                n: items.length,
              })}
            </p>
          )}
        </div>
        <div className={s.tools}>
          <div className={s.toggle} role="group" aria-label={t('library.views')}>
            <button
              type="button"
              aria-pressed={view === 'grid'}
              aria-label={t('library.grid')}
              onClick={() => setView('grid')}
            >
              <GridIcon />
            </button>
            <button
              type="button"
              aria-pressed={view === 'list'}
              aria-label={t('library.list')}
              onClick={() => setView('list')}
            >
              <ListIcon />
            </button>
          </div>
          <Link to="/upload" className={`btn btn-primary ${s.uploadButton}`}>
            <PlusIcon />
            {t('nav.upload')}
          </Link>
        </div>
      </div>

      <nav aria-label={t('library.filters')}>
        <ul className={s.filters}>
          {FILTERS.map((f) => (
            <li key={f ?? 'all'}>
              <Link
                to={f ? `/?type=${f}` : '/'}
                className={s.filter}
                aria-current={f === type ? 'page' : undefined}
              >
                {f ? typeLabel(f) : t('library.all')}
              </Link>
            </li>
          ))}
        </ul>
      </nav>

      {content}

      {dragging && (
        <div className={s.dropOverlay} aria-hidden="true">
          {t('library.dropHint')}
        </div>
      )}
    </div>
  )
}
