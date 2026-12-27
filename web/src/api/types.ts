// 백엔드(Go)와 맞춘 API 모양. 바뀌면 이 파일과 backend 쪽을 함께 고칩니다.

import type {
  AiFile,
  AiStatus,
  AutotagStatus,
  ServerSettings,
  ServerStatus,
  SettingValues,
} from './serverTypes'
import type { UpdateStatus } from './updateTypes'

export * from './serverTypes'
export * from './updateTypes'

export type MediaType = 'video' | 'image' | 'audio' | 'other'

export interface Media {
  id: string
  /** 사용자가 올린 원래 파일명 */
  name: string
  mimeType: string
  type: MediaType
  /** 바이트 단위 */
  size: number
  /** 올린 시각. RFC 3339 */
  createdAt: string
  /**
   * 찍은 시각(카메라 시계). 카메라가 시간대를 기록했으면 "2024-05-01T13:45:10+09:00",
   * 아니면 시간대가 없습니다. 모르면 null 이거나 없습니다. 화면에는 lib/format 의 takenWallTime 으로 바꿔 씁니다.
   */
  takenAt?: string | null
  /** 편집본이면 편집에 쓴 원본의 id. 원본이 지워졌거나 편집본이 아니면 없습니다. */
  sourceId?: string
  /** 사진에서 읽은 카메라 (사진 정리 API). 모르면 null 이거나 없습니다. */
  camera?: MediaCamera | null
  /** 사진에서 읽은 촬영 설정 (사진 정리 API) */
  exif?: MediaExif | null
  /** 파일의 실제 픽셀 가로·세로 (EXIF 방향을 적용하기 전). 모르면 null 이거나 없습니다. */
  width?: number | null
  height?: number | null
  /** EXIF 방향 1~8. 5~8 이면 화면에서는 가로·세로가 바뀝니다. */
  orientation?: number | null
  /** 사진마다 다는 자유 글 (예: "코믹월드 2일차 야외"). 없으면 '' */
  caption?: string
  /** 사진에 나온 모델 (합사면 여러 명, 넣은 순서) */
  people?: PersonRef[]
  /** 붙은 태그. source 가 auto 면 자동 태깅이 단 것 */
  tags?: TagRef[]
}

/**
 * 태그 종류. event 행사, work 작품(게임·애니), character 캐릭터(parentId 로 작품),
 * general 자유 태그, category 자동 분류(영어 slug, 화면 이름은 번역)
 */
export type TagKind = 'event' | 'work' | 'character' | 'general' | 'category'

/** 사진에 붙은 모델 */
export interface PersonRef {
  id: string
  /** 활동명 */
  name: string
  /** 인스타그램 아이디 ('@' 없이). 없으면 '' */
  instagram: string
  /** X(트위터) 아이디. 없으면 '' */
  x: string
}

/** 모델 목록의 한 줄 */
export interface Person extends PersonRef {
  note: string
  mediaCount: number
  /** 가장 최근 사진의 촬영(정렬 기준) 시각. 사진이 없으면 없음 */
  lastAt?: string
  createdAt: string
}

export interface PersonInput {
  name: string
  /** '@아이디'나 프로필 주소를 넣어도 서버가 아이디만 남깁니다 */
  instagram: string
  x: string
  note: string
}

export type PeopleSort = 'name' | 'count' | 'recent'

/** 사진에 붙은 태그 */
export interface TagRef {
  id: string
  kind: TagKind
  name: string
  parentId?: string
  /** 캐릭터의 작품 이름 */
  parentName?: string
  source: 'manual' | 'auto'
  /** 자동 태그의 확신도 0~1 */
  confidence?: number
  /** 자동 태그를 단 분석기 이름 */
  analyzer?: string
}

/** 태그 목록의 한 줄 */
export interface Tag {
  id: string
  kind: TagKind
  name: string
  parentId?: string
  mediaCount: number
}

export interface TagInput {
  kind: TagKind
  name: string
  /** 캐릭터의 작품 태그 id */
  parentId?: string
}

