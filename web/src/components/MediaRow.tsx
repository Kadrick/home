import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, formatTime, TYPE_LABEL } from '../lib/format'
import { MediaThumb } from './MediaThumb'
import { mediaHref, type MediaLinkState } from '../lib/links'
import s from './MediaRow.module.css'

export function MediaRow({ media, from }: { media: Media; from: string }) {
  return (
    <Link to={mediaHref(media)} state={{ from } satisfies MediaLinkState} className={s.row}>
      <div className={s.thumb}>
        <MediaThumb media={media} />
      </div>
      <div>
        <div className={s.name}>{media.name}</div>
        <div className={s.sub}>
          {TYPE_LABEL[media.type]}, {formatBytes(media.size)}
        </div>
      </div>
      <span className={s.cols}>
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
