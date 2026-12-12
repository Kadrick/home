import { useState } from 'react'
import { api, isMockMode, type Media } from '../api'
import { TypeIcon } from './Icon'
import s from './MediaViewer.module.css'

function Unavailable({ media, reason }: { media: Media; reason: string }) {
  return (
    <div className={s.message}>
      <TypeIcon type={media.type} size={40} />
      <p>{reason}</p>
    </div>
  )
}

export function MediaViewer({ media }: { media: Media }) {
  const src = api.contentUrl(media)
  const [failed, setFailed] = useState(false)

  let body
  if (!src) {
    body = (
      <Unavailable
        media={media}
        reason={
          isMockMode
            ? '예시 데이터라 실제 파일이 없어요. 내 파일을 올려 보면 여기서 재생돼요.'
            : '파일 주소를 찾지 못했어요.'
        }
      />
    )
  } else if (failed) {
    body = (
      <Unavailable
        media={media}
        reason="브라우저가 이 파일을 재생하지 못했어요. MKV나 HEVC 같은 일부 형식은 아직 변환을 지원하지 않아요. 원본을 받아서 보세요."
      />
    )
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
    body = (
      <div className={s.audio}>
        <svg className={s.wave} viewBox="0 0 200 40" preserveAspectRatio="none" aria-hidden="true">
          <path
            d="M0 20 Q 10 4 20 20 T 40 20 T 60 20 T 80 20 T 100 20 T 120 20 T 140 20 T 160 20 T 180 20 T 200 20"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
          />
        </svg>
        <audio src={src} controls preload="metadata" onError={() => setFailed(true)} />
      </div>
    )
  } else {
    body = (
      <Unavailable
        media={media}
        reason="이 형식은 브라우저에서 미리 볼 수 없어요. 원본을 받아서 여세요."
      />
    )
  }

  return <div className={s.stage}>{body}</div>
}
