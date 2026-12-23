import { Link } from 'react-router'
import type { Media } from '../api'
import { useT } from '../i18n'
import { formatBytes, formatDateTime, splitName, takenWallTime, typeLabel } from '../lib/format'
import { mediaHref, type MediaLinkState } from '../lib/links'
import { AudioIcon, PlayIcon } from './Icon'
import { MediaThumb } from './MediaThumb'
import { SelectButton, SelectMark, type SelectProps } from './SelectCheck'
import s from './MediaTile.module.css'

export function MediaTile({
  media,
  from,
  select,
}: {
  media: Media
  from: string
  /** 있으면 링크 대신 고르는 체크 상자로 그립니다. */
  select?: SelectProps
}) {
  const t = useT()
  const { base, ext } = splitName(media.name)
  const taken = takenWallTime(media)
  const titleLines = [
    media.name,
    `${typeLabel(media.type)}, ${formatBytes(media.size)}`,
    taken && `${t('media.taken')}: ${formatDateTime(taken)}`,
    `${t('media.uploaded')}: ${formatDateTime(media.createdAt)}`,
  ]
  const title = titleLines.filter(Boolean).join('\n')
  const content = (
    <>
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
        {select && <SelectMark checked={select.checked} />}
      </div>
      <div className={s.name}>
        <span className={s.base}>{base}</span>
        {ext && <span className={s.ext}>{ext.toLowerCase()}</span>}
      </div>
    </>
  )
  if (select) {
    return (
      <SelectButton select={select} label={media.name} className={s.tile} title={title}>
        {content}
      </SelectButton>
    )
  }
  return (
    <Link
      to={mediaHref(media)}
      state={{ from } satisfies MediaLinkState}
      className={s.tile}
      aria-label={media.name}
      title={title}
    >
      {content}
    </Link>
  )
}
