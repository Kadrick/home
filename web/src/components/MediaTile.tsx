import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, formatDateTime, TYPE_LABEL } from '../lib/format'
import { mediaHref, type MediaLinkState } from '../lib/links'
import { AudioIcon, PlayIcon } from './Icon'
import { MediaThumb } from './MediaThumb'
import s from './MediaTile.module.css'

export function MediaTile({ media, from }: { media: Media; from: string }) {
  return (
    <Link
      to={mediaHref(media)}
      state={{ from } satisfies MediaLinkState}
      className={s.tile}
      title={`${media.name}\n${TYPE_LABEL[media.type]}, ${formatBytes(media.size)}, ${formatDateTime(media.createdAt)}`}
    >
      <div className={s.thumb}>
        <MediaThumb media={media} />
        {media.type === 'video' && (
          <span className={s.kind} aria-hidden="true">
            <PlayIcon size={12} />
          </span>
        )}
        {media.type === 'audio' && (
          <span className={s.kind} aria-hidden="true">
            <AudioIcon size={12} />
          </span>
        )}
      </div>
      <div className={s.name}>{media.name}</div>
    </Link>
  )
}
