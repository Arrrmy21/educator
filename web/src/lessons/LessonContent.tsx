import { isMediaSource, parseLesson } from './format'
import { MediaImage } from './MediaImage'

export function LessonContent({ content }: { content: string }) {
  const blocks = parseLesson(content)
  if (blocks.length === 0) return <p className="status">This lesson has no text yet.</p>
  return (
    <div className="lesson-body">
      {blocks.map((b, i) => {
        switch (b.kind) {
          case 'heading':
            return b.level === 2 ? <h2 key={i}>{b.text}</h2> : <h3 key={i}>{b.text}</h3>
          case 'image':
            return isMediaSource(b.src) ? (
              <MediaImage key={i} src={b.src} alt={b.alt} />
            ) : (
              <img key={i} src={b.src} alt={b.alt} loading="lazy" />
            )
          case 'paragraph':
            return <p key={i}>{b.text}</p>
        }
      })}
    </div>
  )
}
