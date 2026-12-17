// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { attendreImages } from './Impression'

afterEach(() => {
  vi.useRealTimers()
  document.body.replaceChildren()
})

function image(complete: boolean) {
  const img = document.createElement('img')
  img.loading = 'lazy'
  Object.defineProperty(img, 'complete', { value: complete })
  document.body.append(img)
  return img
}

describe('attendreImages', () => {
  it('sans image : immédiat', async () => {
    await expect(attendreImages(document.body)).resolves.toBeUndefined()
  })

  it('force le chargement immédiat et attend chargement ou échec', async () => {
    const a = image(true)
    const b = image(false)
    const c = image(false)
    let fini = false
    const p = attendreImages(document.body, 10_000).then(() => (fini = true))
    expect(a.loading).toBe('eager')
    expect(b.loading).toBe('eager')
    b.dispatchEvent(new Event('load'))
    await Promise.resolve()
    expect(fini).toBe(false)
    c.dispatchEvent(new Event('error'))
    await p
    expect(fini).toBe(true)
  })

  it('imprime quand même après le délai maximal', async () => {
    vi.useFakeTimers()
    image(false)
    let fini = false
    const p = attendreImages(document.body, 5000).then(() => (fini = true))
    await vi.advanceTimersByTimeAsync(4999)
    expect(fini).toBe(false)
    await vi.advanceTimersByTimeAsync(1)
    await p
    expect(fini).toBe(true)
  })
})
