import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { Table } from './Table';
import { winParticipants, completeWinningHand } from './winMoment';
import { replayView } from './replay';
import { replayFixture } from '../tests/replay.fixture';

function fixture() {
  const page = replayFixture();
  return replayView(page, page.frames[1], '0', true);
}

it('按实体识别荣和来源，零号和牌张有效，不改写公开结果', () => {
  const { view } = fixture();
  const table = view.observation.public!;
  table.result!.winning_tile = 0;
  table.players[0].discards = [{ Tile: 0, Called: false, Declaration: false }];
  const before = JSON.stringify(table);
  expect(winParticipants(table)).toEqual({ tile: 0, source: '0', winners: ['1'], robbed: false });
  expect(JSON.stringify(table)).toBe(before);
  table.players[0].discards![0].Called = true;
  expect(winParticipants(table)?.source).toBeUndefined();
});

it('乐平多响与抢杠使用公开来源；不将赢家或未知席位标为放铳方', () => {
  const { view } = fixture();
  const table = view.observation.public!;
  table.result = {
    hand_id: table.hand_id,
    reason: 'rob',
    winners: ['0', '1'],
    winning_tile: 16,
    scores: [],
  };
  table.leping = {
    limit: 16,
    bonus: 28,
    dice: [
      [1, 1],
      [2, 2],
    ],
    paymentCap: 40,
    result: {
      hand_id: table.hand_id,
      reason: 'rob',
      winners: ['0', '1'],
      source: '2',
      tile: 16,
      transfers: [],
      ledger_batches: [],
    },
  };
  expect(winParticipants(table)).toEqual({
    winners: ['0', '1'],
    source: '2',
    tile: 16,
    robbed: true,
  });
  for (const source of ['0', 'unknown']) {
    table.leping.result!.source = source;
    expect(winParticipants(table)?.source).toBeUndefined();
  }
});

it('自摸、流局、讨赏与无结果不插入荣和展示', () => {
  const { view } = fixture();
  const table = view.observation.public!;
  for (const reason of ['tsumo', 'exhaustive', 'nagashi', 'reward']) {
    table.result!.reason = reason;
    expect(winParticipants(table)).toBeUndefined();
  }
  table.result = undefined;
  expect(winParticipants(table)).toBeUndefined();
  expect(winParticipants(undefined)).toBeUndefined();
});

it('荣和提示附着牌桌双方座位与手牌，保留原始桌面结构', () => {
  const { room, view } = fixture();
  const html = renderToStaticMarkup(
    createElement(Table, {
      room,
      view,
      user: 'you',
      enabled: false,
      autoWin: false,
      onAutoWin: () => {},
      onAction: () => {},
      now: 0,
      winMoment: true,
      onFinishWin: () => {},
    }),
  );
  expect(html).toMatch(/class="central-seat central-seat-bottom[^"]*ron-source/);
  expect(html).toContain('ron-winner');
  expect(html).toContain('ron-source-tile');
  expect(html).toContain('you · 放铳');
  expect(html).toContain('data-winning-seat="1"');
  expect(html).toContain('查看结算');
  expect(html).not.toContain('<dialog');
  expect(html).not.toContain('win-moment-tile');
});

it('没有弃牌的日麻抢杠结果只从唯一公开付款家定位来源，排除供托账户', () => {
  const { view } = fixture();
  const table = view.observation.public!;
  table.players.forEach((player) => {
    player.discards = [];
  });
  const line = {
    from: '2',
    to: '1',
    amount: 1000,
    base: 1000,
    honba: 0,
    deposits: 0,
    reason: 'ron',
  };
  table.result!.settlement = {
    version: 'riichi/settlement-breakdown/v1.0.0',
    balances: [],
    lines: [line, { ...line, from: 'riichi_pool', amount: 1000 }],
  };
  expect(winParticipants(table)?.source).toBe('2');
  table.result!.settlement.lines!.push({ ...line, from: '3' });
  expect(winParticipants(table)?.source).toBeUndefined();
});

it('补齐两玩法外来的公开和牌张，所有赢家均可展示且不改写手牌或重复自摸张', () => {
  const { view } = fixture();
  const table = view.observation.public!;
  table.result!.winners = ['0', '1'];
  table.result!.winning_tile = 0;
  const hand = [16, 20, 24];
  expect(completeWinningHand(table, '0', hand)).toEqual([16, 20, 24, 0]);
  expect(completeWinningHand(table, '1', hand)).toEqual([16, 20, 24, 0]);
  expect(completeWinningHand(table, '2', hand)).toBe(hand);
  expect(hand).toEqual([16, 20, 24]);
  const full = [16, 20, 24, 0];
  expect(completeWinningHand(table, '0', full)).toBe(full);
});
