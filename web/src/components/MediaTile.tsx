import { Link } from 'react-router'
import type { Media } from '../api'
import { formatBytes, TYPE_LABEL } from '../lib/format'
import { PlayIcon, TypeIcon } from './Icon'
import s from './MediaTile.module.css'
import { MediaThumb } from './MediaThumb'

export function MediaTile({ media }: { media: Media }) {
  return (
    <Link to={`/media/${encodeURIComponent(media.id)}`} className={s.tile}>
      <div className={s.thumb}>
        <MediaThumb media={media} />
        {media.type === 'video' && (
          <span className={s.play} aria-hidden="true">
            <PlayIcon size={14} />
          </span>
        )}
      </div>
      <div className={s.name} title={media.name}>
        {media.name}
      </div>
      <div className={s.meta}>
        <TypeIcon type={media.type} size={14} />
        <span>
          {TYPE_LABEL[media.type]}, {formatBytes(media.size)}
        </span>
      </div>
    </Link>
  )
}
