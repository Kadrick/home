/**
 * 서비스 워커 등록.
 *
 * 실제 서버용 빌드(production)에서만 등록합니다. 목업·미리보기·개발 서버에서는 캐시가
 * 화면 수정을 가리지 않도록 등록하지 않습니다. 서비스 워커는 HTTPS(또는 localhost)에서만
 * 동작하므로, 그냥 http:// 로 접속하면 조용히 건너뜁니다. (docs/mobile-app.md 참고)
 */
export function shouldRegister(
  mode: string,
  nav: Pick<Navigator, 'serviceWorker'> | undefined,
  secure: boolean,
): boolean {
  return mode === 'production' && secure && !!nav && 'serviceWorker' in nav
}

export function registerServiceWorker() {
  if (!shouldRegister(import.meta.env.MODE, globalThis.navigator, globalThis.isSecureContext))
    return
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch((err: unknown) => {
      console.warn('서비스 워커를 등록하지 못했어요', err)
    })
  })
}
