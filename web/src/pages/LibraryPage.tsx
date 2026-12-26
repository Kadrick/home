import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useRef, useState, type CSSProperties, type DragEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { api, type Media, type MediaSort, type MediaType } from '../api'
import { DropScreen } from '../components/DropScreen'
import { Slider } from '@ark-ui/react/slider'
import { motion } from 'motion/react'
import { flushSync } from 'react-dom'
import {
  CheckIcon,
  GridIcon,
  ImageLargeIcon,
  ImageSmallIcon,
  ListIcon,
  PlusIcon,
} from '../components/Icon'
import { PageToolbar } from '../components/PageToolbar'
import { Segmented } from '../components/ui/Segmented'
import ui from '../components/ui/ui.module.css'
import { MediaRow, MediaRowHeader } from '../components/MediaRow'
import { MediaTile } from '../components/MediaTile'
import { SelectionBar } from '../components/SelectionBar'
import { useT } from '../i18n'
import { groupByDay, sortDate, typeLabel, type DateGroup } from '../lib/format'
import { kindLabel, tagLabel, TAG_KINDS } from '../lib/labels'
import { filterHref, filterKey, readFilter, type LibraryFilter } from '../lib/libraryFilter'
import { useSelection, type Selection } from '../lib/useSelection'
import { useStoredState } from '../lib/useStoredState'
import { useUploadQueue } from '../upload-queue/context'
import s from './LibraryPage.module.css'
import p from './Page.module.css'

const PAGE_SIZE = 48
const FILTERS: Array<MediaType | undefined> = [undefined, 'video', 'image', 'audio', 'other']
const SORTS = ['taken', 'uploaded'] as const satisfies readonly MediaSort[]
const VIEWS = ['grid', 'list'] as const
/** 썸네일 크기 단계 (rem). 슬라이더 값은 이 배열의 위치입니다. */
const ZOOMS = ['0', '1', '2', '3', '4'] as const
type Zoom = (typeof ZOOMS)[number]
const TILE_REM = [7, 9, 11.5, 14.5, 18]

/** 보기 방식·크기를 바꿀 때 브라우저가 지원하면 칸들이 제자리로 미끄러지듯 바뀝니다 (View Transitions). */
function withTransition(update: () => void) {
  const doc = document as Document & { startViewTransition?: (cb: () => void) => unknown }
  if (doc.startViewTransition && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
    doc.startViewTransition(() => flushSync(update))
  } else update()
}

function hasFiles(e: DragEvent) {
  return Array.from(e.dataTransfer.types).includes('Files')
}

