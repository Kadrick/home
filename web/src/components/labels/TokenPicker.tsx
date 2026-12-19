import { useId, useState, type KeyboardEvent } from 'react'
import { useT } from '../../i18n'
import s from './Labels.module.css'

export interface Token {
  id: string
  label: string
  /** 자동 태깅이 붙인 것 */
  auto?: boolean
  /** 말풍선 설명 */
  title?: string
}

export interface PickerOption {
  id: string
  label: string
  /** 이름 옆에 흐리게 붙는 설명 (예: 캐릭터의 작품) */
  hint?: string
}

const MAX_SUGGESTIONS = 8

function normalize(v: string) {
  return v.trim().toLocaleLowerCase()
}

/**
 * 고른 항목을 칩으로 보여주고, 입력해서 찾거나 새로 만들어 더하는 칸.
 * Enter 는 첫 번째 후보를 고르고, 후보가 없으면 새로 만듭니다.
 */
export function TokenPicker({
  label,
  selected,
  options,
  onAdd,
  onRemove,
  onCreate,
  createLabel,
  note,
}: {
  label: string
  selected: Token[]
  options: PickerOption[]
  onAdd: (id: string) => void
  onRemove: (id: string) => void
  /** 없으면 새로 만들 수 없습니다 */
  onCreate?: (name: string) => void
  createLabel?: (name: string) => string
  note?: string
}) {
  const t = useT()
  const id = useId()
  const [text, setText] = useState('')
  const [open, setOpen] = useState(false)

  const q = normalize(text)
  const taken = new Set(selected.map((tok) => tok.id))
  const candidates = options
    .filter((o) => !taken.has(o.id))
    .filter((o) => !q || normalize(o.label).includes(q) || normalize(o.hint ?? '').includes(q))
    .slice(0, MAX_SUGGESTIONS)
  const exact = options.some((o) => normalize(o.label) === q)
  const canCreate = !!onCreate && q !== '' && !exact

  const pick = (optionId: string) => {
    onAdd(optionId)
    setText('')
  }
  const create = () => {
    if (!canCreate) return
    onCreate!(text.trim())
    setText('')
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      const same = candidates.find((o) => normalize(o.label) === q)
      if (same) pick(same.id)
      else if (canCreate) create()
      else if (q && candidates[0]) pick(candidates[0].id)
    } else if (e.key === 'Escape') {
      setOpen(false)
    } else if (e.key === 'Backspace' && text === '' && selected.length > 0) {
      onRemove(selected[selected.length - 1].id)
    }
  }

  const showList = open && (candidates.length > 0 || canCreate || q !== '')

  return (
    <div className={s.picker} role="group" aria-labelledby={`${id}-label`}>
      <span id={`${id}-label`} className={s.pickerLabel}>
        {label}
      </span>
      {selected.length > 0 && (
        <ul className={s.chips}>
          {selected.map((tok) => (
            <li
              key={tok.id}
              className={s.chip}
              data-auto={tok.auto ? '' : undefined}
              title={tok.title}
            >
              <span>{tok.label}</span>
              {tok.auto && <span className={s.autoBadge}>{t('labels.auto')}</span>}
              <button
                type="button"
                className={s.chipRemove}
                aria-label={t('labels.remove', { name: tok.label })}
                onClick={() => onRemove(tok.id)}
              >
                <svg width="12" height="12" viewBox="0 0 24 24" aria-hidden="true">
                  <path
                    d="M6 6l12 12M18 6L6 18"
                    stroke="currentColor"
                    strokeWidth="2.4"
                    strokeLinecap="round"
                  />
                </svg>
              </button>
            </li>
          ))}
        </ul>
      )}
      <input
        className={s.input}
        value={text}
        placeholder={t('labels.placeholder')}
        aria-label={t('labels.search', { kind: label })}
        aria-controls={showList ? `${id}-list` : undefined}
        aria-expanded={showList}
        autoComplete="off"
        onChange={(e) => {
          setText(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onBlur={(e) => {
          // 후보 버튼으로 초점이 옮겨 가면 목록을 닫지 않습니다.
          if (!e.currentTarget.parentElement?.contains(e.relatedTarget)) setOpen(false)
        }}
        onKeyDown={onKeyDown}
      />
      {showList && (
        // 마우스로 누를 때 입력칸 blur 가 먼저 와서 목록이 닫히지 않게 합니다.
        <ul id={`${id}-list`} className={s.suggestions} onMouseDown={(e) => e.preventDefault()}>
          {candidates.map((o) => (
            <li key={o.id}>
              <button type="button" className={s.suggestion} onClick={() => pick(o.id)}>
                {o.label}
                {o.hint && <span className={s.hint}>{o.hint}</span>}
              </button>
            </li>
          ))}
          {canCreate && (
            <li>
              <button type="button" className={`${s.suggestion} ${s.create}`} onClick={create}>
                {createLabel ? createLabel(text.trim()) : t('labels.create', { name: text.trim() })}
              </button>
            </li>
          )}
          {!canCreate && candidates.length === 0 && (
            <li className={s.noMatch}>{t('labels.noMatch')}</li>
          )}
        </ul>
      )}
      {note && <p className={s.note}>{note}</p>}
    </div>
  )
}
