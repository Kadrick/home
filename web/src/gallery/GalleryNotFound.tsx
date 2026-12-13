import { Link } from 'react-router'
import { useT } from '../i18n'
import s from './GalleryPage.module.css'

export function GalleryNotFound() {
  const t = useT()
  return (
    <div className={s.page}>
      <title>{`${t('common.notFoundTab')} - home`}</title>
      <header className={s.head}>
        <p className={s.brand}>
          <span className={s.mark} aria-hidden="true" />
          home
        </p>
      </header>
      <main className={s.wall}>
        <div className={s.notice}>
          <h1>{t('notFound.title')}</h1>
          <Link to="/" className="btn">
            {t('gallery.goPhotos')}
          </Link>
        </div>
      </main>
    </div>
  )
}
