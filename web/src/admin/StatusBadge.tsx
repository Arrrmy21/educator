import type { PublishStatus } from '../api/admin'

export function StatusBadge({ status }: { status: PublishStatus }) {
  return <span className={`badge badge-${status}`}>{status === 'published' ? 'Published' : 'Draft'}</span>
}
