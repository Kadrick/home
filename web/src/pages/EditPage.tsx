import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  ApiError,
  type EditAdjust,
  type EditCrop,
  type EditFrame,
  type EditRecipe,
  type FrameAlign,
  type FrameBackground,
  type FrameFont,
  type FramePosition,
  type Media,
} from '../api'
import { AutoAdjustStarter } from '../components/AutoAdjustStarter'
import { CropOverlay } from '../components/CropOverlay'
import {
  ChevronLeftIcon,
  CropIcon,
  FlipIcon,
  FrameIcon,
  RotateLeftIcon,
  RotateRightIcon,
  SlidersIcon,
  WandIcon,
} from '../components/Icon'
import { isZeroAdjust, svgMatrixValues, ZERO_ADJUST } from '../lib/edit/colorMatrix'
import {
  fitAspect,
  flipCropH,
  FULL_CROP,
  isFullCrop,
  rotateCropCCW,
  rotateCropCW,
  rotatedSize,
  toRecipe,
} from '../lib/edit/geometry'
import { isEditable } from '../lib/edit/editable'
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
import { drawEdited, loadImage } from '../lib/edit/render'
import { displayTitle } from '../lib/format'
import { mediaHref } from '../lib/links'
import s from './EditPage.module.css'
import p from './Page.module.css'

const SLIDERS: Array<{ key: keyof EditAdjust; label: string; minus: string; plus: string }> = [
  { key: 'brightness', label: '밝기', minus: '어둡게', plus: '밝게' },
  { key: 'contrast', label: '대비', minus: '부드럽게', plus: '선명하게' },
  { key: 'saturation', label: '채도', minus: '흐리게', plus: '진하게' },
  { key: 'warmth', label: '색온도', minus: '차갑게', plus: '따뜻하게' },
]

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

type AspectKey = 'free' | 'original' | '1:1' | '4:3' | '3:2' | '16:9'
const ASPECTS: AspectKey[] = ['free', 'original', '1:1', '4:3', '3:2', '16:9']

/** 미리보기 캔버스의 긴 변 (화면 밀도를 고려해 넉넉히) */
const PREVIEW_MAX = 2048

