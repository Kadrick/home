import { Link, NavLink, Outlet } from 'react-router'
import { isMockMode } from '../api'
import { useUploads } from '../uploads/UploadContext'
import s from './Layout.module.css'

function navClass({ isActive }: { isActive: boolean }) {
  return isActive ? `${s.navLink} pencil-underline` : s.navLink
}

export function Layout() {
  const uploads = useUploads()
  const active = uploads.filter((u) => u.status === 'queued' || u.status === 'uploading').length

  return (
    <>
      <a className={s.skip} href="#main">
        본문으로 건너뛰기
      </a>
      <header className={s.header}>
        <Link to="/" className={s.brand}>
          <span className={s.mark} aria-hidden="true" />홈 미디어
        </Link>
        <nav className={s.nav} aria-label="주요 메뉴">
          <NavLink to="/" end className={navClass}>
            보관함
          </NavLink>
          <NavLink to="/upload" className={navClass}>
            올리기
            {active > 0 && (
              <span className={s.badge} aria-label={`${active}개 올리는 중`}>
                {active}
              </span>
            )}
          </NavLink>
        </nav>
      </header>
      {isMockMode && (
        <p className={s.mockNote}>
          예시 데이터로 보여주는 미리보기예요. 서버 없이 동작하고, 새로고침하면 처음 상태로
          돌아가요.
        </p>
      )}
      <main id="main" className={s.main}>
        <Outlet />
      </main>
    </>
  )
}
