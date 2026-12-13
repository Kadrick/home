import { motion } from 'motion/react'
import type { ComponentType } from 'react'
import { LANG_NAME, LANGS, setLang, useLang, useT, type Lang } from '../i18n'
import {
  nextThemePref,
  setThemePref,
  THEME_PREFS,
  useTheme,
  type ThemePref,
} from '../settings/theme'
import { GlobeIcon, MonitorIcon, MoonIcon, SunIcon } from './Icon'
import s from './SettingsControls.module.css'

const THEME_ICON: Record<ThemePref, ComponentType<{ size?: number }>> = {
  system: MonitorIcon,
  light: SunIcon,
  dark: MoonIcon,
}

const LANG_SHORT: Record<Lang, string> = { ko: '한', en: 'EN' }

/**
 * 테마와 언어 설정.
 * full: 펼친 사이드바에서 두 줄짜리 고르기 버튼 / compact: 접힌 사이드바·휴대폰 머리·공개 갤러리에서 눌러서 돌리는 버튼
 */
export function SettingsControls({
  variant,
  idPrefix = 'settings',
}: {
  variant: 'full' | 'compact'
  idPrefix?: string
}) {
  const t = useT()
  const lang = useLang()
  const { pref } = useTheme()

  if (variant === 'compact') {
    const ThemeIcon = THEME_ICON[pref]
    const nextLang = LANGS[(LANGS.indexOf(lang) + 1) % LANGS.length]
    return (
      <div className={s.compact}>
        <button
          type="button"
          className={s.iconButton}
          aria-label={t('theme.cycle', { name: t(`theme.${pref}`) })}
          title={t('theme.cycle', { name: t(`theme.${pref}`) })}
          onClick={() => setThemePref(nextThemePref(pref))}
        >
          <ThemeIcon size={18} />
        </button>
        <button
          type="button"
          className={s.iconButton}
          aria-label={t('lang.cycle', { name: LANG_NAME[lang] })}
          title={t('lang.cycle', { name: LANG_NAME[lang] })}
          onClick={() => setLang(nextLang)}
        >
          <span className={s.langShort} aria-hidden="true">
            {LANG_SHORT[lang]}
          </span>
        </button>
      </div>
    )
  }

  return (
    <div className={s.full}>
      <div className={s.row}>
        <span className={s.label} id={`${idPrefix}-theme`}>
          {t('settings.theme')}
        </span>
        <Segmented
          name={`${idPrefix}-theme`}
          value={pref}
          options={THEME_PREFS.map((p) => {
            const Icon = THEME_ICON[p]
            return { value: p, label: t(`theme.${p}`), content: <Icon size={16} /> }
          })}
          onChange={setThemePref}
        />
      </div>
      <div className={s.row}>
        <span className={s.label} id={`${idPrefix}-lang`}>
          <GlobeIcon size={14} />
          {t('settings.language')}
        </span>
        <Segmented
          name={`${idPrefix}-lang`}
          value={lang}
          options={LANGS.map((l) => ({ value: l, label: LANG_NAME[l], content: LANG_SHORT[l] }))}
          onChange={setLang}
        />
      </div>
    </div>
  )
}

interface Option<T> {
  value: T
  label: string
  content: React.ReactNode
}

/** 라디오 묶음처럼 동작하는 작은 고르기 버튼. 고른 칸 뒤의 면이 미끄러지듯 따라갑니다. */
function Segmented<T extends string>({
  name,
  value,
  options,
  onChange,
}: {
  name: string
  value: T
  options: Option<T>[]
  onChange: (v: T) => void
}) {
  return (
    <div className={s.segmented} role="radiogroup" aria-labelledby={name}>
      {options.map((o) => {
        const checked = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            role="radio"
            aria-checked={checked}
            aria-label={o.label}
            title={o.label}
            className={s.segment}
            onClick={() => onChange(o.value)}
          >
            {checked && (
              <motion.span
                layoutId={`${name}-pill`}
                className={s.pill}
                transition={{ type: 'spring', stiffness: 500, damping: 38 }}
              />
            )}
            <span className={s.segmentContent}>{o.content}</span>
          </button>
        )
      })}
    </div>
  )
}
