/*
 * home 서비스 워커
 *
 * 하는 일은 세 가지뿐입니다.
 * 1. 화면 껍데기(index.html)와 해시가 붙은 /assets/* 파일을 캐시해서 앱처럼 빨리 뜨고,
 *    서버에 닿지 않을 때도 "서버에 연결할 수 없어요" 화면까지는 보이게 합니다.
 * 2. 휴대폰 갤러리의 "공유" 메뉴로 보낸 파일(manifest 의 share_target)을 받아
 *    잠시 Cache Storage 에 넣고 /upload?shared=N 으로 넘깁니다. 실제 업로드는 화면이 합니다.
 * 3. 그 밖의 요청(/api, 원본 미디어, Range 요청)은 건드리지 않고 그대로 서버로 보냅니다.
 *
 * 빌드 도구를 거치지 않는 파일이라 의존성 없이 평범한 JS 로 씁니다.
 */

const VERSION = 'v1'
const SHELL_CACHE = `home-shell-${VERSION}`
const ASSET_CACHE = `home-assets-${VERSION}`
// 화면(src/pwa/sharedFiles.ts)과 같은 이름을 씁니다.
const SHARE_CACHE = 'home-share'
const SHELL_URL = '/index.html'
const MAX_ASSETS = 300

self.addEventListener('install', () => {
  self.skipWaiting()
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const keep = new Set([SHELL_CACHE, ASSET_CACHE, SHARE_CACHE])
      for (const key of await caches.keys()) {
        if (!keep.has(key)) await caches.delete(key)
      }
      await self.clients.claim()
    })(),
  )
})

self.addEventListener('fetch', (event) => {
  const request = event.request
  const url = new URL(request.url)
  if (url.origin !== self.location.origin) return

  if (request.method === 'POST' && url.pathname === '/share-target') {
    event.respondWith(receiveShare(request))
    return
  }
  if (request.method !== 'GET' || url.pathname.startsWith('/api/')) return

  if (request.mode === 'navigate') {
    event.respondWith(networkFirstShell(request))
    return
  }
  if (url.pathname.startsWith('/assets/')) {
    event.respondWith(cacheFirst(request))
  }
})

/** 공유로 받은 파일을 보관해 두고 올리기 화면으로 보냅니다. */
async function receiveShare(request) {
  let files = []
  try {
    const form = await request.formData()
    files = form.getAll('files').filter((f) => typeof f === 'object' && f !== null && 'name' in f)
  } catch {
    return Response.redirect(new URL('/upload?shared=failed', self.location.origin).href, 303)
  }
  const cache = await caches.open(SHARE_CACHE)
  const stamp = Date.now()
  await Promise.all(
    files.map((file, i) =>
      cache.put(
        `/__shared/${stamp}-${i}`,
        new Response(file, {
          headers: {
            'Content-Type': file.type || 'application/octet-stream',
            'X-File-Name': encodeURIComponent(file.name || `shared-${i}`),
            'X-Last-Modified': String(file.lastModified || stamp),
          },
        }),
      ),
    ),
  )
  return Response.redirect(
    new URL(`/upload?shared=${files.length}`, self.location.origin).href,
    303,
  )
}

/** 화면 이동은 늘 서버의 최신 index.html 을 먼저 받고, 안 되면 마지막으로 받은 것을 씁니다. */
async function networkFirstShell(request) {
  const cache = await caches.open(SHELL_CACHE)
  try {
    const response = await fetch(request)
    if (response.ok && (response.headers.get('content-type') || '').includes('text/html')) {
      await cache.put(SHELL_URL, response.clone())
    }
    return response
  } catch (err) {
    const cached = await cache.match(SHELL_URL)
    if (cached) return cached
    throw err
  }
}

/** /assets/* 는 파일 이름에 해시가 있어 내용이 바뀌지 않으므로 한 번 받으면 캐시를 씁니다. */
async function cacheFirst(request) {
  const cache = await caches.open(ASSET_CACHE)
  const cached = await cache.match(request)
  if (cached) return cached
  const response = await fetch(request)
  if (response.ok) {
    await cache.put(request, response.clone())
    await trim(cache, MAX_ASSETS)
  }
  return response
}

/** 배포할 때마다 새 해시 파일이 쌓이므로 오래된 것(먼저 넣은 것)부터 지웁니다. */
async function trim(cache, max) {
  const keys = await cache.keys()
  for (const key of keys.slice(0, Math.max(0, keys.length - max))) await cache.delete(key)
}
