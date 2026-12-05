import { useEffect, useId, useRef, useState, type ChangeEvent } from 'react'
import { attachMedia, detachMedia, reorderMedia, type LessonMedia } from '../api/admin'
import { ApiError } from '../api/client'
import { checkUpload, isAbort, UPLOAD_ACCEPT, uploadMedia } from '../api/media'
import { VideoPlayer } from '../lessons/VideoPlayer'
import { ConfirmButton } from './ConfirmButton'
import { actionError } from './forms'

interface Props {
  courseId: string
  lessonId: string
  media: LessonMedia[]
  /** True while the lesson is reloading: the list shown may be out of date. */
  refreshing: boolean
  /** Reloads the lesson after a change. */
  onChanged(): void
  /** Inserts an image of this media item into the lesson text. */
  onInsert(mediaId: string): void
}

type Upload =
  | { state: 'sending'; name: string; fraction: number }
  | { state: 'attaching'; name: string; mediaId: string }
  | { state: 'unattached'; name: string; mediaId: string; message: string }

/** Uploads files to Media, attaches them to the lesson, and manages the attached list. */
export function LessonMediaPanel({ courseId, lessonId, media, refreshing, onChanged, onInsert }: Props) {
  const inputId = useId()
  const [upload, setUpload] = useState<Upload>()
  const [fileError, setFileError] = useState<string>()
  const [failure, setFailure] = useState<string>()
  const [busy, setBusy] = useState(false)
  // The list as it was when this panel last changed it; actions wait until it reloads.
  // Background reloads (polling) do not lock, so buttons keep focus every few seconds.
  const [changedList, setChangedList] = useState<LessonMedia[]>()
  // At most one video plays in the editor at a time.
  const [previewing, setPreviewing] = useState<string>()
  const controller = useRef<AbortController | null>(null)
  const input = useRef<HTMLInputElement>(null)

  // Leaving the page cancels a running upload.
  useEffect(() => () => controller.current?.abort(), [])

  // The file input is disabled while an upload runs; give focus back to it afterwards
  // unless the admin has moved on to something else.
  const pending = upload !== undefined
  const wasPending = useRef(false)
  useEffect(() => {
    const active = document.activeElement
    if (wasPending.current && !pending && (active === null || active === document.body)) input.current?.focus()
    wasPending.current = pending
  }, [pending])

  async function attach(name: string, mediaId: string) {
    setUpload({ state: 'attaching', name, mediaId })
    try {
      await attachMedia(lessonId, mediaId)
      setUpload(undefined)
      setChangedList(media)
      onChanged()
    } catch (err) {
      setUpload({ state: 'unattached', name, mediaId, message: actionError(err) })
    }
  }

  async function handleFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    // Clear the input so choosing the same file again fires another change.
    event.target.value = ''
    if (!file) return
    setFailure(undefined)
    const problem = checkUpload(file)
    setFileError(problem && `${file.name} ${problem}`)
    if (problem) return

    const abort = new AbortController()
    controller.current = abort
    setUpload({ state: 'sending', name: file.name, fraction: 0 })
    try {
      const item = await uploadMedia(file, {
        signal: abort.signal,
        onProgress: (fraction) => setUpload({ state: 'sending', name: file.name, fraction }),
      })
      await attach(file.name, item.id)
    } catch (err) {
      setUpload(undefined)
      if (isAbort(err)) return
      setFileError(
        err instanceof ApiError && err.code === 'validation_failed' && err.fields.file
          ? `${file.name} ${err.fields.file}`
          : `${file.name} could not be uploaded. ${actionError(err)}`,
      )
    } finally {
      if (controller.current === abort) controller.current = null
    }
  }

  async function run(change: () => Promise<unknown>) {
    setBusy(true)
    setFailure(undefined)
    try {
      await change()
    } catch (err) {
      setFailure(mediaError(err))
    } finally {
      setBusy(false)
      setChangedList(media)
      onChanged()
    }
  }

  function move(index: number, by: -1 | 1) {
    const ids = media.map((m) => m.id)
    ;[ids[index], ids[index + by]] = [ids[index + by], ids[index]]
    return run(() => reorderMedia(lessonId, ids))
  }

  // Actions work on the list as shown, so they wait until a change has reloaded it.
  const locked = busy || (refreshing && changedList === media)

  return (
    <section className="admin-form" aria-labelledby={`${inputId}-heading`}>
      <h2 id={`${inputId}-heading`}>Media</h2>
      <div className="field">
        <label htmlFor={inputId}>Upload a video or image</label>
        <input
          ref={input}
          id={inputId}
          type="file"
          accept={UPLOAD_ACCEPT}
          disabled={pending}
          aria-invalid={fileError ? true : undefined}
          aria-describedby={fileError ? `${inputId}-hint ${inputId}-error` : `${inputId}-hint`}
          onChange={(e) => void handleFile(e)}
        />
        <p id={`${inputId}-hint`} className="hint">
          MP4, JPEG or PNG, up to 2 GB. Videos are converted for streaming after the upload, which can take a few minutes.
        </p>
        {fileError && (
          <p id={`${inputId}-error`} role="alert" className="field-error">
            {fileError}
          </p>
        )}
      </div>
      {upload && (
        <UploadStatus
          upload={upload}
          onCancel={() => controller.current?.abort()}
          onRetry={(u) => void attach(u.name, u.mediaId)}
          onDismiss={() => setUpload(undefined)}
        />
      )}
      {failure && (
        <p role="alert" className="form-error">
          {failure}
        </p>
      )}
      {media.length === 0 ? (
        <p className="status">No media attached yet.</p>
      ) : (
        <ol className="admin-lessons" aria-label="Attached media">
          {media.map((m, i) => {
            const label = `${typeLabel(m)} ${i + 1}`
            return (
              <li key={m.id}>
                <span className="admin-lesson-title">
                  <strong>{label}</strong> · {statusLabel(m)}
                  <br />
                  <code className="hint">{m.id}</code>
                </span>
                <span className="actions">
                  {m.type === 'video' && (
                    <button
                      type="button"
                      className="secondary inline"
                      aria-label={`${previewing === m.id ? 'Hide preview of' : 'Preview'} ${label}`}
                      aria-expanded={previewing === m.id}
                      onClick={() => setPreviewing((p) => (p === m.id ? undefined : m.id))}
                    >
                      {previewing === m.id ? 'Hide preview' : 'Preview'}
                    </button>
                  )}
                  {m.type === 'image' && m.status === 'ready' && (
                    <button type="button" className="secondary inline" aria-label={`Insert ${label} into text`} onClick={() => onInsert(m.id)}>
                      Insert into text
                    </button>
                  )}
                  <button
                    type="button"
                    className="secondary inline"
                    aria-label={`Move ${label} up`}
                    disabled={locked || i === 0}
                    onClick={() => void move(i, -1)}
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    className="secondary inline"
                    aria-label={`Move ${label} down`}
                    disabled={locked || i === media.length - 1}
                    onClick={() => void move(i, 1)}
                  >
                    ↓
                  </button>
                  <ConfirmButton
                    label="Detach"
                    ariaLabel={`Detach ${label}`}
                    question={`Detach ${label}? The file itself is kept.`}
                    confirmLabel="Detach media"
                    disabled={locked}
                    onConfirm={() => void run(() => detachMedia(lessonId, m.id))}
                  />
                </span>
                {previewing === m.id && (
                  <div className="admin-preview">
                    <VideoPlayer courseId={courseId} media={m} label={`${label} preview`} />
                  </div>
                )}
              </li>
            )
          })}
        </ol>
      )}
    </section>
  )
}

