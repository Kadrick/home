import { useState } from 'react'
import { api, type Media } from '../api'
import { fileExtension } from '../lib/format'
import { useInView } from '../lib/useInView'
import { TypeIcon } from './Icon'
import s from './MediaThumb.module.css'

/** id 로 정해지는 막대 높이. 오디오 미리보기 자리에 씁니다. */
function waveHeights(id: string, count = 28): number[] {
  let h = 0
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return Array.from({ length: count }, (_, i) => {
    h = (h * 1103515245 + 12345) >>> 0
    const envelope = Math.sin((Math.PI * (i + 0.5)) / count)
    return 0.2 + 0.8 * envelope * ((h % 1000) / 1000)
  })
}

function Placeholder({ media }: { media: Media }) {
  const ext = fileExtension(media.name)
  if (media.type === 'audio') {
    const bars = waveHeights(media.id)
    return (
      <div className={s.placeholder}>
        <svg className={s.wave} viewBox="0 0 112 40" preserveAspectRatio="none" aria-hidden="true">
          {bars.map((v, i) => (
            <rect
              key={i}
              x={i * 4 + 0.5}
              y={20 - v * 18}
              width="2.4"
              height={v * 36}
              rx="1.2"
              fill="currentColor"
            />
          ))}
        </svg>
        {ext && <span className={s.ext}>{ext}</span>}
      </div>
    )
  }
  return (
    <div className={`${s.placeholder} ${media.type === 'video' ? s.film : ''}`}>
      <TypeIcon type={media.type} size={30} />
      {ext && <span className={s.ext}>{ext}</span>}
    </div>
  )
}

export function MediaThumb({ media }: { media: Media }) {
  const src = api.contentUrl(media)
  const [failed, setFailed] = useState(false)
  const { ref, inView } = useInView<HTMLDivElement>()

  let content = <Placeholder media={media} />
  if (src && !failed && media.type === 'image') {
    content = (
      <img
        className={s.fill}
        src={src}
        alt=""
        loading="lazy"
        decoding="async"
        onError={() => setFailed(true)}
      />
    )
  } else if (src && !failed && media.type === 'video' && inView) {
    // 썸네일 생성 전까지는 영상 1초 지점을 미리보기로 씁니다.
    content = (
      <video
        className={s.fill}
        src={`${src}#t=1`}
        preload="metadata"
        muted
        playsInline
        tabIndex={-1}
        aria-hidden="true"
        onError={() => setFailed(true)}
      />
    )
  }

  return (
    <div ref={ref} className={s.thumb}>
      {content}
    </div>
  )
}
