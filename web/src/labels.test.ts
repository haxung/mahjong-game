import { expect, it } from 'vitest';
import { scoreYakuNames } from './labels';
import type { Score } from './types';

function score(): Score {
  return {
    Han: 4,
    Fu: 40,
    Yakuman: 0,
    Dora: 0,
    Yaku: [
      { Name: 'yakuhai_dragon', Han: 1, Yakuman: 0 },
      { Name: 'yakuhai_dragon', Han: 1, Yakuman: 0 },
      { Name: 'yakuhai_seat', Han: 1, Yakuman: 0 },
      { Name: 'yakuhai_round', Han: 1, Yakuman: 0 },
    ],
    breakdown: {
      version: 'riichi/score-breakdown/v1.0.0',
      shape: {
        groups: [
          { kind: 'kan', tile: 33, open: false },
          { kind: 'triplet', tile: 31, open: true },
          { kind: 'triplet', tile: 27, open: false },
        ],
      },
      fu: { raw: 40, rounding: 0, total: 40, items: [] },
      bonus: { total: 0, dora: 0, kan_dora: 0, ura: 0, kan_ura: 0, aka: 0 },
      points: { base: 2000, limit: 'mangan' },
    },
  };
}
it('按服务端和牌分解具体标出三元役牌，不改顺序、番数或原始结算', () => {
  const value = score();
  const before = JSON.stringify(value);
  expect(scoreYakuNames(value)).toEqual(['役牌·白', '役牌·中', '役牌·自风', '役牌·场风']);
  expect(JSON.stringify(value)).toBe(before);
});
it('缺少、不一致或重复的三元分解仅显示通称，不推测具体役牌', () => {
  const value = score();
  value.breakdown!.shape = undefined;
  expect(scoreYakuNames(value).slice(0, 2)).toEqual(['役牌·三元牌', '役牌·三元牌']);
  value.breakdown!.shape = {
    groups: [
      { kind: 'triplet', tile: 31, open: true },
      { kind: 'kan', tile: 31, open: false },
    ],
  };
  expect(scoreYakuNames(value).slice(0, 2)).toEqual(['役牌·三元牌', '役牌·三元牌']);
});
