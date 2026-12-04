import { describe, expect, it } from 'vitest'
import { validateLogin, validateRegistration } from './validation'

describe('validateRegistration', () => {
  it.each([
    ['valid', 'a@example.com', 'long enough', {}],
    ['email surrounded by spaces', '  a@example.com ', 'long enough', {}],
    ['empty fields', '', '', { email: 'is required', password: 'is required' }],
    ['email without @', 'not-an-email', 'long enough', { email: 'must be a valid email address' }],
    ['email with spaces inside', 'a b@example.com', 'long enough', { email: 'must be a valid email address' }],
    ['email over 254 bytes', `${'a'.repeat(250)}@b.cd`, 'long enough', { email: 'must be at most 254 bytes' }],
    ['password too short', 'a@example.com', 'short', { password: 'must be at least 8 characters' }],
    // 8 characters but 32 bytes: length counts characters, the upper limit counts bytes.
    ['multibyte password at minimum length', 'a@example.com', '😀'.repeat(8), {}],
    ['password over 72 bytes', 'a@example.com', 'é'.repeat(37), { password: 'must be at most 72 bytes' }],
  ])('%s', (_name, email, password, want) => {
    expect(validateRegistration(email, password)).toEqual(want)
  })
})

describe('validateLogin', () => {
  it('only requires both fields', () => {
    expect(validateLogin('', '')).toEqual({ email: 'is required', password: 'is required' })
    expect(validateLogin('x', 'y')).toEqual({})
  })
})
