import { ApiError } from '../../api'
import type { Backdrop } from '../../lib/edit/useBackdrop'
import e from './edit.module.css'

/** 자동 보정이나 보정값 파일이 배경 값도 넣었을 때, 그 결과를 알려 줍니다. */
export function SuggestedBackground({ backdrop }: { backdrop: Backdrop }) {
  const { suggested, find, hasSubject, values } = backdrop
  if (!suggested) return null
  const percent = (v: number) => Math.round(v * 100)
  const text = find.isError
    ? find.error instanceof ApiError && find.error.code === 'cutout_off'
      ? '배경 정리 값도 있지만 서버에 인물 찾기가 없어서 넣지 못했어요. 배경 탭에 켜는 방법이 있어요.'
      : '인물을 찾지 못해서 배경은 그대로 뒀어요.'
    : hasSubject
      ? `배경도 흐리기 ${percent(values.blur)}, 색 누르기 ${percent(values.mute)}으로 정리했어요. 배경 탭에서 고칠 수 있어요.`
      : find.isSuccess
        ? '인물을 찾지 못해서 배경은 그대로 뒀어요.'
        : '배경도 정리하려고 인물을 찾는 중이에요. 끝나면 저장할 수 있어요.'
  return (
    <p className={e.note} role="status">
      {text}
    </p>
  )
}
