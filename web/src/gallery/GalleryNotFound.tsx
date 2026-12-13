import { Link } from 'react-router'
import s from './GalleryPage.module.css'

export function GalleryNotFound() {
  return (
    <div className={s.page}>
      <title>찾을 수 없음 - home</title>
      <header className={s.head}>
        <p className={s.brand}>
          <span className={s.mark} aria-hidden="true" />
          home
        </p>
      </header>
      <main className={s.wall}>
        <div className={s.notice}>
          <h1>없는 화면이에요</h1>
          <Link to="/" className="btn">
            사진 보러 가기
          </Link>
        </div>
      </main>
    </div>
  )
}
