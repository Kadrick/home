// 편집 미리보기 확대. x, y 는 화면 왼쪽 위에 오는 사진의 자리(0~1), z 는 배율입니다.

export interface Zoom {
  z: number
  x: number
  y: number
}

export const FIT: Zoom = { z: 1, x: 0, y: 0 }
export const MAX_ZOOM = 8

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

function inside({ z, x, y }: Zoom): Zoom {
  const room = 1 - 1 / z
  return { z, x: clamp(x, 0, room), y: clamp(y, 0, room) }
}

/** 화면의 (u, v) 자리에 있는 사진을 그 자리에 둔 채 배율을 바꿉니다. */
export function zoomAt(v: Zoom, z: number, u = 0.5, w = 0.5): Zoom {
  const next = clamp(z, 1, MAX_ZOOM)
  return inside({ z: next, x: v.x + u / v.z - u / next, y: v.y + w / v.z - w / next })
}

/** 화면 크기에 대한 비율(du, dv)만큼 사진을 끕니다. */
export function panBy(v: Zoom, du: number, dv: number): Zoom {
  return inside({ z: v.z, x: v.x - du / v.z, y: v.y - dv / v.z })
}

/** 화면 자리(0~1) → 사진 자리(0~1) */
export function toPhoto(v: Zoom, u: number, w: number): [number, number] {
  return [v.x + u / v.z, v.y + w / v.z]
}

/** 확대한 사진을 그리는 CSS. 틀은 그대로 두고 안쪽 그림만 키웁니다. */
export function zoomStyle({ z, x, y }: Zoom) {
  return z > 1
    ? {
        transformOrigin: '0 0',
        transform: `scale(${z}) translate(${-x * 100}%, ${-y * 100}%)`,
      }
    : undefined
}
