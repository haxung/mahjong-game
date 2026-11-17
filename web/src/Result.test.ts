import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it } from 'vitest';
import { FinalScores } from './FinalScores';
import { Result } from './Result';
import type { PublicTable, Room } from './types';

function resultTable(): PublicTable {
  return {
    hand_id: 'hand',
    hand_number: 0,
    dealer: '0',
    turn: '0',
    phase: 'settlement',
    honba: 0,
    riichi_sticks: 0,
    remaining: 0,
    indicators: [],
    indicator_positions: [],
    players: ['0', '1', '2', '3'].map((seat) => ({
      seat,
      points: 25000,
      hand_count: 13,
      melds: [],
      discards: [],
      riichi: false,
      double_riichi: false,
    })),
    result: {
      hand_id: 'hand',
      reason: 'nagashi',
      winners: ['0'],
      scores: [{ Han: 5, Fu: 30, Yakuman: 0, Dora: 0, Yaku: null }],
    },
  };
}
const room: Room = {
  id: 'room',
  host: '0',
  status: 'running',
  kind: 'friend',
  join_code: '028461',
  members: ['0', '1', '2', '3'].map((seat) => ({ seat, user: seat, ready: true })),
};
it('流局满贯展示满贯支付，不把计分占位番符当作实际和牌番符', () => {
  const html = renderToStaticMarkup(createElement(Result, { table: resultTable(), room }));
  expect(html).toContain('流局满贯');
  expect(html).not.toContain('5番 30符');
});
it('实体零号和牌张展示一次，不遗漏也不与公开暗手重复', () => {
  const table = resultTable();
  table.result!.reason = 'ron';
  table.result!.winning_tile = 0;
  table.players[0].hand = [0, 4, 8];
  const html = renderToStaticMarkup(createElement(Result, { table, room }));
  expect(html.match(/src="\/tiles\/Man1.svg"/g)).toHaveLength(1);
  expect(html).toContain('winning-tile');
});

it('七对子固定符项在结算中显示中文，不泄露计分机器标识', () => {
  const table = resultTable();
  table.result!.reason = 'ron';
  table.result!.scores = [
    {
      Han: 2,
      Fu: 25,
      Yakuman: 0,
      Dora: 0,
      Yaku: [{ Name: 'chiitoitsu', Han: 2, Yakuman: 0 }],
      breakdown: {
        version: 'riichi/score-breakdown/v1.0.0',
        shape: { groups: [] },
        fu: { raw: 25, rounding: 0, total: 25, items: [{ kind: 'chiitoitsu', fu: 25 }] },
        bonus: { total: 0, dora: 0, kan_dora: 0, ura: 0, kan_ura: 0, aka: 0 },
        points: { base: 400, limit: 'none' },
      },
    },
  ];
  const html = renderToStaticMarkup(createElement(Result, { table, room }));
  expect(html).toContain('七对子 2番');
  expect(html).toContain('七对子 25');
  expect(html).not.toContain('chiitoitsu');
});

it('整场结束时四家最终成绩位于牌型之前，累计点数和最终成绩分别展示', () => {
  const table = resultTable();
  table.final = ['0', '1', '2', '3'].map((seat, i) => ({
    seat,
    rank: i + 1,
    points: [33000, 25000, 23000, 19000][i],
    result_hundredths: [4300, 500, -1700, -3100][i],
  }));
  const html = renderToStaticMarkup(createElement(Result, { table, room }));
  expect(html).toContain('33,000 点');
  expect(html).toContain('+43.00');
  expect(html).toContain('-31.00');
  expect(html.indexOf('整场累计成绩')).toBeLessThan(html.indexOf('class="winner"'));
  expect(html.match(/scope="row"/g)).toHaveLength(4);
});

it('两玩法解散时展示四家实际累计分数，不补造名次或日麻最终成绩', () => {
  for (const leping of [false, true]) {
    const html = renderToStaticMarkup(
      createElement(FinalScores, {
        standings: resultTable().players.map((player, i) => ({
          ...player,
          points: [31000, 23000, 27000, 17000][i],
        })),
        members: room.members,
        cancelled: true,
        leping,
        pool: 2000,
      }),
    );
    expect(html).toContain('解散时成绩');
    expect(html).toContain(`31,000 ${leping ? '分' : '点'}`);
    expect(html.match(/scope="row"/g)).toHaveLength(4);
    expect(html).not.toContain('名次');
    expect(html).not.toContain('最终成绩');
    expect(html.includes('2,000 点保留')).toBe(!leping);
  }
});
