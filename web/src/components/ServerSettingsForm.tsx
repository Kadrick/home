import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import {
  api,
  ApiError,
  type ServerSetting,
  type ServerStatus,
  type SettingKey,
  type SettingValues,
} from '../api'
import { useT, type MessageKey } from '../i18n'
import { movedUrl } from '../lib/serverRestart'
import { checkSetting } from '../lib/serverSettings'
import { ConfirmDialog } from './ui/ConfirmDialog'
import p from '../pages/Page.module.css'
import l from './labels/Labels.module.css'
import s from './ServerSettingsForm.module.css'

const GROUPS: { title: MessageKey; keys: SettingKey[] }[] = [
  { title: 'server.group.network', keys: ['SERVER_PORT', 'GALLERY_PORT', 'MAX_UPLOAD_MB'] },
  { title: 'server.group.autotag', keys: ['AUTOTAG_ANALYZERS', 'AUTOTAG_MIN_CONFIDENCE'] },
  { title: 'server.group.device', keys: ['AUTOTAG_DEVICE', 'CUTOUT_DEVICE'] },
  {
    title: 'server.group.autoadjust',
    keys: ['AUTOADJUST', 'AUTOADJUST_PRIOR', 'AUTOADJUST_RETRAIN_EVERY', 'AUTOADJUST_TEACHER'],
  },
  { title: 'server.group.logs', keys: ['LOG_KEEP_DAYS'] },
]

const HINTS: Partial<Record<SettingKey, MessageKey>> = {
  SERVER_PORT: 'set.SERVER_PORT.hint',
  GALLERY_PORT: 'set.GALLERY_PORT.hint',
  MAX_UPLOAD_MB: 'set.MAX_UPLOAD_MB.hint',
  AUTOTAG_ANALYZERS: 'set.AUTOTAG_ANALYZERS.hint',
  AUTOTAG_MIN_CONFIDENCE: 'set.AUTOTAG_MIN_CONFIDENCE.hint',
  AUTOTAG_DEVICE: 'set.AUTOTAG_DEVICE.hint',
  AUTOADJUST_PRIOR: 'set.AUTOADJUST_PRIOR.hint',
  AUTOADJUST_RETRAIN_EVERY: 'set.AUTOADJUST_RETRAIN_EVERY.hint',
  AUTOADJUST_TEACHER: 'set.AUTOADJUST_TEACHER.hint',
  LOG_KEEP_DAYS: 'set.LOG_KEEP_DAYS.hint',
}

/** 서버 설정을 고치고 저장한 뒤 다시 시작합니다. */
export function ServerSettingsForm({
  status,
  restarting,
  onRestart,
}: {
  status: ServerStatus
  restarting: boolean
  onRestart: (port?: number) => Promise<void>
}) {
  const t = useT()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<SettingValues>({})
  const [confirming, setConfirming] = useState(false)

  const query = useQuery({
    queryKey: ['server', 'settings'],
    queryFn: ({ signal }) => api.serverSettings(signal),
    staleTime: 0,
  })
  const save = useMutation({
    mutationFn: (values: SettingValues) => api.saveServerSettings(values),
    onSuccess: (data) => {
      queryClient.setQueryData(['server', 'settings'], data)
      setDraft({})
    },
  })

  if (query.isPending) return <p className={p.lede}>{t('common.loading')}</p>
  if (!query.data) {
    return (
      <div className={p.notice} role="alert">
        <p>{t('server.settingsFailed')}</p>
        <button type="button" className="btn" onClick={() => void query.refetch()}>
          {t('common.retry')}
        </button>
      </div>
    )
  }
  const { editable, items, pending, configPath } = query.data
  if (!editable) {
    return (
      <section className={p.section}>
        <h2 className={p.sectionTitle}>{t('server.settings')}</h2>
        <p className={p.lede}>{t('server.devOnly')}</p>
      </section>
    )
  }

  const byKey = new Map(items.map((i) => [i.key, i]))
  const valueOf = (key: SettingKey) => draft[key] ?? byKey.get(key)?.value ?? ''
  const changes: SettingValues = {}
  for (const i of items) {
    const v = draft[i.key]?.trim()
    if (v !== undefined && v !== i.value) changes[i.key] = v
  }
  const count = Object.keys(changes).length
  const errors = new Map<SettingKey, string>()
  for (const i of items) {
    const message = checkSetting(i, valueOf(i.key), valueOf('SERVER_PORT'))
    if (message && !i.fixed) errors.set(i.key, message)
  }
  const failed = save.error instanceof ApiError ? save.error : null
  if (failed?.field && byKey.has(failed.field as SettingKey)) {
    const key = failed.field as SettingKey
    if (!errors.has(key)) {
      errors.set(key, failed.code === 'port_in_use' ? t('set.portInUse') : failed.message)
    }
  }
  const saveError = save.isError
    ? failed && !failed.field
      ? failed.message
      : t('server.saveFailed')
    : null

  const change = (key: SettingKey, value: string) => {
    save.reset()
    setDraft((d) => ({ ...d, [key]: value }))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (count > 0 && errors.size === 0) setConfirming(true)
  }

  // 저장한 뒤(또는 이미 저장된 채로) 다시 시작하면 쓰게 될 포트
  const nextPort = Number(valueOf('SERVER_PORT'))
  const portMoves = nextPort !== status.port
  const nextUrl = movedUrl(window.location, status.port, nextPort)
  const apply = async () => {
    setConfirming(false)
    try {
      if (count > 0) await save.mutateAsync(changes)
    } catch {
      return // save.error 로 보여 줍니다
    }
    await onRestart(portMoves ? nextPort : undefined)
  }
  const busy = restarting || save.isPending
  const command = status.os === 'windows' ? `& "${status.executable}"` : `sudo ${status.executable}`
  const folder = status.os === 'windows' ? 'D:/media' : '/srv/media'

  return (
    <>
      <form className={p.section} onSubmit={submit} noValidate aria-label={t('server.settings')}>
        <h2 className={p.sectionTitle}>{t('server.settings')}</h2>
        <fieldset className={s.groups} disabled={busy}>
          {GROUPS.map((group) => (
            <section key={group.title} className={s.group}>
              <h3 className={s.groupTitle}>{t(group.title)}</h3>
              <div className={s.fields}>
                {group.keys.map((key) => {
                  const item = byKey.get(key)
                  return (
                    item && (
                      <SettingField
                        key={key}
                        item={item}
                        value={valueOf(key)}
                        error={errors.get(key)}
                        onChange={(v) => change(key, v)}
                      />
                    )
                  )
                })}
              </div>
            </section>
          ))}
        </fieldset>

        {(count > 0 || pending || saveError) && !restarting && (
          <div className={s.bar}>
            <div className={s.barText}>
              {saveError ? (
                <p className={l.error} role="alert">
                  {saveError}
                </p>
              ) : (
                <p role="status">
                  {count > 0 ? t('server.changed', { n: count }) : t('server.pending')}
                </p>
              )}
            </div>
            {count > 0 ? (
              <>
                <button
                  type="button"
                  className="btn btn-quiet"
                  disabled={busy}
                  onClick={() => {
                    save.reset()
                    setDraft({})
                  }}
                >
                  {t('server.revert')}
                </button>
                <button
                  type="submit"
                  className="btn btn-primary"
                  disabled={busy || errors.size > 0}
                >
                  {t('server.saveRestart')}
                </button>
              </>
            ) : (
              pending && (
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={busy}
                  onClick={() => setConfirming(true)}
                >
                  {t('server.restart')}
                </button>
              )
            )}
          </div>
        )}
      </form>

      <section className={p.section}>
        <h2 className={p.sectionTitle}>{t('server.onPc')}</h2>
        <p className={`${p.lede} ${s.prose}`}>{t('server.onPcText')}</p>
        <pre className={s.command}>
          <code>{`${command} config set MEDIA_DIR=${folder}\n${command} service restart`}</code>
        </pre>
        {configPath && (
          <p className={s.config}>
            {t('server.configPath')}: <code>{configPath}</code>
          </p>
        )}
      </section>

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('server.confirmTitle')}
        description={
          <>
            {t('server.confirmText')}
            {portMoves && (
              <strong className={s.move}>
                {nextUrl
                  ? t('server.confirmMove', { url: nextUrl })
                  : t('server.confirmPort', { port: nextPort })}
              </strong>
            )}
          </>
        }
        confirmLabel={t(count > 0 ? 'server.saveRestart' : 'server.restart')}
        cancelLabel={t('common.cancel')}
        danger={false}
        onConfirm={() => void apply()}
      />
    </>
  )
}