export function LibraryPage() {
  const t = useT()
  const [params] = useSearchParams()
  const filter = readFilter(params)
  const { type, person, tag } = filter
  // 기본값이 업로드 순에서 촬영 순으로 바뀌어 키도 바꿨습니다 (예전 'library-sort' 값은 쓰지 않습니다).
  const [sort, setSort] = useStoredState<MediaSort>('library-order', 'taken', SORTS)
  const listKey = filterKey(filter, sort)
  const queue = useUploadQueue()
  const navigate = useNavigate()
  const [view, setView] = useStoredState('library-view', 'grid', VIEWS)
  const [zoomKey, setZoom] = useStoredState<Zoom>('library-zoom', '2', ZOOMS)
  const zoom = Number(zoomKey)
  const [dragging, setDragging] = useState(false)
  const depth = useRef(0)

  const query = useInfiniteQuery({
    queryKey: ['media', 'list', listKey],
    queryFn: ({ pageParam, signal }) =>
      api.list({ type, person, tag, sort, cursor: pageParam, limit: PAGE_SIZE }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })

  const items = query.data?.pages.flatMap((page) => page.items) ?? []
  const selection = useSelection(items)
  const selecting = selection.active && items.length > 0
  const selectProps = (m: Media) =>
    selecting
      ? {
          checked: selection.has(m),
          onToggle: (range: boolean) => selection.toggle(m, range),
        }
      : undefined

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
  } else if (items.length === 0 && (person || tag)) {
    content = (
      <div className={`${p.notice} ${s.day}`}>
        <p>{t('library.emptyFiltered')}</p>
        <Link to="/" className="btn btn-small">
          {t('library.clearFilters')}
        </Link>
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
        {sort === 'taken' && items.some((m) => !m.takenAt) && (
          <p className={s.sortNote}>{t('library.takenNote')}</p>
        )}
        <div
          className={view === 'grid' ? s.days : undefined}
          style={{ '--tile': `${TILE_REM[zoom]}rem` } as CSSProperties}
        >
          {view === 'list' && <MediaRowHeader sort={sort} />}
          {groupByDay(items, undefined, (m) => sortDate(m, sort)).map((group) => (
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
                {selecting && <DaySelect group={group} selection={selection} />}
              </div>
              <ul className={view === 'grid' ? s.grid : s.list}>
                {group.items.map((m, i) => (
                  <li
                    key={m.id}
                    style={
                      {
                        '--i': i,
                        // 크기·보기 방식을 바꿀 때 칸마다 제자리로 미끄러지게 (View Transitions)
                        viewTransitionName: `tile-${m.id.replace(/[^\w-]/g, '')}`,
                      } as CSSProperties
                    }
                  >
                    {view === 'grid' ? (
                      <MediaTile media={m} from={listKey} select={selectProps(m)} />
                    ) : (
                      <MediaRow media={m} from={listKey} sort={sort} select={selectProps(m)} />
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

  const countText =
    query.isSuccess && items.length > 0 && !query.hasNextPage
      ? t('library.count', {
          label: type ? typeLabel(type) : t('library.countAll'),
          n: items.length,
        })
      : null

  return (
    <div className={p.page} {...dropHandlers}>
      <title>{`${t('library.title')} - home`}</title>
      <PageToolbar
        start={
          <div>
            <h1 className={p.title}>{t('library.title')}</h1>
            <p className={p.subtitle} aria-live="polite">
              {countText ?? '\u00a0'}
            </p>
          </div>
        }
        end={
          <>
            {view === 'grid' && (
              <Slider.Root
                className={`${ui.slider} ${s.zoom}`}
                min={0}
                max={ZOOMS.length - 1}
                step={1}
                value={[zoom]}
                onValueChange={(d) => withTransition(() => setZoom(String(d.value[0]) as Zoom))}
                aria-label={[t('library.zoom')]}
              >
                <ImageSmallIcon size={16} />
                <Slider.Control className={ui.sliderControl}>
                  <Slider.Track className={ui.sliderTrack}>
                    <Slider.Range className={ui.sliderRange} />
                  </Slider.Track>
                  <Slider.Thumb index={0} className={ui.sliderThumb}>
                    <Slider.HiddenInput />
                  </Slider.Thumb>
                </Slider.Control>
                <ImageLargeIcon size={16} />
              </Slider.Root>
            )}
            {items.length > 0 && (
              <button
                type="button"
                className={`btn btn-small ${s.selectButton}`}
                aria-pressed={selecting}
                onClick={selecting ? selection.stop : selection.start}
              >
                <CheckIcon size={16} />
                {t('bulk.select')}
              </button>
            )}
            <Segmented
              label={t('library.views')}
              value={view}
              onChange={(v) => withTransition(() => setView(v))}
              options={[
                { value: 'grid', label: t('library.grid'), content: <GridIcon /> },
                { value: 'list', label: t('library.list'), content: <ListIcon /> },
              ]}
            />
            <Link to="/upload" className={`btn btn-primary ${s.uploadButton}`}>
              <PlusIcon />
              {t('nav.upload')}
            </Link>
          </>
        }
      >
        <nav aria-label={t('library.filters')} className={s.filterNav}>
          <ul className={s.filters}>
            {FILTERS.map((f) => {
              const current = f === type
              return (
                <li key={f ?? 'all'}>
                  <Link
                    to={filterHref({ ...filter, type: f })}
                    className={s.filter}
                    aria-current={current ? 'page' : undefined}
                  >
                    {current && (
                      <motion.span
                        layoutId="library-filter"
                        className={s.filterPill}
                        transition={{ type: 'spring', stiffness: 500, damping: 40 }}
                      />
                    )}
                    <span className={s.filterText}>{f ? typeLabel(f) : t('library.all')}</span>
                  </Link>
                </li>
              )
            })}
          </ul>
          <LabelFilters filter={filter} />
          <select
            className={s.select}
            aria-label={t('library.sort')}
            value={sort}
            onChange={(e) => setSort(e.target.value as MediaSort)}
          >
            {SORTS.map((o) => (
              <option key={o} value={o}>
                {t(`library.sort.${o}`)}
              </option>
            ))}
          </select>
        </nav>
      </PageToolbar>

      {content}
      {selecting && (
        <>
          <div className={s.barSpace} />
          <SelectionBar selection={selection} items={items} hasMore={query.hasNextPage} />
        </>
      )}

      {dragging && (
        <div className={s.dropOverlay} aria-hidden="true">
          {t('library.dropHint')}
        </div>
      )}
    </div>
  )
}

/** 날짜 제목 옆의 버튼: 그날 것을 모두 고르거나 풉니다. */
function DaySelect({ group, selection }: { group: DateGroup<Media>; selection: Selection }) {
  const t = useT()
  const all = group.items.every(selection.has)
  return (
    <button
      type="button"
      className={s.daySelect}
      aria-label={`${group.label} ${t(all ? 'bulk.clear' : 'bulk.all')}`}
      onClick={() => selection.set(group.items, !all)}
    >
      {t(all ? 'bulk.clear' : 'bulk.all')}
    </button>
  )
}

/** 모델·태그로 거르기. 고르면 주소(?person=&tag=)가 바뀝니다. */
function LabelFilters({ filter }: { filter: LibraryFilter }) {
  const t = useT()
  const navigate = useNavigate()
  const people = useQuery({
    queryKey: ['people', 'name'],
    queryFn: ({ signal }) => api.people('name', signal),
  })
  const tags = useQuery({
    queryKey: ['tags'],
    queryFn: ({ signal }) => api.tags(undefined, signal),
  })
  const allTags = tags.data ?? []
  const names = new Map(allTags.map((tag) => [tag.id, tag.name]))
  // 목록을 아직 못 불러왔거나 아무것도 없으면 칸을 숨깁니다 (고른 값이 있으면 지울 수 있게 보입니다).
  const showPeople = (people.data?.length ?? 0) > 0 || !!filter.person
  const showTags = allTags.length > 0 || !!filter.tag
  if (!showPeople && !showTags) return null

  const set = (patch: Partial<LibraryFilter>) => void navigate(filterHref({ ...filter, ...patch }))

  return (
    <div className={s.labelFilters}>
      {showPeople && (
        <select
          className={s.select}
          aria-label={t('library.person')}
          value={filter.person ?? ''}
          data-active={filter.person ? '' : undefined}
          onChange={(e) => set({ person: e.target.value || undefined })}
        >
          <option value="">{t('library.anyPerson')}</option>
          {filter.person && !people.data?.some((p) => p.id === filter.person) && (
            <option value={filter.person}>{filter.person}</option>
          )}
          {people.data?.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name} ({p.mediaCount})
            </option>
          ))}
        </select>
      )}
      {showTags && (
        <select
          className={s.select}
          aria-label={t('library.tag')}
          value={filter.tag ?? ''}
          data-active={filter.tag ? '' : undefined}
          onChange={(e) => set({ tag: e.target.value || undefined })}
        >
          <option value="">{t('library.anyTag')}</option>
          {filter.tag && !names.has(filter.tag) && <option value={filter.tag}>{filter.tag}</option>}
          {TAG_KINDS.map((kind) => {
            const ofKind = allTags.filter((tag) => tag.kind === kind)
            if (ofKind.length === 0) return null
            return (
              <optgroup key={kind} label={kindLabel(kind)}>
                {ofKind.map((tag) => (
                  <option key={tag.id} value={tag.id}>
                    {tagLabel({
                      ...tag,
                      parentName: tag.parentId ? names.get(tag.parentId) : undefined,
                    })}{' '}
                    ({tag.mediaCount})
                  </option>
                ))}
              </optgroup>
            )
          })}
        </select>
      )}
      {(filter.person || filter.tag) && (
        <Link to={filterHref({ type: filter.type })} className="btn btn-small btn-quiet">
          {t('library.clearFilters')}
        </Link>
      )}
    </div>
  )
}
