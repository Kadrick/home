import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, formatTime, splitName, TYPE_LABEL } from '../lib/format'
import { MediaThumb } from './MediaThumb'
import { mediaHref, type MediaLinkState } from '../lib/links'
import s from './MediaRow.module.css'

/** 목록 보기 맨 위의 칸 제목. 각 줄의 칸과 같은 격자를 쓴다. */
export function MediaRowHeader() {
  return (
    <div className={`${s.row} ${s.header}`} aria-hidden="true">
      <span className={s.headName}>이름</span>
      <span>확장자</span>
      <span>종류</span>
      <span className={s.num}>크기</span>
      <span className={s.num}>올린 시간</span>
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
          {[extLabel, TYPE_LABEL[media.type], formatBytes(media.size)].filter(Boolean).join(', ')}
        </div>
      </div>
      <span className={s.cols}>
        <span className={s.ext}>{extLabel || '-'}</span>
        <span>{TYPE_LABEL[media.type]}</span>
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
