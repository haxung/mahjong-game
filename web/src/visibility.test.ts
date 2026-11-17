import { expect, it } from 'vitest';
import { doraTypes, unseenTileCounts } from './visibility';
import type { PublicTable } from './types';

it('表宝循环覆盖数牌、风牌及三元牌，不把指示牌本身当宝牌', () => {
  expect(doraTypes([32, 68, 104, 120, 132])).toEqual([0, 9, 18, 27, 31]);
  expect(doraTypes([108, 112, 116, 124, 128])).toEqual([28, 29, 30, 32, 33]);
  expect(doraTypes([16, 17])).toEqual([5, 5]);
  expect(doraTypes([])).toEqual([]);
});

it('未见数按实体去重，扣除本人手牌、公开副露、叫走弃牌和指示牌', () => {
  const table = {
    indicators: [112],
    players: [
      { discards: [{ Tile: 109, Called: true }], melds: [] },
      { discards: [{ Tile: 116 }], melds: [{ Meld: { Tiles: [109, 110, 111] } }] },
    ],
  } as unknown as PublicTable;
  const before = JSON.stringify(table);
  const counts = unseenTileCounts(table, [108, 115]);
  expect(counts[27]).toBe(0);
  expect(counts[28]).toBe(2);
  expect(counts[29]).toBe(3);
  expect(counts[0]).toBe(4);
  expect(JSON.stringify(table)).toBe(before);
});

it('不读取他家暗手、隐藏暗杠或未公开里指示，不把乐平宝牌本身再扣一张', () => {
  const table = {
    leping: { bonus: 28 },
    indicators: [108],
    ura_indicators: [112],
    players: [
      {
        hand: [113, 114],
        discards: [],
        melds: [{ hidden: true, Meld: { Tiles: [112, 113, 114, 115] } }],
      },
    ],
  } as unknown as PublicTable;
  const counts = unseenTileCounts(table, [115]);
  expect(counts[27]).toBe(3);
  expect(counts[28]).toBe(3);
});

it('赤五与普通五共用四枚实体上限，选中弃牌仍是已知牌', () => {
  const table = {
    indicators: [],
    players: [{ discards: [{ Tile: 17 }], melds: [] }],
  } as unknown as PublicTable;
  expect(unseenTileCounts(table, [16, 18])[4]).toBe(1);
});
