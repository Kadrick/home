// 사진을 원래 비율 그대로 줄 맞춰 까는 계산. 한 줄의 높이를 맞추고 너비는 비율대로 나눕니다.

export interface Sized {
  width: number
  height: number
}

export interface JustifiedRow<T> {
  items: T[]
  /** 줄 높이 (px) */
  height: number
  /** 줄을 가로로 꽉 채웠는지. 마지막 줄처럼 사진이 모자라면 false 이고 늘리지 않습니다. */
  full: boolean
}

export interface JustifyOptions {
  /** 컨테이너 너비 (px) */
  width: number
  /** 원하는 줄 높이 (px). 실제 높이는 이 근처에서 정해집니다. */
  targetHeight: number
  /** 사진 사이 간격 (px) */
  gap: number
}

function ratio(item: Sized): number {
  return item.width > 0 && item.height > 0 ? item.width / item.height : 1
}

export function justify<T extends Sized>(items: T[], options: JustifyOptions): JustifiedRow<T>[] {
  const { width, targetHeight, gap } = options
  const rows: JustifiedRow<T>[] = []
  if (width <= 0) return rows
  let row: T[] = []
  let ratios = 0

  for (const item of items) {
    row.push(item)
    ratios += ratio(item)
    const gaps = gap * (row.length - 1)
    // 원하는 높이로 놓았을 때 줄이 넘치면, 높이를 줄여 줄을 정확히 채웁니다.
    if (ratios * targetHeight + gaps >= width) {
      rows.push({ items: row, height: (width - gaps) / ratios, full: true })
      row = []
      ratios = 0
    }
  }
  if (row.length > 0) rows.push({ items: row, height: targetHeight, full: false })
  return rows
}

/** 화면 너비에 맞는 줄 높이 */
export function targetRowHeight(width: number): number {
  if (width < 520) return 150
  if (width < 960) return 210
  return 280
}

export function itemWidth(item: Sized, rowHeight: number): number {
  return ratio(item) * rowHeight
}
