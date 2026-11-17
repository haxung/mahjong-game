import { expect, it } from 'vitest';
import { decodeTileTypes, decodeDiscardWaits, projectRiichi } from './observation';
import { projectSnapshot } from './leping';
import { lepingView, lepingRoom } from '../tests/leping.fixture';
import actualPrivate from '../tests/riichi-waits.fixture.json' with { type: 'json' };

it('实际日麻两张暗手报文正确还原待牌，保持实体及输入不变', () => {
  const raw = {
    session_id: 'case',
    status: 'running',
    timers: [],
    observation: { version: 'riichi/v1.0.0' as const, private: actualPrivate },
  };
  const before = JSON.stringify(raw);
  const view = projectRiichi(raw);
  expect(view.observation.private?.waits).toEqual([28]);
  expect(view.observation.private?.discard_waits).toEqual({ 108: [28], 115: [27] });
  expect(view.observation.private?.hand).toEqual([108, 115]);
  expect(JSON.stringify(raw)).toBe(before);
});
it('两种玩法在快照入口统一解析待牌，振听牌面也使用牌种数组', () => {
  const leping = lepingView();
  leping.observation.private!.discard_waits = { 124: 'AAQI' };
  const riichi = {
    session_id: 'r',
    status: 'running',
    timers: [],
    observation: {
      version: 'riichi/v1.0.0' as const,
      private: {
        ...actualPrivate,
        furiten: { ...actualPrivate.furiten, discard: true, tiles: 'AAcb' },
      },
    },
  };
  const snapshot = projectSnapshot({ rooms: [lepingRoom()], views: [riichi, leping] }, 'you');
  expect(snapshot.views?.[0].observation.private?.furiten?.tiles).toEqual([0, 7, 27]);
  expect(snapshot.views?.[1].observation.private?.discard_waits).toEqual({ 124: [0, 4, 8] });
});
it('空集合与缺失字段安全处理，错误编码或越界牌种拒绝进入渲染', () => {
  expect(decodeTileTypes(null)).toBeNull();
  expect(decodeTileTypes('')).toEqual([]);
  expect(decodeDiscardWaits(undefined)).toBeNull();
  expect(decodeDiscardWaits({})).toEqual({});
  for (const value of ['!', 'HA', 'Ig==', [28], 28]) expect(() => decodeTileTypes(value)).toThrow();
  for (const value of [[], { 136: 'HA==' }, { 0: null }])
    expect(() => decodeDiscardWaits(value)).toThrow();
});
