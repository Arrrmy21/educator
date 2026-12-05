import { describe, expect, it } from 'vitest'
import { isMediaSource, isSafeImageSource, parseLesson } from './format'

describe('parseLesson', () => {
  it('splits blocks on blank lines', () => {
    const content = '# Intro\n\nFirst line\nsecond line\n\n![A diagram](/media/1/diagram.png)\n\n## Next\n\nEnd'
    expect(parseLesson(content)).toEqual([
      { kind: 'heading', level: 2, text: 'Intro' },
      { kind: 'paragraph', text: 'First line\nsecond line' },
      { kind: 'image', alt: 'A diagram', src: '/media/1/diagram.png' },
      { kind: 'heading', level: 3, text: 'Next' },
      { kind: 'paragraph', text: 'End' },
    ])
  })

  it('handles Windows line breaks and extra blank lines', () => {
    expect(parseLesson('a\r\n\r\n\r\n  \r\nb')).toEqual([
      { kind: 'paragraph', text: 'a' },
      { kind: 'paragraph', text: 'b' },
    ])
  })

  it.each([
    ['another origin', '![x](https://evil.example/x.png)'],
    ['protocol-relative', '![x](//evil.example/x.png)'],
    ['script URL', '![x](javascript:alert(1))'],
    ['image inside a paragraph', 'see ![x](/a.png) here'],
  ])('keeps %s as plain text', (_name, content) => {
    expect(parseLesson(content)).toEqual([{ kind: 'paragraph', text: content }])
  })

  it('does not treat a multi-line block starting with # as a heading', () => {
    expect(parseLesson('# not\nreally')).toEqual([{ kind: 'paragraph', text: '# not\nreally' }])
  })

  it('returns nothing for empty content', () => {
    expect(parseLesson('  \n\n ')).toEqual([])
  })
})

describe('isSafeImageSource', () => {
  it.each([
    ['/media/x.png', true],
    ['//host/x.png', false],
    ['/\\host/x.png', false],
    ['http://host/x.png', false],
    ['x.png', false],
  ])('%s → %s', (src, want) => {
    expect(isSafeImageSource(src)).toBe(want)
  })
})

describe('isMediaSource', () => {
  it.each([
    ['/api/v1/media/0193abcd-1234-7abc-9def-0123456789ab/thumbnail', true],
    ['/api/v1/media/0193ABCD-1234-7ABC-9DEF-0123456789AB/thumbnail', true],
    ['/api/v1/media/x', false],
    ['/api/v1/media/../users/me', false],
    ['/api/v1/media/0193abcd/../../users/me/thumbnail', false],
    ['/api/v1/media/0193abcd/thumbnail?x=1', false],
    ['/api/v1/media/0193abcd/thumbnail/extra', false],
    ['/api/v1/mediax/x', false],
    ['/api/v1/users/me', false],
    ['/media/x.png', false],
  ])('%s → %s', (src, want) => {
    expect(isMediaSource(src)).toBe(want)
  })
})
