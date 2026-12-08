import { act, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'
import { ONLINE_POLL_MS, OnlineCount } from './OnlineCount'
import { apiError, json, mockFetch } from './test/fetch'

const STATS = 'GET /api/v1/stats/online'

afterEach(() => vi.useRealTimers())

function setVisibility(state: DocumentVisibilityState) {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state)
}

describe('OnlineCount', () => {
  it.each([
    [0, '0 students online'],
    [1, '1 student online'],
    [5, '5 students online'],
  ])('shows %i as "%s"', async (n, text) => {
    mockFetch({ [STATS]: () => json(200, { students_online: n }) })
    render(<OnlineCount />)
    expect(await screen.findByRole('status')).toHaveTextContent(text)
  })

  it('stays hidden when the counter is unavailable', async () => {
    const f = mockFetch({ [STATS]: () => apiError(503, 'unavailable') })
    render(<OnlineCount />)
    await vi.waitFor(() => expect(f.calls(STATS)).toHaveLength(1))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('refreshes every minute while the tab is visible, not while hidden', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let n = 2
    const f = mockFetch({ [STATS]: () => json(200, { students_online: n }) })
    render(<OnlineCount />)
    expect(await screen.findByRole('status')).toHaveTextContent('2 students online')

    n = 3
    await act(() => vi.advanceTimersByTimeAsync(ONLINE_POLL_MS))
    expect(screen.getByRole('status')).toHaveTextContent('3 students online')

    setVisibility('hidden')
    await act(() => vi.advanceTimersByTimeAsync(3 * ONLINE_POLL_MS))
    expect(f.calls(STATS)).toHaveLength(2)

    n = 4
    setVisibility('visible')
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(f.calls(STATS)).toHaveLength(3)
    expect(await screen.findByText('4 students online')).toBeInTheDocument()
  })

  it('is shown to visitors who are not logged in', async () => {
    mockFetch({
      'POST /api/v1/auth/refresh': () => apiError(401, 'invalid_refresh_token'),
      [STATS]: () => json(200, { students_online: 7 }),
    })
    render(
      <MemoryRouter initialEntries={['/login']}>
        <App />
      </MemoryRouter>,
    )
    expect(await screen.findByRole('status')).toHaveTextContent('7 students online')
  })
})
