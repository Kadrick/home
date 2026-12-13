import { useInfiniteQuery } from '@tanstack/react-query'
import { useLayoutEffect, useRef, useState } from 'react'
import { api } from '../api'

export const GALLERY_PAGE_SIZE = 60

/** 공개 사진 목록. 격자와 크게 보기가 같은 캐시를 씁니다. */
export function useGalleryList() {
  return useInfiniteQuery({
    queryKey: ['gallery', 'list'],
    queryFn: ({ pageParam, signal }) =>
      api.galleryList({ cursor: pageParam, limit: GALLERY_PAGE_SIZE }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  })
}

// 크기를 잴 수 없는 환경(테스트의 jsdom)에서 쓰는 너비
const FALLBACK_WIDTH = 1024

/** 요소의 가로 너비를 재고, 창 크기가 바뀌면 다시 잽니다. */
export function useElementWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(0)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setWidth(Math.floor(el.getBoundingClientRect().width) || FALLBACK_WIDTH)
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  return { ref, width }
}

function readViewport() {
  return {
    width: typeof window === 'undefined' ? FALLBACK_WIDTH : window.innerWidth || FALLBACK_WIDTH,
    height: typeof window === 'undefined' ? 768 : window.innerHeight || 768,
  }
}

/** 창 크기 (크게 보기에서 사진을 화면에 맞출 때 씀) */
export function useViewportSize() {
  const [size, setSize] = useState(readViewport)
  useLayoutEffect(() => {
    const onResize = () => setSize(readViewport())
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])
  return size
}

/** w×h 사진을 maxW×maxH 안에 비율 그대로 넣었을 때 크기. 원래 크기보다 키우지 않습니다. */
export function fitInside(
  item: { width: number; height: number },
  maxW: number,
  maxH: number,
): { width: number; height: number } {
  const w = item.width > 0 ? item.width : maxW
  const h = item.height > 0 ? item.height : maxH
  const scale = Math.min(maxW / w, maxH / h, 1)
  return { width: Math.round(w * scale), height: Math.round(h * scale) }
}
