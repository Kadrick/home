import { Link } from 'react-router'
import { useT } from '../i18n'
import p from './Page.module.css'

export function NotFoundPage() {
  const t = useT()
  return (
    <div className={p.page}>
      <title>{`${t('common.notFoundTab')} - home`}</title>
      <h1 className={p.title}>{t('notFound.title')}</h1>
      <p className={p.lede}>{t('notFound.lede')}</p>
      <p style={{ marginTop: '1.5rem' }}>
        <Link to="/" className="btn">
          {t('notFound.toLibrary')}
        </Link>
      </p>
    </div>
  )
}
