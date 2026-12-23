import { Tabs } from '@ark-ui/react/tabs'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  ApiError,
  type BackgroundValues,
  type EditAdjust,
  type EditCrop,
  type EditFormat,
  type EditFrame,
  type EditGrade,
  type EditRecipe,
  type FrameAlign,
  type FrameBackground,
  type FrameFont,
  type FramePosition,
  type Media,
} from '../api'
import { AutoAdjustStarter } from '../components/AutoAdjustStarter'
import { JsonFileButton } from '../components/JsonFileButton'
import { BackdropOverlay } from '../components/edit/BackdropOverlay'
import { SuggestedBackground } from '../components/edit/SuggestedBackground'
import { BackdropTools } from '../components/edit/BackdropTools'
import { ColorTools } from '../components/edit/ColorTools'
import { RetouchOverlay } from '../components/edit/RetouchOverlay'
import { RetouchTools } from '../components/edit/RetouchTools'
import { CropOverlay } from '../components/CropOverlay'
import {
  ChevronLeftIcon,
  CropIcon,
  DownloadIcon,
  FlipIcon,
  FrameIcon,
  PersonIcon,
  ResizeIcon,
  RetouchIcon,
  RotateLeftIcon,
  RotateRightIcon,
  RulerIcon,
  SlidersIcon,
  WandIcon,
} from '../components/Icon'
import { answerOf, parseAnswers, pickAnswer, saveJson } from '../lib/edit/answers'
import { applyToPixels, isZeroAdjust, svgMatrixValues, ZERO_ADJUST } from '../lib/edit/colorMatrix'
import {
  fitAspect,
  flipCropH,
  FULL_CROP,
  rotateCropCCW,
  rotateCropCW,
  rotatedSize,
  toRecipe,
} from '../lib/edit/geometry'
import { isEditable } from '../lib/edit/editable'
import { cleanGrade, gradePixels, histogram } from '../lib/edit/grade'
import { GradePreview } from '../lib/edit/gradePreview'
import {
  clampFrameInput,
  DEFAULT_FRAME_FONT,
  defaultFrameText,
  FRAME_FONTS,
  drawFrame,
  frameHasEffect,
  layoutFrame,
  loadFrameFonts,
  MAX_PADDING,
  MAX_TEXT_SCALE,
  MIN_TEXT_SCALE,
} from '../lib/edit/frame'
import {
  cropPixels,
  DEFAULT_QUALITY,
  defaultFormat,
  FORMATS,
  formatMegapixels,
  formatName,
  formatPixels,
  mimeLabel,
  hasQuality,
  LONG_EDGES,
  parseSide,
  resizeFor,
  SIZE_PRESETS,
  toOutput,
  type SizeMode,
} from '../lib/edit/output'
import { drawEdited, drawSize, loadImage } from '../lib/edit/render'
import { RetouchLayer } from '../lib/edit/retouchLayer'
import { useBackdrop, useBackdropImage } from '../lib/edit/useBackdrop'
import { useRetouch } from '../lib/edit/useRetouch'
import { zoomStyle } from '../lib/edit/zoom'
import { toaster } from '../components/ui/toaster'
import { displayTitle, formatBytes } from '../lib/format'
import { mediaHref } from '../lib/links'
import s from './EditPage.module.css'
import p from './Page.module.css'

const ADJUST_KEYS = ['brightness', 'contrast', 'saturation', 'warmth'] as const

const FRAME_BACKGROUNDS: Array<[FrameBackground, string]> = [
  ['none', '없음'],
  ['white', '흰색'],
  ['black', '검은색'],
]
const FRAME_POSITIONS: Array<[FramePosition, string]> = [
  ['bottom', '아래'],
  ['top', '위'],
  ['none', '넣지 않기'],
]
const FRAME_ALIGNS: Array<[FrameAlign, string]> = [
  ['left', '왼쪽'],
  ['center', '가운데'],
  ['right', '오른쪽'],
  ['split', '양쪽'],
]
const FRAME_FIELDS: Array<[keyof Pick<EditFrame, 'camera' | 'lens' | 'settings'>, string, string]> =
  [
    ['camera', '카메라', 'Sony ILCE-7M4'],
    ['lens', '렌즈', 'FE 24-70mm F2.8 GM II'],
    ['settings', '촬영 정보', '35mm  f/2.8  1/250s  ISO 200'],
  ]

/** 'pixels' 는 픽셀 크기(가로 x 세로)로 자르기: 비율이 그 크기에 맞춰 고정되고, 저장할 때 그 크기로 바꿉니다. */
type AspectKey = 'free' | 'original' | '1:1' | '4:3' | '3:2' | '16:9' | 'pixels'
const ASPECTS: AspectKey[] = ['free', 'original', '1:1', '4:3', '3:2', '16:9']

/** 도구 패널 탭. 한 번에 한 묶음만 보여서 패널이 길어지지 않습니다. */
type ToolTab = 'color' | 'retouch' | 'background' | 'crop' | 'frame' | 'export'

/** 미리보기 캔버스의 긴 변 (화면 밀도를 고려해 넉넉히) */
const PREVIEW_MAX = 2048
/** 배경을 정리한 사진의 긴 변. 확대하거나 잘라서 크게 볼 때만 키웁니다. */
const BACKDROP_MAX = 2048
const BACKDROP_CLOSE_MAX = 3072
/** 리터치할 때는 확대해서 보므로 더 크게. 전문 보정이 있으면 계산이 느려지지 않게 조금 줄입니다. */
const RETOUCH_PREVIEW_MAX = 4096
const RETOUCH_GRADED_MAX = 3072
/** 히스토그램을 셀 작은 사진의 긴 변 */
const HISTOGRAM_MAX = 384

/** 자동 보정으로 넣은 값. grade 가 없으면(자동 레벨) 전문 보정은 건드리지 않습니다. */
interface AutoValues {
  adjust: EditAdjust
  grade?: EditGrade
  background?: BackgroundValues
  /** 자동 보정을 누르기 전의 전문 보정. 끄면 이 값으로 돌아갑니다 */
  before: EditGrade
}

function sameGrade(a: EditGrade, b: EditGrade) {
  return JSON.stringify(cleanGrade(a)) === JSON.stringify(cleanGrade(b))
}

function sameAdjust(a: EditAdjust, b: EditAdjust) {
  return ADJUST_KEYS.every((key) => Math.abs(a[key] - b[key]) < 1e-9)
}

