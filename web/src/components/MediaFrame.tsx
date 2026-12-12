import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, formatRelativeDay, TYPE_LABEL } from '../lib/format'
import { TypeIcon } from './Icon'
import s from './MediaFrame.module.css'
import { MediaThumb } from './MediaThumb'

export function MediaFrame({ media }: { media: Media }) {
  return (
    <Link to={`/media/${encodeURIComponent(media.id)}`} className={s.frame}>
      <div className={s.window}>
        <MediaThumb media={media} />
      </div>
      <span className={s.name}>{media.name}</span>
      <span className={s.meta}>
        <span className={s.kind}>
          <TypeIcon type={media.type} size={14} />
          <span className="visually-hidden">{TYPE_LABEL[media.type]}, </span>
          {formatBytes(media.size)}
        </span>
        <time dateTime={media.createdAt}>{formatRelativeDay(media.createdAt)}</time>
      </span>
    </Link>
  )
}
