import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, formatDateTime, splitName, TYPE_LABEL } from '../lib/format'
import { mediaHref, type MediaLinkState } from '../lib/links'
import { AudioIcon, PlayIcon } from './Icon'
import { MediaThumb } from './MediaThumb'
import s from './MediaTile.module.css'

export function MediaTile({ media, from }: { media: Media; from: string }) {
  const { base, ext } = splitName(media.name)
  return (
    <Link
      to={mediaHref(media)}
      state={{ from } satisfies MediaLinkState}
      className={s.tile}
      aria-label={media.name}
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
      <div className={s.name}>
        <span className={s.base}>{base}</span>
        {ext && <span className={s.ext}>{ext.toLowerCase()}</span>}
      </div>
    </Link>
  )
}
