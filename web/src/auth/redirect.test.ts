import { expect, it } from 'vitest'
import { redirectTarget } from './redirect'

it.each([
  [undefined, '/'],
  ['/courses/1?tab=lessons', '/courses/1?tab=lessons'],
  ['//evil.example', '/'],
  ['https://evil.example/', '/'],
  ['javascript:alert(1)', '/'],
])('redirectTarget(%s) = %s', (from, want) => {
  expect(redirectTarget({ from })).toBe(want)
})
