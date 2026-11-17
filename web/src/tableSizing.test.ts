import { expect, it } from 'vitest';
import { tableSizing } from './tableSizing';

it('不同长宽比保持牌桌及中区同倍率，预留手牌后不超出可用空间', () => {
  for (const [width, height, compact] of [
    [308, 532, true],
    [378, 808, true],
    [832, 354, true],
    [1012, 732, false],
    [1354, 732, false],
    [2548, 1404, false],
  ] as const) {
    const sizing = tableSizing(width, height, compact);
    expect(sizing.boardWidth * sizing.scale).toBeLessThanOrEqual(width + 0.01);
    expect(sizing.screenHeight + sizing.handHeight + 4).toBeLessThanOrEqual(height + 0.01);
    expect(sizing.centerWidth / sizing.centerHeight).toBeCloseTo(
      sizing.boardWidth / sizing.boardHeight,
      8,
    );
    expect(sizing.centerWidth / sizing.boardWidth).toBeCloseTo(
      sizing.centerHeight / sizing.boardHeight,
      8,
    );
    expect(sizing.handWidth).toBeGreaterThanOrEqual(32);
    expect(sizing.handWidth).toBeLessThanOrEqual(64);
  }
});
it('竖屏增加桌面高度，宽屏展开宽度，大屏同步放大牌面而不是固定上限一倍', () => {
  const portrait = tableSizing(378, 808, true);
  const wide = tableSizing(832, 354, true);
  const large = tableSizing(2548, 1404, false);
  expect(portrait.boardHeight).toBeGreaterThan(portrait.boardWidth);
  expect(wide.boardWidth).toBeGreaterThan(wide.boardHeight);
  expect(large.scale).toBeGreaterThan(1);
  expect(large.handWidth).toBeGreaterThan(portrait.handWidth);
  expect(14 * (wide.handWidth + 1) + 72 + 12 + 7).toBeLessThanOrEqual(832);
});
