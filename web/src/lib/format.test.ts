import { describe, expect, it } from 'vitest'
import { fmtDuration } from './format'

describe('fmtDuration', () => {
  it('formats sub-second, seconds, minutes, hours, and days', () => {
    // act + assert
    expect(fmtDuration(0.4)).toBe('<1s')
    expect(fmtDuration(45)).toBe('45s')
    expect(fmtDuration(80)).toBe('1m 20s')
    expect(fmtDuration(3900)).toBe('1h 5m')
    expect(fmtDuration(183600)).toBe('2d 3h')
  })

  it('drops the second unit when it is zero', () => {
    // act + assert
    expect(fmtDuration(60)).toBe('1m')
    expect(fmtDuration(3600)).toBe('1h')
    expect(fmtDuration(86400)).toBe('1d')
  })

  it('returns em dash for invalid values', () => {
    // act + assert
    expect(fmtDuration(0)).toBe('—')
    expect(fmtDuration(-5)).toBe('—')
    expect(fmtDuration(Infinity)).toBe('—')
    expect(fmtDuration(NaN)).toBe('—')
  })
})
