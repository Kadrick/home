import { Link } from 'react-router'
import type { Media, MediaSort } from '../api'
import { useT } from '../i18n'
import { formatBytes, formatTime, splitName, takenWallTime, typeLabel } from '../lib/format'
import { MediaThumb } from './MediaThumb'
import { SelectButton, SelectMark, type SelectProps } from './SelectCheck'
import { mediaHref, type MediaLinkState } from '../lib/links'
import s from './MediaRow.module.css'

/** 목록 보기 맨 위의 칸 제목. 각 줄의 칸과 같은 격자를 쓴다. */
export function MediaRowHeader({ sort }: { sort: MediaSort }) {
  const t = useT()
  return (
    <div className={`${s.row} ${s.header}`} aria-hidden="true">
      <span className={s.headName}>{t('media.name')}</span>
      <span>{t('media.ext')}</span>
      <span>{t('media.type')}</span>
      <span className={s.num}>{t('media.size')}</span>
      <span className={s.num}>
        {t(sort === 'taken' ? 'media.takenTime' : 'media.uploadedTime')}
      </span>
    </div>
  )
}

export function MediaRow({
  media,
  from,
  sort,
  select,
}: {
  media: Media
  from: string
  sort: MediaSort
  /** 있으면 링크 대신 고르는 체크 상자로 그립니다. */
  select?: SelectProps
}) {
  // 촬영 순에서 촬영 시각을 모르면 '-' 로 둡니다 (올린 시간을 촬영 시간처럼 보이지 않게).
  const time = sort === 'taken' ? takenWallTime(media) : media.createdAt
  const { base, ext } = splitName(media.name)
  const extLabel = ext.toLowerCase()
  const content = (
    <>
      <div className={s.thumb}>
        <MediaThumb media={media} />
        {select && <SelectMark checked={select.checked} />}
      </div>
      <div className={s.nameCell}>
        <div className={s.name}>{base}</div>
        <div className={s.sub}>
          {[extLabel, typeLabel(media.type), formatBytes(media.size)].filter(Boolean).join(', ')}
        </div>
      </div>
      <span className={s.cols}>
        <span className={s.ext}>{extLabel || '-'}</span>
        <span>{typeLabel(media.type)}</span>
        <span className={s.num}>{formatBytes(media.size)}</span>
        <time className={s.num} dateTime={time}>
          {formatTime(time ?? '')}
        </time>
      </span>
      <time className={`${s.time} ${s.mobileTime}`} dateTime={time}>
        {formatTime(time ?? '')}
      </time>
    </>
  )
  if (select) {
    return (
      <SelectButton select={select} label={media.name} className={s.row} title={media.name}>
        {content}
      </SelectButton>
    )
  }
  return (
    <Link
      to={mediaHref(media)}
      state={{ from } satisfies MediaLinkState}
      className={s.row}
      title={media.name}
    >
      {content}
    </Link>
  )
}
