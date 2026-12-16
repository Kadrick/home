import { useEffect, useRef, useState, type ReactNode } from 'react'
import p from '../pages/Page.module.css'

/**
 * 화면 위쪽 도구 막대: 왼쪽에 제목(또는 뒤로 가기), 오른쪽에 버튼.
 * 태블릿 이상에서는 위에 붙어 있고, 스크롤해서 내용이 밑으로 지나가면 아래 선이 생깁니다.
 */
export function PageToolbar({
  start,
  end,
  children,
  className,
}: {
  start: ReactNode
  end?: ReactNode
  /** 막대 아래 줄 (필터 등). 막대와 함께 붙어 있습니다. */
  children?: ReactNode
  className?: string
}) {
  const sentinel = useRef<HTMLDivElement>(null)
  const [stuck, setStuck] = useState(false)

  useEffect(() => {
    const el = sentinel.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(([entry]) => setStuck(!entry.isIntersecting))
    io.observe(el)
    return () => io.disconnect()
  }, [])

  return (
    <>
      <div ref={sentinel} aria-hidden="true" style={{ height: 1, marginBottom: -1 }} />
      <div className={`${p.toolbar} ${className ?? ''}`} data-stuck={stuck || undefined}>
        <div className={p.toolbarStart}>{start}</div>
        {end && <div className={p.toolbarEnd}>{end}</div>}
        {children && <div className={p.toolbarRow}>{children}</div>}
      </div>
    </>
  )
}
