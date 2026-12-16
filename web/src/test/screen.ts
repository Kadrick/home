const original = typeof window === 'undefined' ? undefined : window.matchMedia

/**
 * 화면 폭을 흉내 냅니다. wide 는 데스크톱(펼친 사이드바), tablet 은 아이콘 막대, narrow 는 휴대폰.
 * min-width 쿼리만 폭에 따라 답하고, 나머지(테마 등)는 맞지 않는다고 답합니다.
 */
export function pretendScreen(size: 'wide' | 'tablet' | 'narrow') {
  const width = { wide: 1440, tablet: 900, narrow: 390 }[size]
  window.matchMedia = ((query: string) => ({
    matches: minWidthMatches(query, width),
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  })) as typeof window.matchMedia
}

export function restoreScreen() {
  if (original) window.matchMedia = original
}

function minWidthMatches(query: string, widthPx: number) {
  const m = /min-width:\s*([\d.]+)(rem|px)/.exec(query)
  if (!m) return false
  const px = m[2] === 'rem' ? Number(m[1]) * 16 : Number(m[1])
  return widthPx >= px
}
