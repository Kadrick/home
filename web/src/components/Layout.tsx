import { useQuery } from '@tanstack/react-query'
import * as Tooltip from '@radix-ui/react-tooltip'
import { AnimatePresence, motion } from 'motion/react'
import type { ComponentType, ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import { api, isMockMode } from '../api'
import { useT, type MessageKey } from '../i18n'
import { useMediaQuery, WIDE_QUERY } from '../lib/useMediaQuery'
import { useStoredState } from '../lib/useStoredState'
import { useUploads } from '../upload-queue/context'
import { useInstallPrompt } from '../pwa/useInstallPrompt'
import { DownloadIcon, GalleryIcon, LibraryIcon, SidebarIcon, UploadIcon } from './Icon'
import { SettingsControls } from './SettingsControls'
import s from './Layout.module.css'

/** 사이드바 너비(px). 접으면 아이콘만 남습니다. */
const SIDE_OPEN = 240
const SIDE_CLOSED = 72
const SIDE_STATES = ['open', 'closed'] as const
const spring = { type: 'spring', stiffness: 420, damping: 40, mass: 0.9 } as const
const fade = { duration: 0.14 }

function ServerStatus({ compact }: { compact: boolean }) {
  const t = useT()
  const health = useQuery({
    queryKey: ['health'],
    queryFn: ({ signal }) => api.health(signal),
    refetchInterval: 30_000,
    staleTime: 0,
  })
  const state = health.data === undefined ? 'checking' : health.data ? 'online' : 'offline'
  const text = t(isMockMode ? 'status.mock' : (`status.${state}` as const))
  return (
    <p
      className={s.status}
      data-state={state}
      data-compact={compact || undefined}
      role="status"
      title={text}
    >
      <span className={s.dot} aria-hidden="true" />
      <span className={s.statusText}>{text}</span>
    </p>
  )
}

/** 접힌 사이드바에서는 이름 대신 옆에 뜨는 말풍선으로 알려 줍니다. */
function Tip({ label, show, children }: { label: string; show: boolean; children: ReactNode }) {
  if (!show) return children
  return (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content side="right" sideOffset={10} className={s.tip}>
          {label}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  )
}

interface NavItem {
  to: string
  label: MessageKey
  icon: ComponentType<{ size?: number }>
  end?: boolean
}

const NAV: NavItem[] = [
  { to: '/', label: 'nav.library', icon: LibraryIcon, end: true },
  { to: '/upload', label: 'nav.upload', icon: UploadIcon },
  { to: '/gallery', label: 'nav.gallery', icon: GalleryIcon },
]

export function Layout() {
  const t = useT()
  const location = useLocation()
  const uploads = useUploads()
  const active = uploads.filter((u) => u.status === 'queued' || u.status === 'uploading').length
  const install = useInstallPrompt()
  const wide = useMediaQuery(WIDE_QUERY)
  const [side, setSide] = useStoredState('home-sidebar', 'open', SIDE_STATES)
  // 접기는 넓은 화면에서만. 휴대폰은 늘 위 막대 + 아래 탭 막대입니다.
  const collapsed = wide && side === 'closed'
  const showLabels = !collapsed

  return (
    <Tooltip.Provider delayDuration={150} skipDelayDuration={300}>
      <a className={s.skip} href="#main">
        {t('nav.skip')}
      </a>
      {isMockMode && <p className={s.mockNote}>{t('nav.mockNote')}</p>}
      <div className={s.shell} data-collapsed={collapsed || undefined}>
        <motion.header
          className={s.side}
          initial={false}
          animate={wide ? { width: collapsed ? SIDE_CLOSED : SIDE_OPEN } : undefined}
          style={wide ? undefined : { width: 'auto' }}
          transition={spring}
        >
          <div className={s.top}>
            <Link to="/" className={s.brand} aria-label={collapsed ? 'home' : undefined}>
              <span className={s.mark} aria-hidden="true" />
              <AnimatePresence initial={false}>
                {showLabels && (
                  <motion.span
                    key="name"
                    className={s.brandName}
                    initial={{ opacity: 0, x: -6 }}
                    animate={{ opacity: 1, x: 0 }}
                    exit={{ opacity: 0, x: -6, transition: fade }}
                  >
                    home
                  </motion.span>
                )}
              </AnimatePresence>
            </Link>
            <Tip label={t(collapsed ? 'nav.expand' : 'nav.collapse')} show={collapsed}>
              <button
                type="button"
                className={s.collapse}
                aria-label={t(collapsed ? 'nav.expand' : 'nav.collapse')}
                aria-expanded={!collapsed}
                title={collapsed ? undefined : t('nav.collapse')}
                onClick={() => setSide(collapsed ? 'open' : 'closed')}
              >
                <SidebarIcon />
              </button>
            </Tip>
          </div>

          <nav className={s.nav} aria-label={t('nav.menu')}>
            {NAV.map(({ to, label, icon: Icon, end }) => {
              const name = t(label)
              const badge = to === '/upload' && active > 0
              return (
                <Tip key={to} label={name} show={collapsed}>
                  <NavLink
                    to={to}
                    end={end}
                    className={s.navLink}
                    aria-label={collapsed ? name : undefined}
                    title={to === '/gallery' && !collapsed ? t('nav.galleryHint') : undefined}
                  >
                    {({ isActive }) => (
                      <>
                        {isActive && (
                          <motion.span
                            layoutId="nav-active"
                            className={s.activePill}
                            transition={spring}
                          />
                        )}
                        <span className={s.navIcon}>
                          <Icon />
                          {badge && collapsed && <span className={s.badgeDot} aria-hidden="true" />}
                        </span>
                        <AnimatePresence initial={false}>
                          {showLabels && (
                            <motion.span
                              key="label"
                              className={s.navLabel}
                              initial={{ opacity: 0, x: -6 }}
                              animate={{ opacity: 1, x: 0 }}
                              exit={{ opacity: 0, x: -6, transition: fade }}
                            >
                              {name}
                            </motion.span>
                          )}
                        </AnimatePresence>
                        {badge && !collapsed && (
                          <span className={s.badge} aria-label={t('nav.uploading', { n: active })}>
                            {active}
                          </span>
                        )}
                      </>
                    )}
                  </NavLink>
                </Tip>
              )
            })}
          </nav>

          <div className={s.sideEnd}>
            {install && (
              <Tip label={t('nav.install')} show={collapsed}>
                <button
                  type="button"
                  className={`btn btn-small btn-quiet ${s.install}`}
                  aria-label={collapsed ? t('nav.install') : undefined}
                  onClick={() => void install()}
                >
                  <DownloadIcon size={16} />
                  {showLabels && <span className={s.installLabel}>{t('nav.install')}</span>}
                </button>
              </Tip>
            )}
            <SettingsControls variant={wide && !collapsed ? 'full' : 'compact'} />
            <ServerStatus compact={collapsed} />
          </div>
        </motion.header>
        <main id="main" className={s.main}>
          {/* 화면이 바뀔 때 살짝 떠오르며 나타납니다. 같은 화면 안의 필터 변경(?type=)에는 움직이지 않습니다. */}
          <div key={location.pathname} className={s.pageIn}>
            <Outlet />
          </div>
        </main>
      </div>
    </Tooltip.Provider>
  )
}
