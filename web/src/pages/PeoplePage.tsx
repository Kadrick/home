import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, ApiError, type PeopleSort, type Person, type PersonInput } from '../api'
import { PlusIcon } from '../components/Icon'
import { SocialLinks } from '../components/labels/LabelsPanel'
import { PageToolbar } from '../components/PageToolbar'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { Segmented } from '../components/ui/Segmented'
import { toaster } from '../components/ui/toaster'
import { useT } from '../i18n'
import { formatDate } from '../lib/format'
import { filterHref } from '../lib/libraryFilter'
import { useStoredState } from '../lib/useStoredState'
import l from '../components/labels/Labels.module.css'
import p from './Page.module.css'
import s from './PeoplePage.module.css'

const SORTS = ['name', 'count', 'recent'] as const

const EMPTY: PersonInput = { name: '', instagram: '', x: '', note: '' }

/** 촬영한 모델 목록. 이름순·사진 많은 순·최근 촬영순으로 보고, SNS 를 등록·수정합니다. */
export function PeoplePage() {
  const t = useT()
  const [sort, setSort] = useStoredState<PeopleSort>('people-sort', 'name', SORTS)
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<Person | null>(null)
  const queryClient = useQueryClient()

  const query = useQuery({
    queryKey: ['people', sort],
    queryFn: ({ signal }) => api.people(sort, signal),
  })

  const refresh = () => queryClient.invalidateQueries({ queryKey: ['people'] })

  const remove = useMutation({
    mutationFn: (id: string) => api.deletePerson(id),
    onSuccess: async () => {
      setDeleting(null)
      toaster.create({ type: 'success', title: t('people.deleted') })
      await Promise.all([refresh(), queryClient.invalidateQueries({ queryKey: ['media'] })])
    },
  })

  let content
  if (query.isPending) {
    content = <p className={p.lede}>{t('common.loading')}</p>
  } else if (query.isError) {
    content = (
      <div className={p.notice} role="alert">
        <p>{t('people.loadFailed')}</p>
        <button type="button" className="btn" onClick={() => void query.refetch()}>
          {t('common.retry')}
        </button>
      </div>
    )
  } else if (query.data.length === 0 && !adding) {
    content = (
      <div className={p.notice}>
        <p>{t('people.empty')}</p>
        <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
          <PlusIcon />
          {t('people.add')}
        </button>
      </div>
    )
  } else {
    content = (
      <ul className={s.list}>
        {query.data.map((person) =>
          editing === person.id ? (
            <li key={person.id} className={s.card}>
              <PersonForm
                title={t('people.editTitle', { name: person.name })}
                initial={person}
                onCancel={() => setEditing(null)}
                onSave={(input) => api.updatePerson(person.id, input)}
                onSaved={async () => {
                  setEditing(null)
                  toaster.create({ type: 'success', title: t('people.updated') })
                  await Promise.all([
                    refresh(),
                    queryClient.invalidateQueries({ queryKey: ['media'] }),
                  ])
                }}
              />
            </li>
          ) : (
            <li key={person.id} className={s.card}>
              <div className={s.cardHead}>
                <h2 className={s.name}>{person.name}</h2>
                <span className={s.count}>{t('people.photos', { n: person.mediaCount })}</span>
              </div>
              {(person.instagram || person.x) && (
                <div className={s.socials}>
                  <SocialLinks person={person} />
                </div>
              )}
              {person.note && <p className={s.note}>{person.note}</p>}
              {person.lastAt && (
                <p className={s.meta}>{t('people.lastAt', { date: formatDate(person.lastAt) })}</p>
              )}
              <div className={s.actions}>
                <Link to={filterHref({ person: person.id })} className="btn btn-small">
                  {t('people.viewPhotos')}
                </Link>
                <button
                  type="button"
                  className="btn btn-small"
                  onClick={() => setEditing(person.id)}
                >
                  {t('people.edit')}
                </button>
                <button
                  type="button"
                  className="btn btn-small btn-quiet"
                  onClick={() => {
                    remove.reset()
                    setDeleting(person)
                  }}
                >
                  {t('common.delete')}
                </button>
              </div>
            </li>
          ),
        )}
      </ul>
    )
  }

  return (
    <div className={p.page}>
      <title>{`${t('people.title')} - home`}</title>
      <PageToolbar
        start={
          <div>
            <h1 className={p.title}>{t('people.title')}</h1>
            <p className={p.subtitle}>{t('people.lede')}</p>
          </div>
        }
        end={
          <>
            <Segmented
              label={t('people.sort')}
              value={sort}
              onChange={setSort}
              size="sm"
              options={[
                { value: 'name', label: t('people.sortName') },
                { value: 'count', label: t('people.sortCount') },
                { value: 'recent', label: t('people.sortRecent') },
              ]}
            />
            {!adding && (
              <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
                <PlusIcon />
                {t('people.add')}
              </button>
            )}
          </>
        }
      />
      {adding && (
        <div className={`${s.card} ${s.addCard}`}>
          <PersonForm
            title={t('people.add')}
            initial={EMPTY}
            onCancel={() => setAdding(false)}
            onSave={(input) => api.createPerson(input)}
            onSaved={async () => {
              setAdding(false)
              toaster.create({ type: 'success', title: t('people.added') })
              await refresh()
            }}
          />
        </div>
      )}
      {content}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(open) => !remove.isPending && !open && setDeleting(null)}
        title={t('people.confirmTitle', { name: deleting?.name ?? '' })}
        description={t('people.confirmText')}
        confirmLabel={t('common.delete')}
        cancelLabel={t('common.cancel')}
        busy={remove.isPending}
        error={remove.isError ? t('people.saveFailed') : null}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
      />
    </div>
  )
}

