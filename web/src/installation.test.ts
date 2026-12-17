import { describe, expect, it } from 'vitest'
import { estAppareilApple } from './installation'

describe('estAppareilApple', () => {
  it('reconnaît iPhone et iPad', () => {
    expect(estAppareilApple('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)', 5)).toBe(true)
    expect(estAppareilApple('Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)', 5)).toBe(true)
  })
  it("reconnaît l'iPad qui se présente comme un Mac", () => {
    expect(estAppareilApple('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 5)).toBe(true)
  })
  it('écarte un vrai Mac et les autres systèmes', () => {
    expect(estAppareilApple('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 0)).toBe(false)
    expect(estAppareilApple('Mozilla/5.0 (X11; Linux x86_64)', 0)).toBe(false)
    expect(estAppareilApple('Mozilla/5.0 (Linux; Android 15)', 5)).toBe(false)
  })
})