/** 사진 하나의 라벨을 통째로 바꿀 때 보내는 값 */
export interface LabelsInput {
  caption: string
  /** 모델 id, 보여줄 순서대로 */
  people: string[]
  /** 태그 id. 빠진 자동 태그는 서버가 숨기고 다시 붙이지 않습니다 */
  tags: string[]
}

export interface MediaCamera {
  deviceId: string
  /** 화면 표시용, 예: "Sony ILCE-7M4" */
  label: string
  make: string
  model: string
}

export interface MediaExif {
  lens?: string
  iso?: number
  /** "1/250" */
  exposureTime?: string
  fNumber?: number
  /** mm */
  focalLength?: number
}

/** 사진 둘레에 촬영 정보를 적는 프레임. 글자는 영문·숫자·기호만 (서버 글꼴에 있는 글자) */
export interface EditFrame {
  /** 프레임 종류. none 은 테두리 없이 사진 위에 글자를 얹습니다 */
  background: FrameBackground
  /** 촬영 정보 위치. 없으면 bottom, none 은 글자 없이 테두리만 */
  position?: FramePosition
  /** 글자 정렬. 없으면 center. split 은 왼쪽 카메라·렌즈 / 오른쪽 촬영 값 */
  align?: FrameAlign
  /** 예전 값(classic=center, split=split). align 이 없을 때만 씁니다 */
  style?: 'classic' | 'split'
  camera: string
  lens: string
  settings: string
  /** 글꼴. 없으면 barlow */
  font?: FrameFont
  /** 글자 크기 배율 0.5~2. 없으면 1 */
  textScale?: number
  /** 테두리 두께 배율 0~3. 없으면 1(긴 변의 3%) */
  padding?: number
}

export type FrameBackground = 'white' | 'black' | 'none'
export type FramePosition = 'bottom' | 'top' | 'none'
export type FrameAlign = 'center' | 'left' | 'right' | 'split'

export type FrameFont = 'barlow' | 'go' | 'serif' | 'mono'

/** 색 보정 값. 모두 -1~1, 0 이면 그대로입니다. */
export interface EditAdjust {
  brightness: number
  contrast: number
  saturation: number
  /** + 따뜻하게(노랗게), - 차갑게(푸르게) */
  warmth: number
}

export type MixerColor =
  'red' | 'orange' | 'yellow' | 'green' | 'aqua' | 'blue' | 'purple' | 'magenta'

/** 한 색상 범위의 색상·채도·밝기 이동 (-1~1) */
export interface MixerShift {
  hue?: number
  saturation?: number
  luminance?: number
}

/** 톤 곡선이 지나는 점: 입력 x → 출력 y (0~1) */
export interface CurvePoint {
  x: number
  y: number
}

/** 전문 보정 값. 슬라이더는 -1~1 이고, 없거나 0 이면 그대로입니다. */
export interface EditGrade {
  /** 1 이면 +2 EV */
  exposure?: number
  highlights?: number
  shadows?: number
  whites?: number
  blacks?: number
  /** + 자홍, - 초록 */
  tint?: number
  vibrance?: number
  /** 잔무늬(피부결) */
  texture?: number
  /** 넓은 부분 대비 */
  clarity?: number
  /** 0~1 */
  sharpness?: number
  /** - 가장자리 어둡게, + 밝게 */
  vignette?: number
  curves?: { rgb?: CurvePoint[]; r?: CurvePoint[]; g?: CurvePoint[]; b?: CurvePoint[] }
  mixer?: Partial<Record<MixerColor, MixerShift>>
}

/** 회전·반전까지 적용한 이미지 기준 0~1 비율 */
export interface EditCrop {
  x: number
  y: number
  width: number
  height: number
}

/** 픽셀 크기 */
export interface EditSize {
  width: number
  height: number
}

/** 저장 형식. jpeg·webp 는 품질(1~100)을 고를 수 있고, 0 이나 없으면 서버 기본값입니다. */
export type EditFormat = 'jpeg' | 'png' | 'webp'
export interface EditOutput {
  format: EditFormat
  quality?: number
}

export type RetouchTool = 'heal' | 'clone' | 'smooth'

/**
 * 리터치 브러시로 한 번 그은 획. 좌표는 회전하기 전 원본 기준 0~1 비율입니다.
 * 그래서 나중에 돌리거나 잘라도 획이 어긋나지 않습니다.
 */
