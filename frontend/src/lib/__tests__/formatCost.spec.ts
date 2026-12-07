import { describe, it, expect } from 'vitest';
import { formatCost } from '@/lib/formatCost';

// HARNESSUI-025: a tiny cost must never read as larger than a bigger one.
describe('formatCost', () => {
  it.each([
    [0, '$0.00'],
    [0.00004, '<$0.0001'],
    [0.005, '$0.0050'],
    [0.5, '$0.500'],
    [5, '$5.00'],
    [12.34, '$12.3'],
  ])('%s → %s', (usd, want) => {
    expect(formatCost(usd)).toBe(want);
  });

  it('orders monotonically across the precision steps', () => {
    const rank = (s: string) => Number(s.replace(/[<$]/g, ''));
    expect(rank(formatCost(0.00004))).toBeLessThan(rank(formatCost(0.005)));
  });
});
