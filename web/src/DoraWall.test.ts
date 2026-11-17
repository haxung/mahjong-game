import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { DoraWall } from './DoraWall';
type DoraTable = Parameters<typeof DoraWall>[0]['table'];

it('固定预留五墩表里位置，最多四个新增指示位', () => {
  for (let count = 1; count <= 5; count++) {
    const table: DoraTable = {
      hand_id: 'hand',
      indicators: [0, 4, 8, 12, 16].slice(0, count),
      indicator_positions: [0, 1, 2, 3, 4].slice(0, count),
    };
    const html = renderToStaticMarkup(createElement(DoraWall, { table }));
    expect(html.match(/class="indicator-slot /g)).toHaveLength(10);
    expect(html.match(/indicator-slot flipped/g)).toHaveLength(count);
  }
});
it('里指示牌只在有结算且已下发时展示，零号实体不遗漏', () => {
  const table: DoraTable = {
    hand_id: 'hand',
    indicators: [124],
    indicator_positions: [0],
    ura_indicators: [0],
  };
  expect(renderToStaticMarkup(createElement(DoraWall, { table }))).not.toContain('/tiles/Man1.svg');
  table.result = { hand_id: 'hand', reason: 'ron', winners: ['0'], scores: [] };
  const before = JSON.stringify(table);
  expect(renderToStaticMarkup(createElement(DoraWall, { table, animateUra: true }))).toContain(
    '/tiles/Man1.svg',
  );
  expect(JSON.stringify(table)).toBe(before);
  table.ura_indicators = undefined;
  expect(renderToStaticMarkup(createElement(DoraWall, { table }))).not.toContain('/tiles/Man1.svg');
});
it('不展示超过已翻表指示位的里指示牌', () => {
  const table: DoraTable = {
    hand_id: 'hand',
    indicators: [124],
    indicator_positions: [0],
    ura_indicators: [0, 108],
    result: { hand_id: 'hand', reason: 'tsumo', winners: ['0'], scores: [] },
  };
  const html = renderToStaticMarkup(createElement(DoraWall, { table }));
  expect(html).toContain('/tiles/Man1.svg');
  expect(html).not.toContain('/tiles/Ton.svg');
});

it('延迟翻牌留下空位，后来翻牌不会挤动其他已公开牌及其里牌', () => {
  const table: DoraTable = {
    hand_id: 'hand',
    indicators: [124, 116],
    indicator_positions: [0, 2],
    ura_indicators: [0, 8],
    result: { hand_id: 'hand', reason: 'ron', winners: ['0'], scores: [] },
  };
  const html = renderToStaticMarkup(createElement(DoraWall, { table }));
  expect(html.match(/indicator-slot flipped/g)).toHaveLength(4);
  expect(html).toContain('/tiles/Man3.svg');
  expect(html).not.toContain('/tiles/Man2.svg');
});
