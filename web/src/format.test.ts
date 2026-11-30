import { describe, expect, it } from 'vitest';
import { formatMs, initials, parseAmount, timeAgo } from './format';

describe('format', () => {
  it('parseAmount aceita vírgula, ponto e milhar', () => {
    expect(parseAmount('50')).toBe(50);
    expect(parseAmount('50,25')).toBe(50.25);
    expect(parseAmount('50.25')).toBe(50.25);
    expect(parseAmount('1.000,50')).toBe(1000.5);
    expect(parseAmount('0')).toBeNull();
    expect(parseAmount('-5')).toBeNull();
    expect(parseAmount('10,999')).toBeNull();
    expect(parseAmount('abc')).toBeNull();
  });

  it('formatMs escolhe a precisão pela grandeza', () => {
    expect(formatMs(0.42)).toBe('0,42 ms');
    expect(formatMs(4.13)).toBe('4,1 ms');
    expect(formatMs(18.4)).toBe('18 ms');
    expect(formatMs(1234)).toBe('1,2 s');
    expect(formatMs(null)).toBe('');
  });

  it('timeAgo e initials', () => {
    const now = Date.parse('2026-11-28T12:00:00Z');
    expect(timeAgo('2026-11-28T11:59:55Z', now)).toBe('agora');
    expect(timeAgo('2026-11-28T11:58:00Z', now)).toBe('há 2 min');
    expect(initials('Anjos de Patas')).toBe('AD');
    expect(initials('ana')).toBe('A');
  });
});