export interface RetouchStroke {
  tool: RetouchTool
  /** 획이 지나는 점 [x, y] */
  points: Array<[number, number]>
  /** 브러시 반지름 / 사진의 긴 변 */
  radius: number
  /** 0 초과 1 이하 */
  strength: number
  /** heal·clone 이 픽셀을 가져올 자리: 칠한 자리에서 떨어진 정도 (가로·세로 비율) */
  offset?: [number, number]
}

/** 인물은 그대로 두고 배경만 정리하는 값. 0 이면 그대로입니다. */
export interface EditBackground {
  /**
   * 회전하기 전 원본 전체를 덮는 PNG (base64). 빨강 = 인물, 초록 = 지울 자리.
   * 크기는 사진과 달라도 됩니다 (긴 변 2048 까지).
   */
  mask: string
  /** 흐리기 0~1 */
  blur: number
  /** 색 누르기 0~1. 튀는 색일수록 많이 누릅니다 */
  mute: number
  /** 밝기 -1~1 */
  brightness: number
}

/** 배경 정리 값에서 사진마다 다른 마스크를 뺀 것 */
export type BackgroundValues = Omit<EditBackground, 'mask'>

/**
 * 편집 내용. 적용 순서: 리터치 → 배경 정리 → 회전(시계 방향) → 좌우 반전 → 자르기 → 크기 바꾸기 → 색 보정 → 프레임.
 * resize 는 자른 사진을 그 픽셀 크기로 바꾸고(프레임은 그 바깥), output 은 저장 형식입니다.
 * output 이 없으면 PNG 는 PNG, 나머지는 JPEG 품질 92 로 저장합니다.
 */
export interface EditRecipe {
  /** 리터치 획. 순서대로 적용됩니다 */
  retouch?: RetouchStroke[]
  background?: EditBackground
  rotate: 0 | 90 | 180 | 270
  flipH: boolean
  crop: EditCrop | null
  adjust: EditAdjust
  /** 전문 보정. adjust 보다 먼저 적용됩니다 */
  grade?: EditGrade | null
  frame?: EditFrame | null
  resize?: EditSize | null
  output?: EditOutput | null
}

export interface AutoAdjustResult {
  adjust: EditAdjust
  /** 전문 보정 추천. 학습기가 배운 항목이나 기본 성향이 있을 때만 있습니다 */
  grade?: EditGrade
  /** 배경 정리 추천. 인물 자리는 subjectMask 로 따로 찾습니다 */
  background?: BackgroundValues
  /**
   * 보정 값을 계산한 방식: "auto-levels-v1"(자동 레벨), "personal-v1"(내가 저장한 편집을 배운 값).
   * 기본 성향을 켜면 "personal-v1+skin-bright" 처럼 뒤에 붙습니다.
   */
  method: string
  /** 학습에 쓴 편집 수 (자동 레벨만 쓰면 0) */
  samples?: number
}

/** 처음 정답 만들기(Claude 에게 몇 장 맡기기) 진행 상황 */
export interface AutoAdjustBootstrap {
  running: boolean
  total: number
  done: number
  failed: number
  error?: string
  startedAt?: string
  finishedAt?: string
}

/** 보정값 파일에 담는 사진 한 장 (서버의 autoadjust.Answer) */
export interface AnswerItem {
  mediaId?: string
  name: string
  sha256?: string
  /** 사진의 생김새. 다른 서버에서 같은 사진을 찾는 데 씁니다 */
  look?: string
  adjust: EditAdjust
  grade?: EditGrade
  /** 배경 정리 값. 인물 자리는 사진마다 달라서 담지 않습니다 */
  background?: BackgroundValues
  reason?: string
  /** me = 내가 편집한 값, 그 밖에는 모델 이름 */
  origin?: string
}

export interface AnswersFile {
  items: AnswerItem[]
}

/** 보정값 파일을 가져온 결과 */
export interface ImportAnswersResult {
  matched: { name: string; mediaId: string; mediaName: string }[]
  /** 서버에서 같은 사진을 찾지 못한 파일 이름 */
  missing: string[]
}

