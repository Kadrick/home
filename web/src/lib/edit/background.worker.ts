// 배경 정리 미리보기를 화면과 다른 스레드에서 계산해서 브러시와 슬라이더가 끊기지 않게 합니다.
import { BackgroundSource, type BackgroundValues, type Mask } from './background'
import type { Pixels } from './retouch'

export type BackgroundRequest =
  | { type: 'photo'; photo: Pixels }
  | { type: 'mask'; mask: Mask }
  | { type: 'run'; id: number; values: BackgroundValues }

export interface BackgroundResponse {
  id: number
  data: Uint8ClampedArray<ArrayBuffer>
}

// tsconfig 는 DOM 타입만 쓰므로 워커 전역에서 필요한 것만 적습니다.
const scope = self as unknown as {
  onmessage: ((e: MessageEvent<BackgroundRequest>) => void) | null
  postMessage(message: BackgroundResponse, transfer: Transferable[]): void
}

let source: BackgroundSource | null = null
let size = 0
let mask: Mask | null = null

scope.onmessage = ({ data: msg }) => {
  if (msg.type === 'photo') {
    source = new BackgroundSource(msg.photo)
    size = msg.photo.data.length
  } else if (msg.type === 'mask') {
    mask = msg.mask
  } else {
    const out = new Uint8ClampedArray(size)
    if (source && mask) source.apply(mask, msg.values, out)
    scope.postMessage({ id: msg.id, data: out }, [out.buffer])
  }
}
