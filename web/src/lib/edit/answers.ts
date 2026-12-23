import type {
  AnswerItem,
  AnswersFile,
  BackgroundValues,
  EditAdjust,
  EditGrade,
  Media,
} from '../../api/types'
import { ZERO_ADJUST } from './colorMatrix'
import { cleanGrade, SLIDER_KEYS } from './grade'

// 보정값 파일(JSON). 서버 화면에서 한꺼번에 내보내는 파일과 편집 화면의 한 장짜리 파일이 같은 모양입니다.
// 서버의 autoadjust.Answer 와 같아야 합니다.

const isObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

/** min~1 사이 숫자만 통과. 없으면 0 */
function amount(v: unknown, min = -1): number {
  if (v === undefined) return 0
  if (typeof v !== 'number' || !(v >= min && v <= 1)) throw new Error('bad value')
  return v
}

function readAdjust(v: unknown): EditAdjust {
  if (v === undefined) return ZERO_ADJUST
  if (!isObject(v)) throw new Error('bad adjust')
  return {
    brightness: amount(v.brightness),
    contrast: amount(v.contrast),
    saturation: amount(v.saturation),
    warmth: amount(v.warmth),
  }
}

function readGrade(v: unknown): EditGrade {
  if (v === undefined || v === null) return {}
  if (!isObject(v)) throw new Error('bad grade')
  for (const key of SLIDER_KEYS) amount(v[key], key === 'sharpness' ? 0 : -1)
  for (const shift of Object.values(isObject(v.mixer) ? v.mixer : {})) {
    if (!isObject(shift)) throw new Error('bad mixer')
    for (const key of ['hue', 'saturation', 'luminance']) amount(shift[key])
  }
  for (const pts of Object.values(isObject(v.curves) ? v.curves : {})) {
    if (!Array.isArray(pts) || pts.length === 1 || pts.length > 16) throw new Error('bad curve')
    pts.forEach((p: unknown, i) => {
      if (!isObject(p) || typeof p.x !== 'number' || typeof p.y !== 'number') {
        throw new Error('bad curve')
      }
      amount(p.x, 0)
      amount(p.y, 0)
      if (i > 0 && p.x <= (pts[i - 1] as { x: number }).x) throw new Error('bad curve')
    })
  }
  // 모르는 항목은 cleanGrade 가 버립니다.
  return cleanGrade(v as EditGrade) ?? {}
}

function readBackground(v: unknown): BackgroundValues | undefined {
  if (v === undefined || v === null) return undefined
  if (!isObject(v)) throw new Error('bad background')
  return { blur: amount(v.blur, 0), mute: amount(v.mute, 0), brightness: amount(v.brightness) }
}

/** 파일 내용을 읽습니다. 보정값 파일이 아니거나 값이 잘못됐으면 null 입니다. */
export function parseAnswers(text: string): AnswersFile | null {
  try {
    const data: unknown = JSON.parse(text)
    if (!isObject(data) || !Array.isArray(data.items) || data.items.length === 0) return null
    const items = data.items.map((v: unknown): AnswerItem => {
      if (!isObject(v)) throw new Error('bad item')
      return {
        ...v,
        name: typeof v.name === 'string' ? v.name : '',
        adjust: readAdjust(v.adjust),
        grade: readGrade(v.grade),
        background: readBackground(v.background),
      }
    })
    return { items }
  } catch {
    return null
  }
}

/** 파일에서 이 사진의 값을 고릅니다. 한 장짜리 파일이면 다른 사진에서 저장한 값이어도 씁니다. */
export function pickAnswer(
  file: AnswersFile,
  media: Pick<Media, 'id' | 'name'>,
): AnswerItem | undefined {
  const { items } = file
  if (items.length === 1) return items[0]
  const byId = items.find((a) => a.mediaId === media.id)
  if (byId) return byId
  const named = items.filter((a) => a.name.toLowerCase() === media.name.toLowerCase())
  return named.length === 1 ? named[0] : undefined
}

export function answerOf(
  media: Pick<Media, 'id' | 'name'>,
  adjust: EditAdjust,
  grade: EditGrade,
  background?: BackgroundValues,
): AnswersFile {
  const item: AnswerItem = { mediaId: media.id, name: media.name, adjust, origin: 'me' }
  const clean = cleanGrade(grade)
  if (clean) item.grade = clean
  if (background && Object.values(background).some((v) => v !== 0)) {
    const { blur, mute, brightness } = background
    item.background = { blur, mute, brightness }
  }
  return { items: [item] }
}

/** 브라우저의 내려받기로 JSON 파일을 저장합니다. */
export function saveJson(name: string, data: unknown) {
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }),
  )
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}
