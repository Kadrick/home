import { Link } from 'react-router'
import type { Media } from '../api'
import { displayTitle, formatBytes, formatRelativeDay } from '../lib/format'
import s from './FeaturedHero.module.css'
import { PlayIcon, PlusIcon } from './Icon'
import { MediaThumb } from './MediaThumb'

const NOUN: Record<Media['type'], string> = {
  video: '영상',
  image: '사진',
  audio: '오디오',
  other: '파일',
}

export function FeaturedHero({ media }: { media: Media }) {
  const when = formatRelativeDay(media.createdAt)
  const whenText = /^\d/.test(when) ? `${when}에` : when
  return (
    <section className={s.hero} aria-labelledby="featured-title">
      <div className={s.backdrop} aria-hidden="true">
        <MediaThumb media={media} />
      </div>
      <div className={s.shade} />
      <div className={s.content}>
        <h2 id="featured-title" className={s.title}>
          {displayTitle(media.name)}
        </h2>
        <p className={s.meta}>
          {whenText} 올린 {NOUN[media.type]}, {formatBytes(media.size)}
        </p>
        <div className={s.actions}>
          <Link to={`/media/${encodeURIComponent(media.id)}`} className="btn btn-primary">
            <PlayIcon />
            {media.type === 'video' || media.type === 'audio' ? '재생' : '크게 보기'}
          </Link>
          <Link to="/upload" className="btn">
            <PlusIcon />
            올리기
          </Link>
        </div>
      </div>
    </section>
  )
}