function PersonForm({
  title,
  initial,
  onCancel,
  onSave,
  onSaved,
}: {
  title: string
  initial: PersonInput
  onCancel: () => void
  onSave: (input: PersonInput) => Promise<Person>
  onSaved: () => Promise<unknown>
}) {
  const t = useT()
  const [form, setForm] = useState<PersonInput>({
    name: initial.name,
    instagram: initial.instagram,
    x: initial.x,
    note: initial.note,
  })
  const save = useMutation({ mutationFn: onSave, onSuccess: onSaved })
  const field = (key: keyof PersonInput) => ({
    value: form[key],
    onChange: (e: { target: { value: string } }) =>
      setForm((f) => ({ ...f, [key]: e.target.value })),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(form)
  }
  const error =
    save.error instanceof ApiError
      ? save.error.message
      : save.isError
        ? t('people.saveFailed')
        : null

  return (
    <form className={s.form} onSubmit={submit} aria-label={title}>
      <h2 className={s.formTitle}>{title}</h2>
      <div className={s.fields}>
        <label className={l.field}>
          <span className={l.pickerLabel}>{t('people.name')}</span>
          <input className={l.input} required maxLength={100} autoFocus {...field('name')} />
        </label>
        <label className={l.field}>
          <span className={l.pickerLabel}>{t('people.instagram')}</span>
          <input className={l.input} placeholder={t('people.handleHint')} {...field('instagram')} />
        </label>
        <label className={l.field}>
          <span className={l.pickerLabel}>{t('people.x')}</span>
          <input className={l.input} placeholder={t('people.handleHint')} {...field('x')} />
        </label>
      </div>
      <label className={l.field}>
        <span className={l.pickerLabel}>{t('people.note')}</span>
        <input className={l.input} maxLength={1000} {...field('note')} />
      </label>
      {error && (
        <p className={l.error} role="alert">
          {error}
        </p>
      )}
      <div className={l.footer}>
        <button
          type="button"
          className="btn btn-quiet"
          onClick={onCancel}
          disabled={save.isPending}
        >
          {t('common.cancel')}
        </button>
        <button type="submit" className="btn btn-primary" disabled={save.isPending}>
          {t('people.save')}
        </button>
      </div>
    </form>
  )
}
