import { backendErrorMessage } from '@/lib/api-proxy'

const FALLBACK = '既定'

describe('backendErrorMessage', () => {
  it.each([
    ['{"error":"xxx","code":"yyy"}', 'xxx'],
    ['{"message":"mmm"}', 'mmm'],
    ['{"error":"","message":"mmm"}', 'mmm'],
    ['{"code":"X"}', FALLBACK],
    ['bad request\n', 'bad request'],
    ['', FALLBACK],
    ['   ', FALLBACK],
    ['<!DOCTYPE html><html><head><title>502</title></head><body>502</body></html>', FALLBACK],
    ['{"error":"  xxx  "}', 'xxx'],
  ])('text=%j → %j', (text, expected) => {
    expect(backendErrorMessage(text, FALLBACK)).toBe(expected)
  })
})