/** 자동 보정 학습 상태 (GET /api/auto-adjust/status) */
export interface AutoAdjustStatus {
  /** builtin = 자동 레벨만, command = 내 편집을 배우는 학습기 */
  mode: 'builtin' | 'command'
  method: string
  /** 지금 모델이 배운 편집 수 */
  samples: number
  /** 지금 학습에 쓸 수 있는 편집 수 (내 편집 + Claude 정답) */
  available: number
  /** 그중 Claude 가 만든 정답 수 */
  seeds: number
  training: boolean
  trainedAt?: string | null
  /** 처음 보는 사진에서 내 최종값과의 평균 차이 (-1~1). 편집 6장부터 나옵니다 */
  metrics?: { folds: number; baselineMae: number; modelMae: number; colorMae?: number }
  /** 모델이 함께 쓰는 태그. 색만 볼 때보다 정확해질 때만 있습니다 (예전 서버에는 없음) */
  tags?: { kind: TagKind | 'person'; name: string }[]
  /** 사진 주제(people, landscape 등)마다 배운 편집 수. 배우지 않은 주제에는 자동 레벨만 씁니다 */
  subjects?: Record<string, number>
  /** 처음 정답을 만들어 줄 모델. 없으면 꺼짐 */
  teacher?: string
  bootstrap?: AutoAdjustBootstrap
  error?: string
}

export interface MediaPage {
  items: Media[]
  nextCursor: string | null
}

/** 목록 순서. 둘 다 최신 것부터이고, taken 은 촬영 시각이 없으면 올린 시각을 씁니다. */
export type MediaSort = 'uploaded' | 'taken'

export interface ListParams {
  type?: MediaType
  /** 없으면 uploaded */
  sort?: MediaSort
  /** 모델 id */
  person?: string
  /** 태그 id. 작품이면 그 캐릭터가 붙은 사진도 나옵니다 */
  tag?: string
  cursor?: string
  limit?: number
}

/**
 * 이름이 같은 두 파일이 얼마나 같은지. same 똑같은 파일, sameShot 같은 때 찍은 사진(다시 내보낸 파일 등),
 * unknown 촬영 정보가 없어 모름, different 이름만 같은 다른 사진
 */
export type Sameness = 'same' | 'sameShot' | 'unknown' | 'different'

/** 올리려는 파일과 이름이 같은, 보관함에 있는 파일 */
export interface SameNameMatch {
  /** 이름이 같은 파일 중 가장 비슷한 것 */
  media: Media
  kind: Sameness
  /** 이름이 같은 파일 수 */
  count: number
}

export interface ReplaceResult {
  /** 대치한 뒤의 미디어. id 가 새로 바뀝니다 (identical 이면 있던 그대로) */
  media: Media
  /** replaced 바꿨음, identical 내용이 똑같아 있던 것을 그대로 둠, kept 다른 사진이라 둘 다 둠 */
  result: 'replaced' | 'identical' | 'kept'
  /** 공개 중이던 사진이 비공개가 됐는지 */
  unpublished?: boolean
}

export interface UploadOptions {
  onProgress?: (loaded: number, total: number) => void
  signal?: AbortSignal
}

