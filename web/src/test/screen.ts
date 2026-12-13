const original = typeof window === 'undefined' ? undefined : window.matchMedia

/**
 * 화면 폭을 흉내 냅니다. wide 는 56rem 이상(왼쪽 사이드바), narrow 는 휴대폰(위·아래 막대).
 * min-width 쿼리만 폭에 따라 답하고, 나머지(테마 등)는 맞지 않는다고 답합니다.
 */
export function pretendScreen(size: 'wide' | 'narrow') {
  window.matchMedia = ((query: string) => ({
    matches: query.includes('min-width') && size === 'wide',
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