interface UploadStatusProps {
  upload: Upload
  onCancel(): void
  onRetry(u: Upload & { state: 'unattached' }): void
  onDismiss(): void
}

function UploadStatus({ upload, onCancel, onRetry, onDismiss }: UploadStatusProps) {
  switch (upload.state) {
    case 'sending':
      return <Sending name={upload.name} fraction={upload.fraction} onCancel={onCancel} />
    case 'attaching':
      return <p role="status">Attaching {upload.name}…</p>
    case 'unattached':
      return (
        <div role="alert" className="upload">
          <p className="form-error">
            {upload.name} was uploaded but not attached to the lesson. {upload.message}
          </p>
          <span className="actions">
            <button type="button" className="secondary inline" onClick={() => onRetry(upload)}>
              Try attaching again
            </button>
            <button type="button" className="secondary inline" onClick={onDismiss}>
              Dismiss
            </button>
          </span>
        </div>
      )
  }
}

function Sending({ name, fraction, onCancel }: { name: string; fraction: number; onCancel(): void }) {
  const cancel = useRef<HTMLButtonElement>(null)
  // The file input that had focus is now disabled.
  useEffect(() => cancel.current?.focus(), [])
  return (
    <div className="upload">
      {/* Static text: a live region updated on every progress event would flood screen readers. */}
      <p role="status">Uploading {name}…</p>
      <progress max={1} value={fraction} aria-label={`Uploading ${name}`} />
      <span className="hint">{Math.round(fraction * 100)}%</span>
      <button ref={cancel} type="button" className="secondary inline" onClick={onCancel}>
        Cancel upload
      </button>
    </div>
  )
}

function typeLabel(m: LessonMedia): string {
  if (m.type === 'video') return 'Video'
  if (m.type === 'image') return 'Image'
  return 'Media'
}

function statusLabel(m: LessonMedia): string {
  switch (m.status) {
    case 'processing':
      return m.type === 'video' ? 'Processing… students see it once it is ready' : 'Processing…'
    case 'ready':
      return 'Ready'
    case 'failed':
      return 'Failed: the file could not be processed. Detach it and upload another.'
  }
}

function mediaError(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'media_list_mismatch':
        return 'The media list changed meanwhile; it has been reloaded. Try again.'
      case 'media_not_attached':
        return 'That item was already detached.'
    }
  }
  return actionError(err)
}