export interface MediaApi {
  list(params: ListParams, signal?: AbortSignal): Promise<MediaPage>
  get(id: string, signal?: AbortSignal): Promise<Media>
  upload(file: File, options?: UploadOptions): Promise<Media>
  /** names 중 이미 보관함에 있는 이름 */
  takenNames(names: string[], signal?: AbortSignal): Promise<string[]>
  /** 아직 올리지 않은 파일을 이름이 같은 파일과 비교합니다. 이름이 같은 파일이 없으면 null */
  compareUpload(file: File, signal?: AbortSignal): Promise<SameNameMatch | null>
  /**
   * 파일을 올려 id 를 대치합니다. different 는 다른 사진인 줄 알고 골랐다는 뜻이고,
   * 없으면 서버가 다른 사진으로 판단했을 때 지우지 않고 둘 다 둡니다.
   */
  replace(
    id: string,
    file: File,
    options?: UploadOptions & { different?: boolean },
  ): Promise<ReplaceResult>
  remove(id: string): Promise<void>
  /** 사진을 분석해 자동 보정 값을 받습니다. 파일은 바뀌지 않습니다. */
  autoAdjust(id: string, signal?: AbortSignal): Promise<AutoAdjustResult>
  /** 자동 보정 학습 상태 */
  autoAdjustStatus(signal?: AbortSignal): Promise<AutoAdjustStatus>
  /** 저장한 편집으로 지금 다시 배웁니다. 끝날 때까지 기다립니다 */
  trainAutoAdjust(): Promise<AutoAdjustStatus>
  /** 사진 count 장을 Claude 에게 맡겨 처음 정답을 만들고 학습합니다 (뒤에서 돌고 바로 돌아옴). */
  bootstrapAutoAdjust(count: number): Promise<AutoAdjustBootstrap>
  /** 저장한 편집과 처음 정답의 보정값 전부 */
  exportAnswers(): Promise<AnswersFile>
  /** 보정값 파일을 처음 정답으로 가져옵니다. 같은 사진은 서버가 찾고, 뒤에서 다시 배웁니다 */
  importAnswers(file: AnswersFile): Promise<ImportAnswersResult>
  /**
   * 사진에서 인물을 찾아 흰색으로 칠한 흑백 PNG (GET /api/media/{id}/subject.png).
   * 서버에 설치하지 않았으면 409 cutout_off 입니다. CPU 로 돌면 수십 초 걸릴 수 있습니다.
   */
  subjectMask(id: string, signal?: AbortSignal): Promise<Blob>
  /** 편집을 적용한 새 미디어를 만듭니다. 원본은 그대로 남습니다. */
  saveEdit(id: string, recipe: EditRecipe): Promise<Media>
  /** 원본 파일 주소. video/img/audio 태그의 src 로 바로 씁니다 (Range 지원). */
  contentUrl(media: Pick<Media, 'id'>): string
  /** 서버가 응답하면 true (GET /api/health) */
  health(signal?: AbortSignal): Promise<boolean>
  /**
   * 목록용 썸네일 주소 (긴 변 640px JPEG). 서버가 만들 수 없는 형식이면 404(no_preview)라서
   * 화면은 원본으로 대신 그립니다.
   */
  thumbUrl(media: Pick<Media, 'id'>): string
  /** 공개 갤러리에 올렸는지 (GET /api/media/{id}/public) */
  getPublic(id: string, signal?: AbortSignal): Promise<PublicStatus>
  /** true 면 공개(PUT), false 면 공개 취소(DELETE). 사진이 아니면 422 not_publishable */
  setPublic(id: string, value: boolean): Promise<PublicStatus>
  /** 이 화면이 붙은 서버 종류 (GET /api/site). 공개 서버면 보기 전용 갤러리만 보여줍니다. */
  site(signal?: AbortSignal): Promise<SiteInfo>
  /** 공개한 사진 목록, 최근 공개 순 (GET /api/gallery) */
  galleryList(params: GalleryListParams, signal?: AbortSignal): Promise<GalleryPage>
  /** 공개한 사진 하나 (GET /api/gallery/{id}). 공개하지 않았으면 404 */
  galleryItem(id: string, signal?: AbortSignal): Promise<GalleryItem>
  /** 모델 목록 (GET /api/people) */
  people(sort: PeopleSort, signal?: AbortSignal): Promise<Person[]>
  /** 모델 추가. 같은 이름이 있으면 409 duplicate */
  createPerson(input: PersonInput): Promise<Person>
  updatePerson(id: string, input: PersonInput): Promise<Person>
  deletePerson(id: string): Promise<void>
  /** 태그 목록. kind 가 없으면 전체 */
  tags(kind?: TagKind, signal?: AbortSignal): Promise<Tag[]>
  /** 태그 추가. 같은 태그가 이미 있으면 그것을 돌려줍니다 */
  createTag(input: TagInput): Promise<Tag>
  /** 사진의 캡션·모델·태그를 통째로 바꾸고 바뀐 미디어를 돌려줍니다 */
  setLabels(id: string, input: LabelsInput): Promise<Media>
  /** 서버 상태 (GET /api/server). 예전 서버면 404 */
  serverStatus(signal?: AbortSignal): Promise<ServerStatus>
  /** 웹에서 바꿀 수 있는 설정 (GET /api/settings) */
  serverSettings(signal?: AbortSignal): Promise<ServerSettings>
  /** 설정 저장. 다시 시작해야 적용됩니다. 틀린 값이면 ApiError.field 에 키가 들어 있습니다 */
  saveServerSettings(values: SettingValues): Promise<ServerSettings>
  /** 다시 시작 예약. 답을 받은 뒤 서버가 잠깐 내려갑니다 */
  restartServer(): Promise<void>
  /** 서버 로그를 모두 비우고 비운 바이트를 돌려줍니다 */
  clearLogs(): Promise<{ freed: number }>
  /** 자동 태깅 진행과 학습 상태 (GET /api/autotag) */
  autotagStatus(signal?: AbortSignal): Promise<AutotagStatus>
  /** 모든 사진을 다시 분석. 바로 돌아오고 뒤에서 진행됩니다 */
  reanalyzeAll(): Promise<{ queued: number }>
  /** 직접 고친 태그를 지금 배우기. 진행은 autotagStatus 로 봅니다 */
  trainAutotag(): Promise<void>
  /** AI 모델 상태와 연산 장치 (GET /api/ai) */
  aiStatus(signal?: AbortSignal): Promise<AiStatus>
  /** 태깅 AI를 GPU용으로 설치. 진행은 aiStatus 의 setup 이고, 끝나면 서버가 다시 시작됩니다 */
  setupGpu(): Promise<void>
  /** 설치해 둔 AI 모델과 Python 환경 (GET /api/ai/files). 몇 초 걸릴 수 있습니다 */
  aiFiles(signal?: AbortSignal): Promise<{ items: AiFile[] }>
  /** 고른 것을 지우고 비운 바이트를 돌려줍니다 */
  removeAiFiles(ids: string[]): Promise<{ freed: number }>
  /** 서버 버전과 업데이트 진행 상태 (GET /api/update, 관리용 서버만) */
  updateStatus(signal?: AbortSignal): Promise<UpdateStatus>
  /** 새 버전이 있는지 지금 확인 */
  checkUpdate(): Promise<UpdateStatus>
  /** 업데이트 시작. 바로 돌아오고, 진행은 updateStatus 로 봅니다 */
  applyUpdate(): Promise<UpdateStatus>
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  /** 설정 저장에서 틀린 칸의 키 */
  readonly field?: string

