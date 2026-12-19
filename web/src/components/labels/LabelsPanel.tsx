import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import {
  api,
  type Media,
  type PersonRef,
  type Tag,
  type TagInput,
  type TagKind,
  type TagRef,
} from '../../api'
import { useT } from '../../i18n'
import {
  CATEGORY_SLUGS,
  categoryLabel,
  instagramUrl,
  kindLabel,
  TAG_KINDS,
  tagLabel,
  xUrl,
} from '../../lib/labels'
import { filterHref } from '../../lib/libraryFilter'
import { toaster } from '../ui/toaster'
import { TokenPicker, type Token } from './TokenPicker'
import s from './Labels.module.css'

function autoTitle(t: ReturnType<typeof useT>, tag: TagRef) {
  if (tag.source !== 'auto') return undefined
  return t('labels.autoHint', { pct: Math.round((tag.confidence ?? 0) * 100) })
}

/** 사진 상세의 모델·캡션·태그. 누르면 그 모델·태그의 사진을 모아 봅니다. */
export function LabelsPanel({ media }: { media: Media }) {
  const t = useT()
  const [editing, setEditing] = useState(false)
  const people = media.people ?? []
  const tags = media.tags ?? []
  const caption = media.caption ?? ''
  const empty = !caption && people.length === 0 && tags.length === 0

  if (editing) {
    return <LabelsEditor media={media} onDone={() => setEditing(false)} />
  }

  return (
    <section className={s.panel} aria-labelledby="labels-title">
      <div className={s.head}>
        <h2 id="labels-title" className={s.title}>
          {t('labels.title')}
        </h2>
        <button type="button" className="btn btn-small" onClick={() => setEditing(true)}>
          {t('labels.edit')}
        </button>
      </div>
      {empty && <p className={s.muted}>{t('labels.empty')}</p>}
      {caption && <p className={s.caption}>{caption}</p>}
      {people.length > 0 && (
        <div className={s.group}>
          <h3 className={s.groupTitle}>{t('labels.people')}</h3>
          <ul className={s.chips}>
            {people.map((p) => (
              <PersonChip key={p.id} person={p} />
            ))}
          </ul>
        </div>
      )}
      {TAG_KINDS.map((kind) => {
        const ofKind = tags.filter((tag) => tag.kind === kind)
        if (ofKind.length === 0) return null
        return (
          <div key={kind} className={s.group}>
            <h3 className={s.groupTitle}>{kindLabel(kind)}</h3>
            <ul className={s.chips}>
              {ofKind.map((tag) => (
                <li key={tag.id}>
                  <Link
                    to={filterHref({ tag: tag.id })}
                    className={`${s.chip} ${s.chipLink}`}
                    data-auto={tag.source === 'auto' ? '' : undefined}
                    title={autoTitle(t, tag) ?? t('labels.showPhotos', { name: tagLabel(tag) })}
                  >
                    {tagLabel(tag)}
                    {tag.source === 'auto' && (
                      <span className={s.autoBadge}>{t('labels.auto')}</span>
                    )}
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        )
      })}
    </section>
  )
}

function PersonChip({ person }: { person: PersonRef }) {
  const t = useT()
  return (
    <li className={s.person}>
      <Link
        to={filterHref({ person: person.id })}
        className={`${s.chip} ${s.chipLink}`}
        title={t('labels.showPhotos', { name: person.name })}
      >
        {person.name}
      </Link>
      <SocialLinks person={person} />
    </li>
  )
}

/** 인스타그램·X 링크 (새 창) */
export function SocialLinks({ person }: { person: PersonRef }) {
  const t = useT()
  return (
    <>
      {person.instagram && (
        <a
          className={s.social}
          href={instagramUrl(person.instagram)}
          target="_blank"
          rel="noopener noreferrer"
          aria-label={t('people.openInstagram', { name: person.name })}
        >
          IG @{person.instagram}
        </a>
      )}
      {person.x && (
        <a
          className={s.social}
          href={xUrl(person.x)}
          target="_blank"
          rel="noopener noreferrer"
          aria-label={t('people.openX', { name: person.name })}
        >
          X @{person.x}
        </a>
      )}
    </>
  )
}

/** 이름이 같은 자동 분류 태그가 아직 없으면 이 id 로 후보를 보여주고, 고를 때 만듭니다. */
const NEW_CATEGORY = 'new-category:'

function LabelsEditor({ media, onDone }: { media: Media; onDone: () => void }) {
  const t = useT()
  const queryClient = useQueryClient()
  const [caption, setCaption] = useState(media.caption ?? '')
  const [people, setPeople] = useState<PersonRef[]>(media.people ?? [])
  const [tags, setTags] = useState<TagRef[]>(media.tags ?? [])

  const peopleQuery = useQuery({
    queryKey: ['people', 'name'],
    queryFn: ({ signal }) => api.people('name', signal),
  })
  const tagsQuery = useQuery({
    queryKey: ['tags'],
    queryFn: ({ signal }) => api.tags(undefined, signal),
  })
  const allTags = tagsQuery.data ?? []
  const byId = new Map(allTags.map((tag) => [tag.id, tag]))

  const toRef = (tag: Tag): TagRef => {
    const parent = tag.parentId ? byId.get(tag.parentId) : undefined
    return {
      id: tag.id,
      kind: tag.kind,
      name: tag.name,
      ...(parent && { parentId: parent.id, parentName: parent.name }),
      source: 'manual',
    }
  }
  const addTag = (tag: TagRef) =>
    setTags((cur) => (cur.some((x) => x.id === tag.id) ? cur : [...cur, tag]))

  const createPerson = useMutation({
    mutationFn: (name: string) => api.createPerson({ name, instagram: '', x: '', note: '' }),
    onSuccess: (p) => {
      setPeople((cur) => [...cur, p])
      void queryClient.invalidateQueries({ queryKey: ['people'] })
    },
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
  })
  const createTag = useMutation({
    mutationFn: (input: TagInput) => api.createTag(input),
    onSuccess: (tag) => {
      queryClient.setQueryData<Tag[]>(['tags'], (cur) =>
        cur && !cur.some((x) => x.id === tag.id) ? [...cur, tag] : cur,
      )
      const parent = tag.parentId ? byId.get(tag.parentId) : undefined
      addTag({
        id: tag.id,
        kind: tag.kind,
        name: tag.name,
        ...(parent && { parentId: parent.id, parentName: parent.name }),
        source: 'manual',
      })
      void queryClient.invalidateQueries({ queryKey: ['tags'] })
    },
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
  })

  const save = useMutation({
    mutationFn: () =>
      api.setLabels(media.id, {
        caption,
        people: people.map((p) => p.id),
        tags: tags.map((tag) => tag.id),
      }),
    onSuccess: async (saved) => {
      queryClient.setQueryData(['media', 'item', media.id], saved)
      toaster.create({ type: 'success', title: t('labels.saved') })
      onDone()
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['media', 'list'] }),
        queryClient.invalidateQueries({ queryKey: ['people'] }),
        queryClient.invalidateQueries({ queryKey: ['tags'] }),
      ])
    },
  })

  // 캐릭터를 새로 만들 때 쓸 작품: 이 사진에 고른 첫 작품
  const work = tags.find((tag) => tag.kind === 'work')

  const tagTokens = (kind: TagKind): Token[] =>
    tags
      .filter((tag) => tag.kind === kind)
      .map((tag) => ({
        id: tag.id,
        label: tagLabel(tag),
        auto: tag.source === 'auto',
        title: autoTitle(t, tag),
      }))

  const tagOptions = (kind: TagKind) => {
    if (kind === 'category') {
      return CATEGORY_SLUGS.map((slug) => {
        const existing = allTags.find((tag) => tag.kind === 'category' && tag.name === slug)
        return { id: existing?.id ?? NEW_CATEGORY + slug, label: categoryLabel(slug) }
      })
    }
    return allTags
      .filter((tag) => tag.kind === kind)
      .map((tag) => ({
        id: tag.id,
        label: tag.name,
        hint: tag.parentId ? byId.get(tag.parentId)?.name : undefined,
      }))
  }

  const busy = save.isPending || createTag.isPending || createPerson.isPending

  return (
    <form
      className={s.panel}
      aria-labelledby="labels-edit-title"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <h2 id="labels-edit-title" className={s.title}>
        {t('labels.editTitle')}
      </h2>
      <label className={s.field}>
        <span className={s.pickerLabel}>{t('labels.caption')}</span>
        <textarea
          className={`${s.input} ${s.textarea}`}
          value={caption}
          maxLength={2000}
          rows={2}
          placeholder={t('labels.captionHint')}
          onChange={(e) => setCaption(e.target.value)}
        />
      </label>
      <TokenPicker
        label={t('labels.people')}
        selected={people.map((p) => ({ id: p.id, label: p.name }))}
        options={(peopleQuery.data ?? []).map((p) => ({
          id: p.id,
          label: p.name,
          hint: p.instagram ? `@${p.instagram}` : p.x ? `@${p.x}` : undefined,
        }))}
        onAdd={(id) => {
          const p = peopleQuery.data?.find((x) => x.id === id)
          if (p) setPeople((cur) => [...cur, p])
        }}
        onRemove={(id) => setPeople((cur) => cur.filter((p) => p.id !== id))}
        onCreate={(name) => createPerson.mutate(name)}
      />
      {TAG_KINDS.map((kind) => (
        <TokenPicker
          key={kind}
          label={kindLabel(kind)}
          selected={tagTokens(kind)}
          options={tagOptions(kind)}
          onAdd={(id) => {
            if (id.startsWith(NEW_CATEGORY)) {
              createTag.mutate({ kind, name: id.slice(NEW_CATEGORY.length) })
              return
            }
            const tag = byId.get(id)
            if (tag) addTag(toRef(tag))
          }}
          onRemove={(id) => setTags((cur) => cur.filter((tag) => tag.id !== id))}
          onCreate={
            kind === 'category'
              ? undefined
              : (name) =>
                  createTag.mutate({
                    kind,
                    name,
                    ...(kind === 'character' && work && { parentId: work.id }),
                  })
          }
          createLabel={
            kind === 'character' && work
              ? (name) => t('labels.createIn', { name, work: work.name })
              : undefined
          }
          note={kind === 'character' && !work ? t('labels.characterHint') : undefined}
        />
      ))}
      {save.isError && (
        <p className={s.error} role="alert">
          {t('labels.saveFailed')}
        </p>
      )}
      <div className={s.footer}>
        <button type="button" className="btn btn-quiet" onClick={onDone} disabled={save.isPending}>
          {t('common.cancel')}
        </button>
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {save.isPending ? t('labels.saving') : t('labels.save')}
        </button>
      </div>
    </form>
  )
}
