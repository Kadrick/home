import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api'
import s from './AutoAdjustStarter.module.css'

/** 학습기는 3장부터 배운 값을 씁니다. 그보다 적으면 정답을 받은 적이 있어도 다시 권합니다. */
const START_BELOW = 3
const COUNT = 10

/**
 * 사진 몇 장을 Claude 에게 맡겨 처음 정답을 만들게 합니다.
 * 서버에 학습기(AUTOADJUST=command)와 Claude(AUTOADJUST_TEACHER=claude)가 켜져 있을 때만 보입니다.
 */
export function AutoAdjustStarter() {
  const client = useQueryClient()
  const status = useQuery({
    queryKey: ['auto-adjust-status'],
    queryFn: ({ signal }) => api.autoAdjustStatus(signal),
    refetchInterval: (q) =>
      q.state.data?.bootstrap?.running || q.state.data?.training ? 2000 : false,
    retry: false,
  })
  const start = useMutation({
    mutationFn: () => api.bootstrapAutoAdjust(COUNT),
    onSettled: () => client.invalidateQueries({ queryKey: ['auto-adjust-status'] }),
  })

  const st = status.data
  if (!st || st.mode !== 'command' || !st.teacher) return null
  const boot = st.bootstrap
  const running = boot?.running ?? false
  const received = (boot?.done ?? 0) > 0
  // 이미 편집한 사진이 많아도, Claude 의 정답을 받은 적이 없으면 시작할 수 있어야 합니다.
  if (!running && !boot && st.seeds > 0 && st.samples >= START_BELOW) return null

  if (running && boot) {
    const pct = boot.total ? Math.round(((boot.done + boot.failed) / boot.total) * 100) : 0
    return (
      <div className={s.box}>
        <p className={s.note}>
          Claude가 사진을 보고 보정 값을 정하는 중이에요 ({boot.done + boot.failed}/{boot.total}).
          다 되면 그 값으로 먼저 배워요.
        </p>
        <div
          className={s.track}
          role="progressbar"
          aria-label="Claude 처음 정답 만들기"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={pct}
        >
          <div className={s.fill} style={{ width: `${pct}%` }} />
        </div>
      </div>
    )
  }

  if (boot && received && st.samples >= START_BELOW) {
    return (
      <div className={s.box}>
        <p className={s.note}>
          Claude가 정해 준 {st.seeds}장{st.samples > st.seeds ? '도 함께' : '으로 먼저'} 배웠어요.
          이제 자동 보정을 누르면 그 값을 바탕으로 맞춰요.
          {boot.failed > 0 && ` (${boot.failed}장은 받지 못했어요)`}
        </p>
      </div>
    )
  }

  return (
    <div className={s.box}>
      <p className={s.note}>
        {st.samples === 0 && '아직 배운 편집이 없어요. '}Claude가 사진 {COUNT}장을 보고 보정 값을
        정해 주면, 그걸 처음 정답으로 삼아 배워요. 위치 정보를 지운 사본만 보내고, 내가 같은 사진을
        편집하면 내 편집이 우선이에요.
      </p>
      <button
        type="button"
        className="btn btn-small"
        disabled={start.isPending}
        onClick={() => start.mutate()}
      >
        {start.isPending ? '시작하는 중' : `Claude에게 ${COUNT}장 맡기기`}
      </button>
      {(start.isError || (boot && !received && boot.error)) && (
        <p className={s.note} role="alert">
          {start.error instanceof Error
            ? start.error.message
            : `Claude에게 받지 못했어요: ${boot?.error}`}
        </p>
      )}
    </div>
  )
}
