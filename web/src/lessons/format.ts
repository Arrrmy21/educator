// Lesson content is plain text with a small Markdown-like subset (docs/architecture.md,
// "Lesson content"). Blocks are separated by blank lines:
//   # Heading / ## Subheading
//   ![alt text](/path/to/image.png)   an image on a line of its own
//   anything else                      a paragraph; single line breaks are kept
// Everything is rendered as text, never as HTML. Images must be same-origin paths: the
// gateway's CSP blocks other origins anyway, and this keeps lessons from leaking
// readers' requests to third parties.

import { API_BASE } from '../api/client'

export type Block =
  | { kind: 'heading'; level: 2 | 3; text: string }
  | { kind: 'image'; alt: string; src: string }
  | { kind: 'paragraph'; text: string }

const IMAGE = /^!\[([^\]]*)\]\(([^)\s]+)\)$/

/** Whether src is a same-origin absolute path (not "//host" or a scheme). */
export function isSafeImageSource(src: string): boolean {
  return src.startsWith('/') && !src.startsWith('//') && !src.includes('\\')
}

const MEDIA_IMAGE = new RegExp(`^${API_BASE}/media/[0-9a-fA-F-]+/thumbnail$`)

/**
 * Whether src is a Media Service image, which needs the access token (ADR-0006). Only
 * the exact form the editor inserts qualifies, so a crafted path such as
 * "/api/v1/media/../users/me" never receives the token.
 */
export function isMediaSource(src: string): boolean {
  return MEDIA_IMAGE.test(src)
}

export function parseLesson(content: string): Block[] {
  const blocks: Block[] = []
  for (const raw of content.replace(/\r\n?/g, '\n').split(/\n\s*\n/)) {
    const block = raw.trim()
    if (!block) continue
    const heading = /^(#{1,2})\s+(.+)$/.exec(block)
    if (heading && !block.includes('\n')) {
      blocks.push({ kind: 'heading', level: heading[1].length === 1 ? 2 : 3, text: heading[2].trim() })
      continue
    }
    const image = IMAGE.exec(block)
    if (image && isSafeImageSource(image[2])) {
      blocks.push({ kind: 'image', alt: image[1], src: image[2] })
      continue
    }
    blocks.push({ kind: 'paragraph', text: block })
  }
  return blocks
}
