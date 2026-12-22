import type { ServerSetting } from '../api/types'
import { translate } from '../i18n'

/** 켜진 시간: 3일 5시간, 2시간 10분, 7분 */
export function formatUptime(seconds: number): string {
  const m = Math.floor(seconds / 60)
  const h = Math.floor(m / 60)
  const d = Math.floor(h / 24)
  if (d > 0) return translate('server.days', { d, h: h % 24 })
  if (h > 0) return translate('server.hours', { h, m: m % 60 })
  return translate('server.minutes', { m })
}

/** 보내기 전에 화면에서 알 수 있는 잘못. 없으면 null */
export function checkSetting(item: ServerSetting, value: string, server: string): string | null {
  if (item.kind !== 'int' && item.kind !== 'number') return null
  const n = Number(value)
  const { min = -Infinity, max = Infinity } = item
  if (value.trim() === '' || !Number.isFinite(n) || n < min || n > max) {
    return translate('set.range', { min, max })
  }
  if (item.kind === 'int' && !/^\d+$/.test(value.trim())) return translate('set.integer')
  if (item.key === 'GALLERY_PORT' && n === Number(server)) return translate('set.samePort')
  return null
}