function sameAdjust(a: EditAdjust, b: EditAdjust) {
  return SLIDERS.every(({ key }) => Math.abs(a[key] - b[key]) < 1e-9)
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
  const [cropping, setCropping] = useState(false)
  const [aspectKey, setAspectKey] = useState<AspectKey>('free')
  const [adjust, setAdjust] = useState<EditAdjust>(ZERO_ADJUST)
  const [autoValues, setAutoValues] = useState<EditAdjust | null>(null)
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
  const showFrame = frame !== null && !cropping && photoSize !== null
  // 글자 크기와 상관없는 바깥 크기·사진 자리만 먼저 계산해서 사진 canvas 를 겹칩니다.
  const frameBox = showFrame ? layoutFrame(photoSize.w, photoSize.h, frame, () => 0) : null

  const portrait = imageAspect < 1
  const aspectValue = (key: AspectKey): number | null => {
    if (key === 'free') return null
    if (key === 'original') return imageAspect
    const [w, h] = key.split(':').map(Number)
    return portrait ? h / w : w / h
  }
  const aspectLabel = (key: AspectKey) => {
    if (key === 'free') return '자유'
    if (key === 'original') return '원본 비율'
    const [w, h] = key.split(':')
    return portrait && w !== h ? `${h}:${w}` : key
  }

  useEffect(() => {
    if (!img || !canvas.current) return
    drawEdited(canvas.current, img, {
      rotate,
      flipH,
      crop: cropping ? null : crop,
      maxSize: PREVIEW_MAX,
    })
  }, [img, rotate, flipH, crop, cropping, comparing, frameOn])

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
  }, [frameKey, photoSize, fontsReady, cropping, comparing])

  // 자동 보정 값이 내 편집을 배운 값이면 몇 장을 배웠는지 (0 이면 자동 레벨)
  const [learned, setLearned] = useState(0)
  const auto = useMutation({
    mutationFn: () => api.autoAdjust(media.id),
    onSuccess: (r) => {
      setAdjust(r.adjust)
      setAutoValues(r.adjust)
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

  const autoOn = autoValues !== null && sameAdjust(adjust, autoValues)
  const toggleAuto = () => {
    if (autoOn) {
      setAdjust(ZERO_ADJUST)
      setAutoValues(null)
    } else if (autoValues) {
      setAdjust(autoValues)
    } else {
      auto.mutate()
    }
  }

  const recipe: EditRecipe = toRecipe({ rotate, flipH, crop, adjust, frame })
  const changed =
    recipe.rotate !== 0 ||
    recipe.flipH ||
    recipe.crop !== null ||
    !isZeroAdjust(recipe.adjust) ||
    recipe.frame !== null

  const save = useMutation({
    mutationFn: () => api.saveEdit(media.id, recipe),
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
  }
  const flip = () => {
    setFlipH((f) => !f)
    setCrop(flipCropH)
  }
  const chooseAspect = (key: AspectKey) => {
    setAspectKey(key)
    setCrop(fitAspect(aspectValue(key), imageAspect))
  }
  const reset = () => {
    setRotate(0)
    setFlipH(false)
    setCrop(FULL_CROP)
    setAspectKey('free')
    setAdjust(ZERO_ADJUST)
    setAutoValues(null)
    setCropping(false)
    setFrameBackground('none')
    setFramePosition('none')
    setFrameAlign('center')
    setFramePadding(1)
    setFrameTexts(frameDefaults)
    setFrameFont(DEFAULT_FRAME_FONT)
    setFrameScale(1)
    setComparing(false)
  }

  const setSlider = (key: keyof EditAdjust, value: number) => {
    setAdjust((a) => ({ ...a, [key]: value / 100 }))
  }

  const busy = save.isPending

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
        <div ref={stage} className={s.stage}>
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
                <div className={s.frame}>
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
                    }}
                    role="img"
                    aria-label={`${media.name} 편집 미리보기`}
                  />
                  {frameBox && (
                    <canvas ref={frameTextCanvas} className={s.frameFront} aria-hidden="true" />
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
          </div>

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
                    : '사진을 분석해서 밝기·대비·채도·색온도를 맞췄어요. 아래에서 더 다듬을 수 있어요.'
                  : '사진의 밝기 분포와 색을 분석해서 알맞게 맞춰요.'}
            </p>
            <AutoAdjustStarter />
          </section>

          <section className={s.group} aria-labelledby="edit-adjust">
            <h2 id="edit-adjust" className={s.groupTitle}>
              <SlidersIcon size={16} />
              조정
            </h2>
            {SLIDERS.map(({ key, label, minus, plus }) => {
              const v = Math.round(adjust[key] * 100)
              return (
                <label key={key} className={s.slider}>
                  <span className={s.sliderHead}>
                    <span>{label}</span>
                    <output className={s.sliderValue}>{v > 0 ? `+${v}` : v}</output>
                  </span>
                  <input
                    type="range"
                    min={-100}
                    max={100}
                    step={1}
                    value={v}
                    aria-label={label}
                    disabled={busy}
                    aria-valuetext={`${label} ${v === 0 ? '그대로' : `${Math.abs(v)} ${v > 0 ? plus : minus}`}`}
                    onChange={(e) => setSlider(key, Number(e.target.value))}
                    onDoubleClick={() => setSlider(key, 0)}
                  />
                </label>
              )
            })}
          </section>

          <section className={s.group} aria-labelledby="edit-shape">
            <h2 id="edit-shape" className={s.groupTitle}>
              <CropIcon size={16} />
              자르기·회전
            </h2>
            <div className={s.row}>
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
            <button
              type="button"
              className="btn btn-small"
              aria-pressed={cropping}
              disabled={busy || !img}
              onClick={() => setCropping((c) => !c)}
            >
              <CropIcon size={16} />
              {cropping ? '자르기 끝내기' : isFullCrop(crop) ? '자르기' : '자르기 다시 조정'}
            </button>
            {cropping && (
              <div className={s.chips} role="radiogroup" aria-label="자르기 비율">
                {ASPECTS.map((key) => (
                  <button
                    key={key}
                    type="button"
                    role="radio"
                    aria-checked={aspectKey === key}
                    className={s.chip}
                    onClick={() => chooseAspect(key)}
                  >
                    {aspectLabel(key)}
                  </button>
                ))}
              </div>
            )}
          </section>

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

          <div className={s.footer}>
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
                className="btn btn-primary"
                disabled={!changed || busy || !img}
                onClick={() => save.mutate()}
              >
                {busy ? '저장하는 중' : '사본으로 저장'}
              </button>
              <button
                type="button"
                className="btn"
                aria-pressed={comparing}
                disabled={!img || !changed}
                onClick={() => {
                  setComparing((c) => !c)
                  // 휴대폰에서는 도구 패널이 사진 아래라서, 비교 화면이 보이게 올려 줍니다.
                  stage.current?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' })
                }}
              >
                {comparing ? '비교 닫기' : '원본과 나란히 보기'}
              </button>
              <button
                type="button"
                className="btn btn-quiet"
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