export function EditPage() {
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  const query = useQuery({
    queryKey: ['media', 'item', id],
    queryFn: ({ signal }) => api.get(id, signal),
    retry: (count, err) => !(err instanceof ApiError && err.status === 404) && count < 1,
  })

  const back = (
    <Link to={mediaHref({ id })} className={s.back}>
      <ChevronLeftIcon />
      사진으로
    </Link>
  )

  if (query.isPending) {
    return (
      <div className={p.page} aria-busy="true">
        <div className={s.top}>{back}</div>
        <p className={p.lede}>불러오는 중</p>
      </div>
    )
  }
  if (query.isError || !isEditable(query.data)) {
    const notFound = query.error instanceof ApiError && query.error.status === 404
    return (
      <div className={p.page}>
        <div className={s.top}>{back}</div>
        <div className={p.notice} role="alert">
          <p>
            {query.isError
              ? notFound
                ? '이 미디어를 찾을 수 없어요. 이미 삭제됐을 수 있어요.'
                : '미디어 정보를 불러오지 못했어요. 서버가 켜져 있는지 확인한 뒤 다시 시도하세요.'
              : query.data.type === 'image'
                ? 'HEIC, RAW, GIF 같은 형식은 아직 편집할 수 없어요. JPEG, PNG, WebP 사진만 편집할 수 있어요.'
                : '사진만 편집할 수 있어요.'}
          </p>
        </div>
      </div>
    )
  }
  return <Editor key={query.data.id} media={query.data} autoOnOpen={params.get('auto') === '1'} />
}

