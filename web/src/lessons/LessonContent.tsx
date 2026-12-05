import { isMediaSource, parseLesson } from './format'
import { MediaImage } from './MediaImage'

export function LessonContent({ content }: { content: string }) {
  const blocks = parseLesson(content)
  if (blocks.length === 0) return <p className="status">This lesson has no text yet.</p>
  // Images are keyed by source, not position: in the editor's live preview a block added
  // above an image would otherwise remount it, and a media image would be fetched again.
  const seen = new Map<string, number>()
  return (
    <div className="lesson-body">
      {blocks.map((b, i) => {
        switch (b.kind) {
          case 'heading':
            return b.level === 2 ? <h2 key={i}>{b.text}</h2> : <h3 key={i}>{b.text}</h3>
          case 'image': {
            const n = (seen.get(b.src) ?? 0) + 1
            seen.set(b.src, n)
            const key = `img:${n}:${b.src}`
            return isMediaSource(b.src) ? (
              <MediaImage key={key} src={b.src} alt={b.alt} />
            ) : (
              <img key={key} src={b.src} alt={b.alt} loading="lazy" />
            )
          }
          case 'paragraph':
            return <p key={i}>{b.text}</p>
        }
      })}
    </div>
  )
}
