import { expect, it } from 'vitest';
import { trackDiscard } from './discard';
import { projectLeping } from './leping';
import { lepingRoom, lepingView } from '../tests/leping.fixture';

it('只标记公开快照实际新增的弃牌，跨摸牌保留，新局清除', () => {
  const table = projectLeping(lepingView(), lepingRoom(), 'you').observation.public!;
  let frame = trackDiscard(undefined, table);
  expect(frame.latest).toBeUndefined();
  table.players[2].discards = [{ Tile: 48, Called: false, Declaration: false }];
  frame = trackDiscard(frame, table);
  expect(frame.latest).toEqual({ seat: '2', index: 0, tile: 48 });
  table.turn = '1';
  expect(trackDiscard(frame, table).latest).toEqual(frame.latest);
  table.players[1].discards = [{ Tile: 72, Called: false, Declaration: false }];
  frame = trackDiscard(frame, table);
  expect(frame.latest).toEqual({ seat: '1', index: 0, tile: 72 });
  table.hand_id = 'next-hand';
  expect(trackDiscard(frame, table).latest).toBeUndefined();
});
it('冷响应只使用明确的弃牌，抢杠和跳帧多家追加不猜测最新', () => {
  const table = projectLeping(lepingView(), lepingRoom(), 'you').observation.public!;
  table.phase = 'response';
  table.turn = '2';
  table.players[2].discards = [{ Tile: 48, Called: false, Declaration: false }];
  expect(trackDiscard(undefined, table).latest?.tile).toBe(48);
  table.players[2].hand_count = 14;
  expect(trackDiscard(undefined, table).latest).toBeUndefined();
  const frame = trackDiscard(undefined, table);
  table.phase = 'turn';
  table.players[0].discards = [{ Tile: 16, Called: false, Declaration: false }];
  table.players[1].discards = [{ Tile: 36, Called: false, Declaration: false }];
  expect(trackDiscard(frame, table).latest).toBeUndefined();
});
it('历史回退不保留较新标记，已鸣弃牌不凭空产生新标记', () => {
  const table = projectLeping(lepingView(), lepingRoom(), 'you').observation.public!;
  let frame = trackDiscard(undefined, table);
  table.players[0].discards = [{ Tile: 16, Called: false, Declaration: false }];
  frame = trackDiscard(frame, table);
  table.players[0].discards[0].Called = true;
  expect(trackDiscard(frame, table).latest).toEqual(frame.latest);
  table.players[0].discards = [];
  expect(trackDiscard(frame, table).latest).toBeUndefined();
});