  constructor(status: number, code: string, message: string, field?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.field = field
  }
}

export class UploadCanceledError extends Error {
  constructor() {
    super('upload canceled')
    this.name = 'UploadCanceledError'
  }
}

/** 공개 갤러리의 사진 하나. 파일명과 촬영 위치는 들어 있지 않습니다. */
export interface GalleryItem {
  id: string
  /** 크게 보기용 이미지의 크기 (방향을 바로 세운 뒤) */
  width: number
  height: number
  /** RFC 3339 */
  publishedAt: string
  thumbUrl: string
  imageUrl: string
  /** 사진 이름 (확장자 뺌). 예전 서버면 없음 */
  title?: string
  /** 찍은 날 "2024-05-01" (카메라 시계 기준). 기록이 없으면 없음 */
  takenOn?: string
  /** 캡션 (공개 서버). 없으면 '' 이거나 없음 */
  caption?: string
  /** 모델 이름과 SNS (크레딧) */
  people?: PersonRef[]
  /** 행사·작품·캐릭터·일반 태그 (자동 분류는 빠짐) */
  tags?: TagRef[]
}

export interface PublicStatus {
  public: boolean
  /** 공개 중일 때만 있습니다 */
  item?: GalleryItem
}

export interface SiteInfo {
  /** admin: 관리용 서버(Tailscale), public: 인터넷에 연 읽기 전용 갤러리 서버 */
  mode: 'admin' | 'public'
}

export interface GalleryListParams {
  cursor?: string
  limit?: number
}

export interface GalleryPage {
  items: GalleryItem[]
  nextCursor: string | null
}
