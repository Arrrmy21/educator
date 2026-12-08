import { apiRequest } from './client'

export interface OnlineStats {
  /** Students with an authenticated request in the last 5 minutes. */
  students_online: number
}

/** Public: works without a session. */
export function getOnlineStats(signal?: AbortSignal): Promise<OnlineStats> {
  return apiRequest<OnlineStats>('/stats/online', { signal })
}
