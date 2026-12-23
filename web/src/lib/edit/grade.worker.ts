// 전문 보정 미리보기를 화면과 다른 스레드에서 계산해서 슬라이더가 끊기지 않게 합니다.
import type { EditGrade } from '../../api/types'
import { GradeSource } from './grade'

export type GradeRequest =
  | { type: 'source'; data: Uint8ClampedArray<ArrayBuffer>; width: number; height: number }
  | { type: 'grade'; id: number; grade: EditGrade }

export interface GradeResponse {
  id: number
  data: Uint8ClampedArray<ArrayBuffer>
}

// tsconfig 는 DOM 타입만 쓰므로 워커 전역에서 필요한 것만 적습니다.
const scope = self as unknown as {
  onmessage: ((e: MessageEvent<GradeRequest>) => void) | null
  postMessage(message: GradeResponse, transfer: Transferable[]): void
}

let source: GradeSource | null = null
let size = 0

scope.onmessage = ({ data: msg }) => {
  if (msg.type === 'source') {
    source = new GradeSource(msg.data, msg.width, msg.height)
    size = msg.data.length
    return
  }
  const out = new Uint8ClampedArray(size)
  source?.apply(msg.grade, out)
  scope.postMessage({ id: msg.id, data: out }, [out.buffer])
}
