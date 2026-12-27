import type { GalleryItem } from '../api'
import { useT } from '../i18n'
import { formatDate } from '../lib/format'
import { instagramUrl, tagLabel, xUrl } from '../lib/labels'
import s from './PhotoInfo.module.css'

/** 크게 보기에서 사진 다음에 나오는 정보: 이름, 캡션, 찍은 날, 모델(SNS), 태그. 없는 항목은 뺍니다. */
export function PhotoInfo({ item }: { item: GalleryItem }) {
  const t = useT()
  const people = item.people ?? []
  const tags = item.tags ?? []
  const empty =
    !item.title && !item.caption && !item.takenOn && people.length === 0 && tags.length === 0
  return (
    <div className={s.info}>
      <img className={s.picture} src={item.imageUrl} alt="" draggable={false} />
      <div className={s.text}>
        {item.title && <h2 className={s.title}>{item.title}</h2>}
        {item.caption && <p className={s.caption}>{item.caption}</p>}
        {empty && <p className={s.caption}>{t('gallery.noInfo')}</p>}
        <dl className={s.facts}>
          {item.takenOn && (
            <div>
              <dt>{t('gallery.takenOn')}</dt>
              {/* 시간대 없이 읽어 카메라에 찍힌 날짜 그대로 보여줍니다 */}
              <dd>{formatDate(`${item.takenOn}T00:00:00`)}</dd>
            </div>
          )}
          {people.length > 0 && (
            <div>
              <dt>{t('gallery.credits')}</dt>
              <dd className={s.people}>
                {people.map((p) => (
                  <span key={p.id} className={s.person}>
                    <span>{p.name}</span>
                    {p.instagram && (
                      <a href={instagramUrl(p.instagram)} target="_blank" rel="noopener noreferrer">
                        IG @{p.instagram}
                      </a>
                    )}
                    {p.x && (
                      <a href={xUrl(p.x)} target="_blank" rel="noopener noreferrer">
                        X @{p.x}
                      </a>
                    )}
                  </span>
                ))}
              </dd>
            </div>
          )}
          {tags.length > 0 && (
            <div>
              <dt>{t('gallery.tags')}</dt>
              <dd className={s.tags}>
                {tags.map((tag) => (
                  <span key={tag.id}>#{tagLabel(tag)}</span>
                ))}
              </dd>
            </div>
          )}
        </dl>
      </div>
    </div>
  )
}
