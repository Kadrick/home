import { useState } from 'react'
import { api, isMockMode, type Media } from '../api'
import { TypeIcon } from './Icon'
import { useT } from '../i18n'
import s from './MediaViewer.module.css'

function Unavailable({ media, reason }: { media: Media; reason: string }) {
  return (
    <div className={s.message}>
      <TypeIcon type={media.type} size={44} />
      <p>{reason}</p>
    </div>
  )
}

/** id 로 정해지는 막대 높이 (오디오 화면 장식) */
function bars(id: string, count = 48): number[] {
  let h = 7
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return Array.from({ length: count }, (_, i) => {
    h = (h * 1103515245 + 12345) >>> 0
    const envelope = Math.sin((Math.PI * (i + 0.5)) / count)
    return 0.15 + 0.85 * envelope * ((h % 1000) / 1000)
  })
}

export function MediaViewer({ media }: { media: Media }) {
  const t = useT()
  const src = api.contentUrl(media)
  const [failed, setFailed] = useState(false)

  let body
  if (!src) {
    body = <Unavailable media={media} reason={isMockMode ? t('viewer.mock') : t('viewer.noUrl')} />
  } else if (failed) {
    body = <Unavailable media={media} reason={t('viewer.cantPlay')} />
  } else if (media.type === 'video') {
    body = (
      <video
        className={s.video}
        src={src}
        controls
        preload="metadata"
        playsInline
        onError={() => setFailed(true)}
      />
    )
  } else if (media.type === 'image') {
    body = <img className={s.image} src={src} alt={media.name} onError={() => setFailed(true)} />
  } else if (media.type === 'audio') {
    const heights = bars(media.id)
    body = (
      <div className={s.audio}>
        <svg className={s.bars} viewBox="0 0 192 40" preserveAspectRatio="none" aria-hidden="true">
          {heights.map((v, i) => (
            <rect
              key={i}
              x={i * 4 + 0.6}
              y={20 - v * 19}
              width="2.4"
              height={v * 38}
              rx="1.2"
              fill="currentColor"
            />
          ))}
        </svg>
        <audio src={src} controls preload="metadata" onError={() => setFailed(true)} />
      </div>
    )
  } else {
    body = <Unavailable media={media} reason={t('viewer.noPreview')} />
  }

  const showImageAmbient = media.type === 'image' && src && !failed

  return (
    <div className={s.stage}>
      <div className={`${s.ambient} ${showImageAmbient ? '' : s.ambientPlain}`} aria-hidden="true">
        {showImageAmbient && <img src={src} alt="" />}
      </div>
      {body}
    </div>
  )
}
