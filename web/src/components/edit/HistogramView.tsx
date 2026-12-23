import { useMemo } from 'react'
import type { Histogram } from '../../lib/edit/grade'
import s from './edit.module.css'

const W = 256
const H = 80

/** 한 채널의 분포를 채운 모양. 양 끝에 몰린 값 때문에 가운데가 납작해지지 않게 top 에서 자릅니다. */
function area(bins: Uint32Array, top: number, height: number) {
  let d = `M0 ${height}`
  for (let i = 0; i < 256; i++) {
    // 8비트 값을 늘리면 생기는 빈 칸이 빗살처럼 보이지 않게 이웃과 평균합니다.
    const n = (bins[Math.max(0, i - 1)] + bins[i] + bins[Math.min(255, i + 1)]) / 3
    const v = Math.sqrt(Math.min(1, n / top)) * height
    d += `L${i} ${(height - v).toFixed(1)}`
  }
  return `${d}L255 ${height}Z`
}

/** 채널별 모양 (곡선 편집기 배경에도 씁니다) */
export function HistogramShapes({ data, height }: { data: Histogram; height: number }) {
  const paths = useMemo(() => {
    let top = 1
    for (const bins of [data.r, data.g, data.b]) {
      for (let i = 2; i < 254; i++) top = Math.max(top, bins[i])
    }
    return (['r', 'g', 'b', 'luma'] as const).map((key) => [key, area(data[key], top, height)])
  }, [data, height])
  return paths.map(([key, d]) => (
    <path key={key} className={s.histShape} data-channel={key} d={d} />
  ))
}

const percent = (v: number) => (v < 0.1 ? (v * 100).toFixed(1) : String(Math.round(v * 100)))

export function HistogramView({ data }: { data: Histogram | null }) {
  // 0.1% 아래는 작은 반사광 정도라서 알리지 않습니다.
  const crushed = data && data.crushed >= 0.001 ? percent(data.crushed) : null
  const blown = data && data.blown >= 0.001 ? percent(data.blown) : null
  return (
    <div className={s.histogram}>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        role="img"
        aria-label="밝기 분포 (히스토그램)"
      >
        {data && <HistogramShapes data={data} height={H} />}
      </svg>
      <p className={s.clipping}>
        <span data-on={crushed !== null || undefined}>
          {crushed ? `검게 뭉갬 ${crushed}%` : '어두운 곳'}
        </span>
        <span data-on={blown !== null || undefined}>
          {blown ? `하얗게 날아감 ${blown}%` : '밝은 곳'}
        </span>
      </p>
    </div>
  )
}
