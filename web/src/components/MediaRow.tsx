import { Link } from 'react-router'
import type { Media } from '../api'
import { useT } from '../i18n'
import { formatBytes, formatTime, splitName, typeLabel } from '../lib/format'
import { MediaThumb } from './MediaThumb'
import { mediaHref, type MediaLinkState } from '../lib/links'
import s from './MediaRow.module.css'

/** 목록 보기 맨 위의 칸 제목. 각 줄의 칸과 같은 격자를 쓴다. */
export function MediaRowHeader() {
  const t = useT()
  return (
    <div className={`${s.row} ${s.header}`} aria-hidden="true">
      <span className={s.headName}>{t('media.name')}</span>
      <span>{t('media.ext')}</span>
      <span>{t('media.type')}</span>
      <span className={s.num}>{t('media.size')}</span>
      <span className={s.num}>{t('media.uploadedTime')}</span>
    </div>
  )
}

export function MediaRow({ media, from }: { media: Media; from: string }) {
  const { base, ext } = splitName(media.name)
  const extLabel = ext.toLowerCase()
  return (
    <Link
      to={mediaHref(media)}
      state={{ from } satisfies MediaLinkState}
      className={s.row}
      title={media.name}
    >
      <div className={s.thumb}>
        <MediaThumb media={media} />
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
        <time className={s.num} dateTime={media.createdAt}>
          {formatTime(media.createdAt)}
        </time>
      </span>
      <time className={`${s.time} ${s.mobileTime}`} dateTime={media.createdAt}>
        {formatTime(media.createdAt)}
      </time>
    </Link>
  )
}
