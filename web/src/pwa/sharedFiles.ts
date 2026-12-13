/**
 * 휴대폰의 "공유" 메뉴로 받은 파일 꺼내기.
 *
 * 서비스 워커(public/sw.js)가 POST /share-target 으로 받은 파일을 Cache Storage 의
 * SHARE_CACHE 에 넣고 /upload?shared=N 으로 넘깁니다. 올리기 화면은 여기서 파일을 꺼내
 * 업로드 대기열에 넣고, 꺼낸 항목은 바로 지웁니다.
 */
export const SHARE_CACHE = 'home-share'

/** /upload?shared=... 의 뜻. 'failed' 는 공유를 받지 못한 경우입니다. */
export type ShareParam = { kind: 'files'; count: number } | { kind: 'failed' } | null

export function parseShareParam(value: string | null): ShareParam {
  if (value === null) return null
  if (value === 'failed' || value === 'unavailable') return { kind: 'failed' }
  const count = Number(value)
  return Number.isInteger(count) && count >= 0 ? { kind: 'files', count } : { kind: 'failed' }
}

function fileFrom(blob: Blob, response: Response, fallbackName: string): File {
  let name = fallbackName
  const encoded = response.headers.get('X-File-Name')
  if (encoded) {
    try {
      name = decodeURIComponent(encoded)
    } catch {
      name = encoded
    }
  }
  const lastModified = Number(response.headers.get('X-Last-Modified')) || Date.now()
  const type = response.headers.get('Content-Type') ?? blob.type
  return new File([blob], name, { type, lastModified })
}

/** 보관해 둔 공유 파일을 모두 꺼내고 지웁니다. 캐시를 쓸 수 없는 환경이면 빈 목록입니다. */
export async function takeSharedFiles(
  storage: CacheStorage | undefined = globalThis.caches,
): Promise<File[]> {
  if (!storage || !(await storage.has(SHARE_CACHE))) return []
  const cache = await storage.open(SHARE_CACHE)
  const requests = await cache.keys()
  const files: File[] = []
  for (const [i, request] of requests.entries()) {
    const response = await cache.match(request)
    await cache.delete(request)
    if (!response) continue
    files.push(fileFrom(await response.blob(), response, `shared-${i + 1}`))
  }
  return files
}
