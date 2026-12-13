import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, ApiError, type EditAdjust, type EditCrop, type EditRecipe, type Media } from '../api'
import { CropOverlay } from '../components/CropOverlay'
import {
  ChevronLeftIcon,
  CropIcon,
  FlipIcon,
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
  const canvas = useRef<HTMLCanvasElement>(null)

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
  }, [img, rotate, flipH, crop, cropping, comparing])

  const auto = useMutation({
    mutationFn: () => api.autoAdjust(media.id),
    onSuccess: (r) => {
      setAdjust(r.adjust)
      setAutoValues(r.adjust)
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

  const recipe: EditRecipe = toRecipe({ rotate, flipH, crop, adjust })
  const changed =
    recipe.rotate !== 0 || recipe.flipH || recipe.crop !== null || !isZeroAdjust(recipe.adjust)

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
        <div className={s.stage}>
          {loadFailed ? (
            <p className={s.stageMessage}>사진을 불러오지 못했어요.</p>
          ) : !img ? (
            <p className={s.stageMessage}>사진을 불러오는 중</p>
          ) : comparing ? (
            <img className={s.picture} src={src} alt={`${media.name} 원본`} />
          ) : (
            <div className={s.frame}>
              <canvas
                ref={canvas}
                className={s.picture}
                style={{ filter: isZeroAdjust(adjust) ? undefined : `url(#${filterId})` }}
                role="img"
                aria-label={`${media.name} 편집 미리보기`}
              />
              {cropping && (
                <CropOverlay
                  crop={crop}
                  onChange={setCrop}
                  aspect={aspectValue(aspectKey)}
                  imageAspect={imageAspect}
                />
              )}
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
                  ? '사진을 분석해서 밝기·대비·채도·색온도를 맞췄어요. 아래에서 더 다듬을 수 있어요.'
                  : '사진의 밝기 분포와 색을 분석해서 알맞게 맞춰요.'}
            </p>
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
                onClick={() => setComparing((c) => !c)}
              >
                {comparing ? '편집 보기' : '원본과 비교'}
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