function SettingField({
  item,
  value,
  error,
  onChange,
}: {
  item: ServerSetting
  value: string
  error?: string
  onChange: (value: string) => void
}) {
  const t = useT()
  const id = useId()
  const name = t(`set.${item.key}`)
  const hintKey = HINTS[item.key]
  const hint = item.fixed ? t('set.fixed') : hintKey ? t(hintKey) : null
  const describedBy = [hint && `${id}-hint`, error && `${id}-error`].filter(Boolean).join(' ')
  const notes = (
    <>
      {hint && (
        <p id={`${id}-hint`} className={l.hint}>
          {hint}
        </p>
      )}
      {error && (
        <p id={`${id}-error`} className={l.error}>
          {error}
        </p>
      )}
    </>
  )

  if (item.kind === 'int' || item.kind === 'number') {
    return (
      <div className={l.field}>
        <label htmlFor={id} className={l.pickerLabel}>
          {name}
        </label>
        <input
          id={id}
          className={`${l.input} ${s.number}`}
          inputMode={item.kind === 'int' ? 'numeric' : 'decimal'}
          autoComplete="off"
          value={value}
          disabled={item.fixed}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy || undefined}
          onChange={(e) => onChange(e.target.value)}
        />
        {notes}
      </div>
    )
  }

  const multi = item.kind === 'multi'
  const picked = multi ? (value === 'off' ? [] : value.split(',')) : [value]
  const toggle = (option: string, on: boolean) => {
    if (!multi) return onChange(option)
    // 서버가 정한 순서대로 둬서 같은 선택이면 같은 값이 되게 합니다.
    const next = (item.options ?? [])
      .map((o) => o.value)
      .filter((v) => (v === option ? on : picked.includes(v)))
    onChange(next.length ? next.join(',') : 'off')
  }
  return (
    <fieldset
      className={s.options}
      disabled={item.fixed}
      aria-describedby={describedBy || undefined}
    >
      <legend className={l.pickerLabel}>{name}</legend>
      {(item.options ?? []).map((o) => {
        const checked = picked.includes(o.value)
        return (
          <label key={o.value} className={s.option}>
            <input
              type={multi ? 'checkbox' : 'radio'}
              name={id}
              checked={checked}
              // 이미 켜져 있으면 준비가 덜 됐어도 끌 수는 있어야 합니다.
              disabled={!!o.blocked && !(multi && checked)}
              onChange={(e) => toggle(o.value, e.target.checked)}
            />
            <span>
              {t(`set.${item.key}.${o.value || 'none'}` as MessageKey)}
              {o.blocked && <span className={s.blocked}>{t(`set.${o.blocked}`)}</span>}
            </span>
          </label>
        )
      })}
      {notes}
    </fieldset>
  )
}