function Editor({ media, autoOnOpen }: { media: Media; autoOnOpen: boolean }) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const src = api.contentUrl(media)
  const filterId = `edit-color-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`

  const [img, setImg] = useState<HTMLImageElement | null>(null)
  const [loadError, setLoadError] = useState(false)
  const loadFailed = loadError || !src
  const [rotate, setRotate] = useState<EditRecipe['rotate']>(0)
  const [flipH, setFlipH] = useState(false)
  const [crop, setCrop] = useState<EditCrop>(FULL_CROP)
  const [tab, setTab] = useState<ToolTab>('color')
  // 자르기 탭을 열면 사진 위에 자르기 틀이 나옵니다.
  const cropping = tab === 'crop' && img !== null
  const retouching = tab === 'retouch' && img !== null
  const retouch = useRetouch()
  const { strokes } = retouch
  // 리터치 획을 입힌 사진. 쓰지 않으면 만들지 않습니다.
  const needsLayer = retouching || strokes.length > 0
  const layer = useMemo(
    () => (img && needsLayer ? RetouchLayer.create(img) : null),
    [img, needsLayer],
  )
  const picture = useMemo(() => {
    const done = layer?.sync(strokes)
    const image = done && strokes.length > 0 ? done : img
    return image && { image }
  }, [layer, strokes, img])
  const masking = tab === 'background' && img !== null
  const backdrop = useBackdrop(media.id, img)
  // 사진 위에 칠하는 탭이면 그 브러시. 확대도 브러시가 가지고 있습니다.
  const surface = retouching ? retouch : masking ? backdrop : null
  // 리터치하는 동안에는 원본에 칠하는 것이라 배경 정리를 빼고 보여 줍니다.
  const closeUp = (masking && backdrop.zoom.z > 1.2) || Math.max(crop.width, crop.height) < 0.7
  const backdropImage = useBackdropImage(
    picture?.image ?? null,
    backdrop,
    closeUp ? BACKDROP_CLOSE_MAX : BACKDROP_MAX,
    !retouching,
  )
  const shownPhoto = useMemo(() => {
    const image = (!retouching && backdropImage) || picture?.image
    return image ? { image } : null
  }, [retouching, backdropImage, picture])
  // 리터치 탭의 "리터치 전 보기"는 미리보기만 바꿉니다.
  const beforeRetouch = retouching && retouch.before
  const beforeBackdrop = masking && backdrop.before
  const [sizing, setSizing] = useState(0)
  useEffect(() => {
    if (!sizing) return
    const timer = setTimeout(() => setSizing(0), 900)
    return () => clearTimeout(timer)
  }, [sizing])
  const [aspectKey, setAspectKey] = useState<AspectKey>('free')
  // 저장 크기: 자른 그대로 / 긴 변 맞추기 / 픽셀 크기로 자르기(exact)
  const [sizeMode, setSizeMode] = useState<SizeMode>({ kind: 'original' })
  // 픽셀 크기 입력 칸 (입력 중인 글자 그대로)
  const [pixelText, setPixelText] = useState({ width: '', height: '' })
  const [longText, setLongText] = useState('')
  const [format, setFormat] = useState<EditFormat>(() => defaultFormat(media.mimeType))
  const [quality, setQuality] = useState(() => DEFAULT_QUALITY[defaultFormat(media.mimeType)])
  const [adjust, setAdjust] = useState<EditAdjust>(ZERO_ADJUST)
  const [grade, setGrade] = useState<EditGrade>({})
  const [autoValues, setAutoValues] = useState<AutoValues | null>(null)
  const [comparing, setComparing] = useState(false)
  const frameDefaults = useMemo(() => defaultFrameText(media), [media])
  const [frameBackground, setFrameBackground] = useState<FrameBackground>('none')
  const [framePosition, setFramePosition] = useState<FramePosition>('none')
  const [frameAlign, setFrameAlign] = useState<FrameAlign>('center')
  const [framePadding, setFramePadding] = useState(1)
  const [frameTexts, setFrameTexts] = useState(frameDefaults)
  const [frameFont, setFrameFont] = useState<FrameFont>(DEFAULT_FRAME_FONT)
  const [frameScale, setFrameScale] = useState(1)
  const [fontsReady, setFontsReady] = useState<string>('')
  const canvas = useRef<HTMLCanvasElement>(null)
  const frameCanvas = useRef<HTMLCanvasElement>(null)
  const frameTextCanvas = useRef<HTMLCanvasElement>(null)
  const stage = useRef<HTMLDivElement>(null)

  const frameDraft: EditFrame = {
    background: frameBackground,
    position: framePosition,
    align: frameAlign,
    ...frameTexts,
    font: frameFont,
    textScale: frameScale,
    padding: framePadding,
  }
  // 테두리도 글자도 없으면 프레임을 넣지 않습니다.
  const frame = frameHasEffect(frameDraft) ? frameDraft : null
  const frameOn = frame !== null
  const showFrameText = framePosition !== 'none'

  // 아무 프레임도 없을 때 흰색·검은색을 고르면 기본(사진 아래에 촬영 정보)으로 시작합니다.
  const chooseBackground = (key: FrameBackground) => {
    if (!frameOn && key !== 'none' && framePosition === 'none') setFramePosition('bottom')
    setFrameBackground(key)
  }

  // 고른 글꼴 파일을 불러오면 프레임을 다시 그립니다.
  useEffect(() => {
    if (!frameOn) return
    let alive = true
    // 글꼴 고르기 버튼의 "Aa" 미리보기용으로 나머지 글꼴도 미리 받아 둡니다.
    for (const [f] of FRAME_FONTS) void loadFrameFonts(f)
    void loadFrameFonts(frameFont).then((ok) => alive && ok && setFontsReady(frameFont))
    return () => {
      alive = false
    }
  }, [frameOn, frameFont])

  useEffect(() => {
    if (!src) return
    let alive = true
    loadImage(src).then(
      (loaded) => alive && setImg(loaded),
      () => alive && setLoadError(true),
    )
    return () => {
      alive = false
    }
  }, [src])

  // 회전한 이미지의 가로/세로 (사진을 불러오기 전에는 1)
  const imageAspect = useMemo(() => {
    if (!img?.naturalWidth || !img.naturalHeight) return 1
    const r = rotatedSize(img.naturalWidth, img.naturalHeight, rotate)
    return r.width / r.height
  }, [img, rotate])

  // 자른 사진의 원본 픽셀 크기 (프레임 배치 계산용)
  const photoSize = useMemo(() => {
    if (!img?.naturalWidth || !img.naturalHeight) return null
    const r = rotatedSize(img.naturalWidth, img.naturalHeight, rotate)
    return {
      w: Math.max(1, Math.round(r.width * crop.width)),
      h: Math.max(1, Math.round(r.height * crop.height)),
    }
  }, [img, rotate, crop])
  const showFrame = frame !== null && !cropping && !surface && photoSize !== null
  // 글자 크기와 상관없는 바깥 크기·사진 자리만 먼저 계산해서 사진 canvas 를 겹칩니다.
  const frameBox = showFrame ? layoutFrame(photoSize.w, photoSize.h, frame, () => 0) : null

  // 회전한 원본의 픽셀 크기와 자른 영역의 픽셀 크기
  const rotatedPixels = img?.naturalWidth
    ? rotatedSize(img.naturalWidth, img.naturalHeight, rotate)
    : null
  const cropped = rotatedPixels ? cropPixels(rotatedPixels.width, rotatedPixels.height, crop) : null
  const resize = cropped ? resizeFor(cropped, sizeMode) : null
  const outPhoto = resize ?? cropped
  // 프레임까지 두른 최종 크기
  const outFinal = outPhoto
    ? frame
      ? (() => {
          const b = layoutFrame(outPhoto.width, outPhoto.height, frame, () => 0)
          return { width: b.outW, height: b.outH }
        })()
      : outPhoto
    : null
  const output = toOutput(media.mimeType, format, quality)

  const portrait = imageAspect < 1
  const aspectValue = (key: AspectKey): number | null => {
    if (key === 'free') return null
    if (key === 'original') return imageAspect
    if (key === 'pixels') return sizeMode.kind === 'exact' ? sizeMode.width / sizeMode.height : null
    const [w, h] = key.split(':').map(Number)
    return portrait ? h / w : w / h
  }
  const aspectLabel = (key: AspectKey) => {
    if (key === 'free') return '자유'
    if (key === 'original') return '원본 비율'
    const [w, h] = key.split(':')
    return portrait && w !== h ? `${h}:${w}` : key
  }

  // 전문 보정이 없으면 canvas 에 바로 그리고(색은 SVG 필터), 있으면 픽셀을 계산해서 그립니다.
  // 자르는 중에는 사진 전체가 보이므로, 자른 사진 기준인 비네트는 빼고 보여 줍니다.
  const shownGrade = useMemo(
    () => cleanGrade(cropping ? { ...grade, vignette: 0 } : grade),
    [grade, cropping],
  )
  const graded = shownGrade !== null
  const painting = surface !== null
  const preview = useRef<GradePreview | null>(null)
  useEffect(
    () => () => {
      preview.current?.close()
      preview.current = null
    },
    [],
  )
  const shownGradeRef = useRef(shownGrade)
  useEffect(() => {
    shownGradeRef.current = shownGrade
  }, [shownGrade])

  useEffect(() => {
    const image = beforeRetouch ? img : beforeBackdrop ? picture?.image : shownPhoto?.image
    if (!image || !canvas.current) return
    const target = canvas.current
    const options = {
      rotate,
      flipH,
      crop: cropping ? null : crop,
      maxSize: masking
        ? BACKDROP_CLOSE_MAX
        : !retouching
          ? PREVIEW_MAX
          : graded
            ? RETOUCH_GRADED_MAX
            : RETOUCH_PREVIEW_MAX,
    }
    if (!graded) {
      drawEdited(target, image, options)
      preview.current?.stop()
      return
    }
    // 획을 그을 때마다 보정 전 색이 번쩍이지 않게, 크기가 같으면 따로 그려서 보정한 뒤에 옮깁니다.
    const { width, height } = drawSize(image.naturalWidth, image.naturalHeight, options)
    const same = painting && target.width === width && target.height === height
    const work = same ? document.createElement('canvas') : target
    drawEdited(work, image, options)
    preview.current ??= new GradePreview(() => canvas.current)
    if (preview.current.setSource(work) && shownGradeRef.current) {
      preview.current.render(shownGradeRef.current, same)
    }
  }, [
    img,
    picture,
    shownPhoto,
    beforeRetouch,
    beforeBackdrop,
    retouching,
    painting,
    masking,
    rotate,
    flipH,
    crop,
    cropping,
    comparing,
    frameOn,
    graded,
  ])

  // 슬라이더를 움직일 때는 사진을 다시 그리지 않고 보정만 다시 계산합니다.
  useEffect(() => {
    if (shownGrade) preview.current?.render(shownGrade)
  }, [shownGrade])

  // 히스토그램: 자른 사진을 작게 줄여 저장할 때와 같은 보정을 적용한 뒤 셉니다.
  const sample = useMemo(() => {
    if (!shownPhoto || cropping || painting) return null
    const small = document.createElement('canvas')
    if (!drawEdited(small, shownPhoto.image, { rotate, flipH, crop, maxSize: HISTOGRAM_MAX }))
      return null
    return small.getContext('2d')?.getImageData(0, 0, small.width, small.height) ?? null
  }, [shownPhoto, rotate, flipH, crop, cropping, painting])
  const levels = useMemo(() => {
    if (!sample) return null
    const data = sample.data.slice()
    if (shownGrade) gradePixels(data, sample.width, sample.height, shownGrade)
    if (!isZeroAdjust(adjust)) applyToPixels(data, adjust)
    return histogram(data)
  }, [sample, shownGrade, adjust])

  const frameKey = frame ? JSON.stringify(frame) : ''
  useEffect(() => {
    if (!frame || !photoSize || !frameCanvas.current || !frameTextCanvas.current) return
    const longest = Math.max(photoSize.w, photoSize.h) * 1.2
    const scale = Math.min(1, PREVIEW_MAX / longest)
    // 배경은 사진 아래, 글자(와 테두리 없는 프레임의 어둡게 한 부분)는 사진 위에 겹칩니다.
    drawFrame(frameCanvas.current, photoSize.w, photoSize.h, frame, scale, undefined, 'back')
    drawFrame(frameTextCanvas.current, photoSize.w, photoSize.h, frame, scale, undefined, 'front')
    // frame 은 매번 새 객체라 frameKey 로 비교합니다.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [frameKey, photoSize, fontsReady, cropping, painting, comparing])

  // 자동 보정 값이 내 편집을 배운 값이면 몇 장을 배웠는지 (0 이면 자동 레벨)
  const [learned, setLearned] = useState(0)
  const auto = useMutation({
    mutationFn: () => api.autoAdjust(media.id),
    onSuccess: (r) => {
      setAdjust(r.adjust)
      if (r.grade) setGrade(r.grade)
      if (r.background) backdrop.suggest(r.background)
      setAutoValues({
        adjust: r.adjust,
        grade: r.grade,
        background: r.background,
        before: grade,
      })
      setLearned(r.method.startsWith('personal') ? (r.samples ?? 0) : 0)
    },
  })

  // ?auto=1 로 들어오면 (상세 화면의 "자동 보정" 버튼) 바로 자동 보정 값을 받아 미리 보여 줍니다.
  const autoStarted = useRef(false)
  useEffect(() => {
    if (!autoOnOpen || autoStarted.current) return
    autoStarted.current = true
    auto.mutate()
  }, [autoOnOpen, auto])

  const autoOn =
    autoValues !== null &&
    sameAdjust(adjust, autoValues.adjust) &&
    (!autoValues.grade || sameGrade(grade, autoValues.grade))
  // 보정값 파일: 슬라이더·곡선 값만 담습니다. 자르기나 프레임은 사진마다 달라서 넣지 않습니다.
  const valuesTouched =
    !isZeroAdjust(adjust) ||
    cleanGrade(grade) !== null ||
    Object.values(backdrop.effective).some(Boolean)
  const saveValues = () =>
    saveJson(
      `${media.name.replace(/\.[^.]*$/, '')}-보정값.json`,
      answerOf(media, adjust, grade, backdrop.effective),
    )
  const loadValues = (text: string) => {
    const file = parseAnswers(text)
    const item = file && pickAnswer(file, media)
    if (!item) {
      toaster.create({
        type: 'error',
        title: file
          ? '이 파일에는 이 사진의 보정값이 없어요.'
          : '보정값 파일이 아니거나 값이 잘못됐어요.',
      })
      return
    }
    setAdjust(item.adjust)
    setGrade(item.grade ?? {})
    if (item.background) backdrop.suggest(item.background, true)
    setAutoValues(null)
    toaster.create({ type: 'success', title: '보정값을 불러왔어요. 저장하기 전에 확인하세요.' })
  }

  const toggleAuto = () => {
    if (autoOn) {
      setAdjust(ZERO_ADJUST)
      if (autoValues.grade) setGrade(autoValues.before)
      if (autoValues.background) backdrop.undoSuggestion()
      setAutoValues(null)
    } else if (autoValues) {
      setAdjust(autoValues.adjust)
      if (autoValues.background) backdrop.suggest(autoValues.background)
      if (autoValues.grade) {
        setGrade(autoValues.grade)
        setAutoValues({ ...autoValues, before: grade })
      }
    } else {
      auto.mutate()
    }
  }

  const recipe: EditRecipe = toRecipe({
    retouch: strokes,
    rotate,
    flipH,
    crop,
    adjust,
    grade,
    frame,
    resize,
    output,
  })
  const changed =
    strokes.length > 0 ||
    backdrop.active ||
    recipe.rotate !== 0 ||
    recipe.flipH ||
    recipe.crop !== null ||
    !isZeroAdjust(recipe.adjust) ||
    recipe.grade != null ||
    recipe.frame !== null ||
    recipe.resize != null ||
    recipe.output != null

  const save = useMutation({
    mutationFn: async () => {
      const background = await backdrop.encode()
      return api.saveEdit(media.id, background ? { ...recipe, background } : recipe)
    },
    onSuccess: async (created) => {
      queryClient.setQueryData(['media', 'item', created.id], created)
      await queryClient.invalidateQueries({ queryKey: ['media', 'list'] })
      void navigate(mediaHref(created))
    },
  })

  // 화면에 보이는 사진을 기준으로 돌립니다. 반전된 상태에서는 회전 방향이 반대로 저장돼야
  // "회전 → 반전" 순서의 결과가 화면에서 본 것과 같아집니다.
  const turn = (clockwise: boolean) => {
    const step = clockwise !== flipH ? 90 : 270
    setRotate((r) => ((r + step) % 360) as EditRecipe['rotate'])
    setCrop((c) => (clockwise ? rotateCropCW(c) : rotateCropCCW(c)))
    // 픽셀 크기로 자르는 중이면 가로·세로도 같이 돌립니다.
    if (sizeMode.kind === 'exact') setExact(sizeMode.height, sizeMode.width, false)
  }
  const flip = () => {
    setFlipH((f) => !f)
    setCrop(flipCropH)
  }
  const chooseAspect = (key: AspectKey) => {
    setAspectKey(key)
    setCrop(fitAspect(aspectValue(key), imageAspect))
    if (sizeMode.kind === 'exact') setSizeMode({ kind: 'original' })
    setPixelText({ width: '', height: '' })
  }
  // 픽셀 크기로 자르기: 그 비율의 가장 큰 가운데 영역으로 틀을 맞추고, 저장할 때 그 크기로 바꿉니다.
  const setExact = (width: number, height: number, refit = true) => {
    setSizeMode({ kind: 'exact', width, height })
    setPixelText({ width: String(width), height: String(height) })
    setAspectKey('pixels')
    if (refit) setCrop(fitAspect(width / height, imageAspect))
  }
  const typePixels = (key: 'width' | 'height', text: string) => {
    const next = { ...pixelText, [key]: text }
    setPixelText(next)
    const w = parseSide(next.width)
    const h = parseSide(next.height)
    if (w && h) {
      setSizeMode({ kind: 'exact', width: w, height: h })
      setAspectKey('pixels')
      setCrop(fitAspect(w / h, imageAspect))
    }
  }
  const clearExact = () => {
    setSizeMode({ kind: 'original' })
    setPixelText({ width: '', height: '' })
    setAspectKey('free')
  }
  const chooseFormat = (f: EditFormat) => {
    setFormat(f)
    setQuality(DEFAULT_QUALITY[f])
  }
  const reset = () => {
    retouch.reset()
    backdrop.reset()
    setRotate(0)
    setFlipH(false)
    setCrop(FULL_CROP)
    setAspectKey('free')
    setSizeMode({ kind: 'original' })
    setPixelText({ width: '', height: '' })
    setLongText('')
    chooseFormat(defaultFormat(media.mimeType))
    setAdjust(ZERO_ADJUST)
    setGrade({})
    setAutoValues(null)
    setFrameBackground('none')
    setFramePosition('none')
    setFrameAlign('center')
    setFramePadding(1)
    setFrameTexts(frameDefaults)
    setFrameFont(DEFAULT_FRAME_FONT)
    setFrameScale(1)
    setComparing(false)
  }

  const busy = save.isPending
  // 추천한 배경 값은 인물을 찾아야 들어갑니다. 그 전에 저장하면 배경이 빠집니다.
  const findingBackground = backdrop.suggested !== null && backdrop.find.isPending

  return (
    <div className={p.page}>
      <title>{`${media.name} 편집 - home`}</title>
      <div className={s.top}>
        <Link to={mediaHref(media)} className={s.back}>
          <ChevronLeftIcon />
          사진으로
        </Link>
      </div>

      {/* 색 보정 미리보기: 서버와 같은 행렬을 SVG 필터로 적용 */}
      <svg className={s.defs} aria-hidden="true" focusable="false">
        <filter id={filterId} colorInterpolationFilters="sRGB">
          <feColorMatrix type="matrix" values={svgMatrixValues(adjust)} />
        </filter>
      </svg>

      <div className={s.layout}>
        <div
          ref={stage}
          className={s.stage}
          data-pinned={
            comparing ? undefined : tab === 'color' ? 'color' : surface ? 'brush' : undefined
          }
        >
          {loadFailed ? (
            <p className={s.stageMessage}>사진을 불러오지 못했어요.</p>
          ) : !img ? (
            <p className={s.stageMessage}>사진을 불러오는 중</p>
          ) : (
            <div className={comparing ? s.compare : s.single}>
              {comparing && (
                <figure className={s.pane}>
                  <img className={s.picture} src={src} alt={`${media.name} 원본`} />
                  <figcaption className={s.caption}>원본</figcaption>
                </figure>
              )}
              <figure className={s.pane}>
                <div className={s.frame} data-zoomed={painting || undefined}>
                  {frameBox && (
                    <canvas
                      ref={frameCanvas}
                      className={s.picture}
                      style={{ aspectRatio: `${frameBox.outW} / ${frameBox.outH}` }}
                      aria-hidden="true"
                    />
                  )}
                  <canvas
                    ref={canvas}
                    className={frameBox ? s.framedPhoto : s.picture}
                    style={{
                      filter: isZeroAdjust(adjust) ? undefined : `url(#${filterId})`,
                      ...(frameBox && photoSize
                        ? {
                            left: `${(frameBox.photoX / frameBox.outW) * 100}%`,
                            top: `${(frameBox.photoY / frameBox.outH) * 100}%`,
                            width: `${(photoSize.w / frameBox.outW) * 100}%`,
                            height: `${(photoSize.h / frameBox.outH) * 100}%`,
                          }
                        : {}),
                      ...(surface && zoomStyle(surface.zoom)),
                    }}
                    role="img"
                    aria-label={`${media.name} 편집 미리보기`}
                  />
                  {frameBox && (
                    <canvas ref={frameTextCanvas} className={s.frameFront} aria-hidden="true" />
                  )}
                  {retouching && photoSize && (
                    <RetouchOverlay
                      retouch={retouch}
                      view={{ rotate, flipH, crop }}
                      photo={photoSize}
                      source={{ w: img.naturalWidth, h: img.naturalHeight }}
                      findOffset={(stroke) => layer?.healOffset(stroke) ?? [0, 0]}
                      sizing={sizing > 0}
                      disabled={busy}
                    />
                  )}
                  {masking && photoSize && (
                    <BackdropOverlay
                      backdrop={backdrop}
                      view={{ rotate, flipH, crop }}
                      photo={photoSize}
                      source={{ w: img.naturalWidth, h: img.naturalHeight }}
                      sizing={sizing > 0}
                      disabled={busy}
                    />
                  )}
                  {cropping && (
                    <CropOverlay
                      crop={crop}
                      onChange={setCrop}
                      aspect={aspectValue(aspectKey)}
                      imageAspect={imageAspect}
                    />
                  )}
                </div>
                {comparing && <figcaption className={s.caption}>편집</figcaption>}
              </figure>
            </div>
          )}
          {auto.isPending && <p className={s.badge}>자동 보정 값을 계산하는 중</p>}
        </div>

        <aside className={s.panel} aria-label="편집 도구">
          <div>
            <h1 className={s.name}>사진 편집</h1>
            <p className={s.file}>{displayTitle(media.name)}</p>
            <p className={s.facts} aria-label="원본 정보">
              {rotatedPixels && (
                <span>
                  {formatPixels(rotatedPixels)} px
                  {formatMegapixels(rotatedPixels) && ` (${formatMegapixels(rotatedPixels)})`}
                </span>
              )}
              <span>{formatBytes(media.size)}</span>
              <span>{mimeLabel(media.mimeType)}</span>
            </p>
          </div>

          <Tabs.Root
            className={s.tabs}
            value={tab}
            onValueChange={(d) => setTab(d.value as ToolTab)}
            lazyMount
            unmountOnExit
          >
            <Tabs.List className={s.tabList} aria-label="편집 도구 묶음">
              <Tabs.Trigger className={s.tab} value="color">
                <SlidersIcon size={16} />색
              </Tabs.Trigger>
              <Tabs.Trigger className={s.tab} value="retouch" disabled={!img}>
                <RetouchIcon size={16} />
                리터치
              </Tabs.Trigger>
              <Tabs.Trigger className={s.tab} value="background" disabled={!img}>
                <PersonIcon size={16} />
                배경
              </Tabs.Trigger>
              <Tabs.Trigger className={s.tab} value="crop" disabled={!img}>
                <CropIcon size={16} />
                자르기
              </Tabs.Trigger>
              <Tabs.Trigger className={s.tab} value="frame">
                <FrameIcon size={16} />
                프레임
              </Tabs.Trigger>
              <Tabs.Trigger className={s.tab} value="export">
                <DownloadIcon size={16} />
                형식·크기
              </Tabs.Trigger>
              <Tabs.Indicator className={s.tabIndicator} />
            </Tabs.List>

            <Tabs.Content className={s.tabPanel} value="color">
              <section className={s.group} aria-labelledby="edit-auto">
                <h2 id="edit-auto" className={s.groupTitle}>
                  <WandIcon size={16} />
                  자동 보정
                </h2>
                <button
                  type="button"
                  className={`btn ${autoOn ? '' : 'btn-primary'}`}
                  aria-pressed={autoOn}
                  disabled={auto.isPending || busy}
                  onClick={toggleAuto}
                >
                  {auto.isPending ? '분석하는 중' : autoOn ? '자동 보정 끄기' : '자동 보정'}
                </button>
                <p className={s.note}>
                  {auto.isError
                    ? '자동 보정 값을 받지 못했어요. 다시 눌러 보세요.'
                    : autoOn
                      ? learned > 0
                        ? `내가 저장한 편집 ${learned}장을 배워서 맞췄어요. 아래에서 더 다듬으면 다음 추천에 반영돼요.`
                        : '사진을 분석해서 알맞게 맞췄어요. 아래에서 더 다듬을 수 있어요.'
                      : '사진의 밝기 분포와 색을 분석해서 알맞게 맞춰요.'}
                </p>
                <SuggestedBackground backdrop={backdrop} />
                <AutoAdjustStarter />
              </section>

              <section className={s.group} aria-labelledby="edit-adjust">
                <h2 id="edit-adjust" className="visually-hidden">
                  조정
                </h2>
                <ColorTools
                  adjust={adjust}
                  onAdjust={(key, value) => setAdjust((a) => ({ ...a, [key]: value }))}
                  grade={grade}
                  onGrade={setGrade}
                  histogram={levels}
                  disabled={busy}
                />
              </section>

              <section className={s.group} aria-labelledby="edit-values">
                <h2 id="edit-values" className={s.groupTitle}>
                  보정값 파일
                </h2>
                <div className={s.row}>
                  <button
                    type="button"
                    className="btn btn-small"
                    disabled={busy || !valuesTouched}
                    onClick={saveValues}
                  >
                    파일로 저장
                  </button>
                  <JsonFileButton label="불러올 보정값 파일" disabled={busy} onText={loadValues}>
                    불러오기
                  </JsonFileButton>
                </div>
                <p className={s.note}>
                  지금 색 보정과 배경 정리 값을 JSON으로 저장해서 다른 사진에 그대로 쓸 수 있어요.
                </p>
              </section>
            </Tabs.Content>

            <Tabs.Content className={s.tabPanel} value="retouch">
              <section className={s.group} aria-labelledby="edit-retouch">
                <h2 id="edit-retouch" className="visually-hidden">
                  리터치
                </h2>
                <RetouchTools
                  retouch={retouch}
                  onSizing={() => setSizing((n) => n + 1)}
                  disabled={busy}
                />
              </section>
            </Tabs.Content>

            <Tabs.Content className={s.tabPanel} value="background">
              <section className={s.group} aria-labelledby="edit-background">
                <h2 id="edit-background" className="visually-hidden">
                  배경 정리
                </h2>
                <BackdropTools
                  backdrop={backdrop}
                  onSizing={() => setSizing((n) => n + 1)}
                  disabled={busy}
                />
              </section>
            </Tabs.Content>

            <Tabs.Content className={s.tabPanel} value="crop">
              <section className={s.group} aria-labelledby="edit-rotate">
                <h2 id="edit-rotate" className={s.groupTitle}>
                  <RotateRightIcon size={16} />
                  회전·반전
                </h2>
                <div className={s.toolRow}>
                  <button
                    type="button"
                    className="btn btn-small"
                    disabled={busy}
                    onClick={() => turn(false)}
                  >
                    <RotateLeftIcon size={16} />
                    왼쪽으로
                  </button>
                  <button
                    type="button"
                    className="btn btn-small"
                    disabled={busy}
                    onClick={() => turn(true)}
                  >
                    <RotateRightIcon size={16} />
                    오른쪽으로
                  </button>
                  <button
                    type="button"
                    className="btn btn-small"
                    aria-pressed={flipH}
                    disabled={busy}
                    onClick={flip}
                  >
                    <FlipIcon size={16} />
                    좌우 반전
                  </button>
                </div>
              </section>

              <section className={s.group} aria-labelledby="edit-ratio">
                <h2 id="edit-ratio" className={s.groupTitle}>
                  <CropIcon size={16} />
                  비율로 자르기
                </h2>
                <div className={s.chips} role="radiogroup" aria-label="자르기 비율">
                  {ASPECTS.map((key) => (
                    <button
                      key={key}
                      type="button"
                      role="radio"
                      aria-checked={aspectKey === key}
                      className={s.chip}
                      disabled={busy}
                      onClick={() => chooseAspect(key)}
                    >
                      {aspectLabel(key)}
                    </button>
                  ))}
                </div>
              </section>

              <section className={s.group} aria-labelledby="edit-pixels">
                <h2 id="edit-pixels" className={s.groupTitle}>
                  <RulerIcon size={16} />
                  픽셀 크기로 자르기
                </h2>
                <div className={s.pixelRow}>
                  <label className={s.field}>
                    <span>가로</span>
                    <input
                      className={s.input}
                      inputMode="numeric"
                      size={1}
                      value={pixelText.width}
                      placeholder={cropped ? String(cropped.width) : ''}
                      disabled={busy}
                      onChange={(e) => typePixels('width', e.target.value.replace(/[^0-9]/g, ''))}
                    />
                  </label>
                  <button
                    type="button"
                    className={`btn btn-small btn-quiet ${s.swap}`}
                    aria-label="가로 세로 바꾸기"
                    title="가로 세로 바꾸기"
                    disabled={busy || sizeMode.kind !== 'exact'}
                    onClick={() =>
                      sizeMode.kind === 'exact' && setExact(sizeMode.height, sizeMode.width)
                    }
                  >
                    ⇄
                  </button>
                  <label className={s.field}>
                    <span>세로</span>
                    <input
                      className={s.input}
                      inputMode="numeric"
                      size={1}
                      value={pixelText.height}
                      placeholder={cropped ? String(cropped.height) : ''}
                      disabled={busy}
                      onChange={(e) => typePixels('height', e.target.value.replace(/[^0-9]/g, ''))}
                    />
                  </label>
                  <span className={s.unit}>px</span>
                </div>
                <div className={s.presets} role="group" aria-label="자주 쓰는 크기">
                  {SIZE_PRESETS.map((preset) => (
                    <button
                      key={preset.label}
                      type="button"
                      className={s.chip}
                      aria-pressed={
                        sizeMode.kind === 'exact' &&
                        sizeMode.width === preset.width &&
                        sizeMode.height === preset.height
                      }
                      disabled={busy}
                      onClick={() => setExact(preset.width, preset.height)}
                    >
                      {preset.label}
                      <span className={s.chipSub}>
                        {preset.width}×{preset.height}
                      </span>
                    </button>
                  ))}
                </div>
                <p className={s.note} aria-live="polite">
                  {cropped && sizeMode.kind === 'exact'
                    ? `자른 영역 ${formatPixels(cropped)} px → ${formatPixels(sizeMode)} px로 ${
                        sizeMode.width > cropped.width
                          ? '키워서 저장해요 (화질이 떨어질 수 있어요).'
                          : '줄여서 저장해요.'
                      }`
                    : cropped
                      ? `지금 자른 영역은 ${formatPixels(cropped)} px이에요. 가로·세로를 적으면 그 비율로 자르고 그 크기로 저장해요.`
                      : '사진을 불러오는 중'}
                </p>
                {sizeMode.kind === 'exact' && (
                  <button type="button" className="btn btn-small btn-quiet" onClick={clearExact}>
                    크기 지정 끄기
                  </button>
                )}
              </section>
            </Tabs.Content>

            <Tabs.Content className={s.tabPanel} value="frame">
              <section className={s.group} aria-labelledby="edit-frame">
                <h2 id="edit-frame" className={s.groupTitle}>
                  <FrameIcon size={16} />
                  EXIF 프레임
                </h2>
                <div className={s.option}>
                  <span className={s.optionLabel} id="frame-kind">
                    프레임 종류
                  </span>
                  <div className={s.chips} role="radiogroup" aria-labelledby="frame-kind">
                    {FRAME_BACKGROUNDS.map(([key, label]) => (
                      <button
                        key={key}
                        type="button"
                        role="radio"
                        aria-checked={frameBackground === key}
                        className={s.chip}
                        disabled={busy}
                        onClick={() => chooseBackground(key)}
                      >
                        <span className={s.swatch} data-color={key} aria-hidden="true" />
                        {label}
                      </button>
                    ))}
                  </div>
                </div>
                <div className={s.option}>
                  <span className={s.optionLabel} id="frame-position">
                    EXIF 정보 위치
                  </span>
                  <div className={s.chips} role="radiogroup" aria-labelledby="frame-position">
                    {FRAME_POSITIONS.map(([key, label]) => (
                      <button
                        key={key}
                        type="button"
                        role="radio"
                        aria-checked={framePosition === key}
                        className={s.chip}
                        disabled={busy}
                        onClick={() => setFramePosition(key)}
                      >
                        {label}
                      </button>
                    ))}
                  </div>
                </div>
                {!frameOn && (
                  <p className={s.note}>
                    {frameBackground === 'none'
                      ? '프레임 종류나 EXIF 정보 위치를 고르면 바로 미리 보여요. 프레임 없이 위치만 고르면 사진 위에 글자를 얹어요.'
                      : '테두리 두께가 0이고 글자도 없어서 프레임이 들어가지 않아요.'}
                  </p>
                )}
                {frameOn && showFrameText && (
                  <div className={s.option}>
                    <span className={s.optionLabel} id="frame-align">
                      정렬
                    </span>
                    <div className={s.chips} role="radiogroup" aria-labelledby="frame-align">
                      {FRAME_ALIGNS.map(([key, label]) => (
                        <button
                          key={key}
                          type="button"
                          role="radio"
                          aria-checked={frameAlign === key}
                          className={s.chip}
                          disabled={busy}
                          onClick={() => setFrameAlign(key)}
                        >
                          {label}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                {frameBackground !== 'none' && (
                  <label className={s.slider}>
                    <span className={s.sliderHead}>
                      <span>테두리 두께</span>
                      <output className={s.sliderValue}>{Math.round(framePadding * 100)}%</output>
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={MAX_PADDING * 100}
                      step={10}
                      value={Math.round(framePadding * 100)}
                      aria-label="테두리 두께"
                      aria-valuetext={
                        framePadding === 0
                          ? '테두리 없이 글자 띠만'
                          : `${Math.round(framePadding * 100)}%`
                      }
                      disabled={busy}
                      onChange={(e) => setFramePadding(Number(e.target.value) / 100)}
                      onDoubleClick={() => setFramePadding(1)}
                    />
                  </label>
                )}
                {frameOn && showFrameText && (
                  <>
                    {FRAME_FIELDS.map(([key, label, placeholder]) => (
                      <label key={key} className={s.field}>
                        <span>{label}</span>
                        <input
                          className={s.input}
                          size={1}
                          value={frameTexts[key]}
                          placeholder={placeholder}
                          disabled={busy}
                          spellCheck={false}
                          autoComplete="off"
                          onChange={(e) =>
                            setFrameTexts((t) => ({ ...t, [key]: clampFrameInput(e.target.value) }))
                          }
                        />
                      </label>
                    ))}
                    <div className={s.chips} role="radiogroup" aria-label="프레임 글꼴">
                      {FRAME_FONTS.map(([key, label]) => (
                        <button
                          key={key}
                          type="button"
                          role="radio"
                          aria-checked={frameFont === key}
                          className={`${s.chip} ${s.fontChip}`}
                          data-font={key}
                          disabled={busy}
                          onClick={() => setFrameFont(key)}
                        >
                          <span className={s.fontSample} aria-hidden="true">
                            Aa
                          </span>
                          {label}
                        </button>
                      ))}
                    </div>
                    <label className={s.slider}>
                      <span className={s.sliderHead}>
                        <span>글자 크기</span>
                        <output className={s.sliderValue}>{Math.round(frameScale * 100)}%</output>
                      </span>
                      <input
                        type="range"
                        min={MIN_TEXT_SCALE * 100}
                        max={MAX_TEXT_SCALE * 100}
                        step={5}
                        value={Math.round(frameScale * 100)}
                        aria-label="글자 크기"
                        disabled={busy}
                        onChange={(e) => setFrameScale(Number(e.target.value) / 100)}
                        onDoubleClick={() => setFrameScale(1)}
                      />
                    </label>
                    <p className={s.note}>
                      {frameDefaults.camera || frameDefaults.settings
                        ? '사진의 EXIF에서 채웠어요. 고칠 수 있어요. 영문·숫자·기호만 찍혀요.'
                        : '이 사진에서 읽은 촬영 정보가 없어요. 직접 적을 수 있어요. 영문·숫자·기호만 찍혀요.'}
                    </p>
                  </>
                )}
              </section>
            </Tabs.Content>

            <Tabs.Content className={s.tabPanel} value="export">
              <section className={s.group} aria-labelledby="edit-format">
                <h2 id="edit-format" className={s.groupTitle}>
                  <DownloadIcon size={16} />
                  저장 형식
                </h2>
                <div className={s.chips} role="radiogroup" aria-label="저장 형식">
                  {FORMATS.map(([key, label]) => (
                    <button
                      key={key}
                      type="button"
                      role="radio"
                      aria-checked={format === key}
                      className={s.chip}
                      disabled={busy}
                      onClick={() => chooseFormat(key)}
                    >
                      {label}
                    </button>
                  ))}
                </div>
                {hasQuality(format) && (
                  <label className={s.slider}>
                    <span className={s.sliderHead}>
                      <span>품질</span>
                      <output className={s.sliderValue}>{quality}</output>
                    </span>
                    <input
                      type="range"
                      min={10}
                      max={100}
                      step={1}
                      value={quality}
                      aria-label="품질"
                      disabled={busy}
                      onChange={(e) => setQuality(Number(e.target.value))}
                      onDoubleClick={() => setQuality(DEFAULT_QUALITY[format])}
                    />
                  </label>
                )}
                <p className={s.note}>
                  {format === 'jpeg'
                    ? '어디서나 열리는 형식이에요. 촬영 정보(EXIF)와 색 프로필을 그대로 옮겨요.'
                    : format === 'webp'
                      ? '같은 화질에서 JPEG보다 작아요. 웹·SNS 올리기에 좋아요. 촬영 정보(EXIF)는 빠져요.'
                      : '화질 손실이 없지만 파일이 커요. 촬영 정보(EXIF)는 빠져요.'}
                </p>
              </section>

              <section className={s.group} aria-labelledby="edit-size">
                <h2 id="edit-size" className={s.groupTitle}>
                  <ResizeIcon size={16} />
                  저장 크기
                </h2>
                {sizeMode.kind === 'exact' ? (
                  <>
                    <p className={s.note}>자르기에서 {formatPixels(sizeMode)} px로 정했어요.</p>
                    <button type="button" className="btn btn-small btn-quiet" onClick={clearExact}>
                      크기 지정 끄기
                    </button>
                  </>
                ) : (
                  <>
                    <div className={s.chips} role="radiogroup" aria-label="저장 크기">
                      <button
                        type="button"
                        role="radio"
                        aria-checked={sizeMode.kind === 'original'}
                        className={s.chip}
                        disabled={busy}
                        onClick={() => {
                          setSizeMode({ kind: 'original' })
                          setLongText('')
                        }}
                      >
                        원본 크기
                      </button>
                      {LONG_EDGES.map((edge) => (
                        <button
                          key={edge}
                          type="button"
                          role="radio"
                          aria-checked={sizeMode.kind === 'long' && sizeMode.edge === edge}
                          className={s.chip}
                          disabled={busy}
                          onClick={() => {
                            setSizeMode({ kind: 'long', edge })
                            setLongText(String(edge))
                          }}
                        >
                          긴 변 {edge}
                        </button>
                      ))}
                    </div>
                    <label className={`${s.field} ${s.longField}`}>
                      <span>긴 변 직접 입력 (px)</span>
                      <input
                        className={s.input}
                        inputMode="numeric"
                        size={1}
                        value={longText}
                        placeholder={cropped ? String(Math.max(cropped.width, cropped.height)) : ''}
                        disabled={busy}
                        onChange={(e) => {
                          const text = e.target.value.replace(/[^0-9]/g, '')
                          setLongText(text)
                          const edge = parseSide(text)
                          setSizeMode(edge ? { kind: 'long', edge } : { kind: 'original' })
                        }}
                      />
                    </label>
                    <p className={s.note}>긴 변을 줄이기만 하고, 원본보다 크게 키우지는 않아요.</p>
                  </>
                )}
              </section>
            </Tabs.Content>
          </Tabs.Root>

          <div className={s.footer}>
            {outFinal && (
              <p className={s.summary} aria-label="저장할 사진">
                <span className={s.summaryLabel}>저장</span>
                <span>{formatPixels(outFinal)} px</span>
                <span>
                  {formatName(format)}
                  {hasQuality(format) && ` ${quality}`}
                </span>
              </p>
            )}
            {save.isError && (
              <p className={s.error} role="alert">
                {save.error instanceof ApiError && save.error.code !== 'internal'
                  ? save.error.message
                  : '저장하지 못했어요. 다시 시도하세요.'}
              </p>
            )}
            <div className={s.row}>
              <button
                type="button"
                className="btn btn-small btn-primary"
                disabled={!changed || busy || !img || findingBackground}
                onClick={() => save.mutate()}
              >
                {busy ? '저장하는 중' : '사본으로 저장'}
              </button>
              <button
                type="button"
                className="btn btn-small"
                aria-pressed={comparing}
                disabled={!img || !changed}
                onClick={() => {
                  setComparing((c) => !c)
                  if (tab === 'crop') setTab('color')
                  // 휴대폰에서는 도구 패널이 사진 아래라서, 비교 화면이 보이게 올려 줍니다.
                  stage.current?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' })
                }}
              >
                {comparing ? '비교 닫기' : '원본과 나란히 보기'}
              </button>
              <button
                type="button"
                className="btn btn-small btn-quiet"
                disabled={!changed || busy}
                onClick={reset}
              >
                초기화
              </button>
            </div>
            <p className={s.note}>원본은 그대로 두고, 편집한 사진을 새 항목으로 저장해요.</p>
          </div>
        </aside>
      </div>
    </div>
  )
}
