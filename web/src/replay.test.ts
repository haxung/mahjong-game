import { expect, it } from 'vitest';
import {
  replayView,
  replayFinalScores,
  replayCue,
  replayHandTitle,
  replayHandScores,
  replayDiscard,
  replayTileSounds,
} from './replay';
import { replayFixture, replayHandFixture } from '../tests/replay.fixture';
import { lepingView, lepingRoom } from '../tests/leping.fixture';

it('不支持的回放版本在投影入口拒绝，不按当前牌局显示', () => {
  const page = replayFixture();
  Object.assign(page.frames[0].views[0].observation, { version: 'riichi/v2.0.0' });
  expect(() => replayView(page, page.frames[0], '0', false)).toThrow('不支持的牌桌视图版本');
});

it('全知与玩家视角分离，不覆盖原始回放或提供可执行动作', () => {
  const page = replayFixture(),
    frame = page.frames[0],
    before = JSON.stringify(page);
  const full = replayView(page, frame, '0', true);
  expect(full.view.observation.public!.players.every((player) => !!player.hand?.length)).toBe(true);
  expect(full.drawn).toEqual({ '0': 13, '1': -1, '2': -1, '3': -1 });
  const pov = replayView(page, frame, '1', false);
  expect(pov.view.observation.public!.players.every((player) => player.hand === undefined)).toBe(
    true,
  );
  expect(pov.view.observation.private!.hand![0]).toBe(32);
  expect(pov.user).toBe('right');
  expect(pov.view.status).toBe('replay');
  expect(pov.view.observation.actions).toEqual([]);
  expect(JSON.stringify(page)).toBe(before);
});
it('按前后实体牌与摸牌记录区分摸切和手切', () => {
  const page = replayFixture();
  page.frames[1].views.forEach((view) => {
    view.observation.public!.result = undefined;
  });
  expect(replayCue(page, page.frames[1], page.frames[0])).toContain('摸切 4万');
  page.frames[1].views.forEach((view) => {
    view.observation.public!.players[0].discards![0].Tile = 0;
  });
  expect(replayCue(page, page.frames[1], page.frames[0])).toContain('手切 1万');
});
it('全知乐平复盘使用各家私有暗杠牌面，玩家视角继续隐藏他家暗杠', () => {
  const page = replayFixture();
  page.binding = lepingRoom().binding!;
  page.hand_id = lepingView().observation.public!.hand_id;
  page.frames[0].views = page.members.map((member, index) => {
    const view = lepingView();
    view.observation.private!.melds =
      index === 1 ? [{ kind: 'ankan', tiles: [0, 1, 2, 3], from: -1, discard: -1 }] : [];
    return { seat: member.seat, observation: view.observation };
  });
  const full = replayView(page, page.frames[0], '0', true);
  expect(full.view.observation.public!.players[1].melds![0].Meld.Tiles).toEqual([0, 1, 2, 3]);
  const pov = replayView(page, page.frames[0], '0', false);
  expect(pov.view.observation.public!.players[1].melds![0].hidden).toBe(true);
});

it('保留服务端公开和牌手牌中的荣和张，不被十三张私有手牌覆盖', () => {
  const page = replayFixture(),
    frame = page.frames[0];
  for (const row of frame.views) {
    row.observation.public!.result = {
      hand_id: 'review-hand',
      reason: 'ron',
      winners: ['0'],
      scores: [],
      winning_tile: 20,
    };
    row.observation.public!.players[0].hand = [...Array.from({ length: 13 }, (_, i) => i), 20];
  }
  frame.views[0].observation.private!.hand = Array.from({ length: 13 }, (_, i) => i);
  frame.views[0].observation.private!.drawn = -1;
  const value = replayView(page, frame, '0', true);
  expect(value.view.observation.public!.players[0].hand).toContain(20);
  expect(value.drawn['0']).toBe(20);
  expect(value.view.observation.private!.hand).toContain(20);
  expect(value.view.observation.private!.drawn).toBe(20);
  expect(value.view.observation.public!.players[0].hand_count).toBe(14);
  const pov = replayView(page, frame, '0', false);
  expect(pov.view.observation.private!.hand).toContain(20);
  expect(pov.drawn['0']).toBe(20);
});

it('同一风局的连庄独立命名，乐平使用单局序号', () => {
  const hands = replayHandFixture().hands;
  expect(replayHandTitle(hands[0], 'riichi')).toBe('东1局 · 0 本场');
  expect(replayHandTitle(hands[1], 'riichi')).toBe('东1局 · 1 本场');
  expect(replayHandTitle(hands[1], 'leping')).toBe('第 2 局');
});
it('拒绝把其他单局的帧显示在当前牌局中', () => {
  const page = replayFixture();
  page.hand_id = 'another-hand';
  expect(() => replayView(page, page.frames[0], '0', true)).toThrow();
});

it('单局摘要按每位赢家展示番符、役种与结算得分', () => {
  const catalog = replayHandFixture();
  const hand = catalog.hands[0];
  hand.changes['1'] = 6700;
  hand.result = {
    reason: 'ron',
    winners: ['1', '2'],
    scores: [
      { Han: 3, Fu: 40, Yakuman: 0, Dora: 0, Yaku: [{ Name: 'riichi', Han: 1, Yakuman: 0 }] },
      { Han: 0, Fu: 0, Yakuman: 1, Dora: 0, Yaku: [{ Name: 'kokushi', Han: 0, Yakuman: 1 }] },
    ],
    settlement: {
      version: 'test',
      balances: [
        { account: '1', before: 25000, change: 7700, after: 32700 },
        { account: '2', before: 25000, change: 32000, after: 57000 },
      ],
      lines: null,
    },
  };
  const rows = replayHandScores(hand, catalog);
  expect(rows[0]).toContain('得分 +7700 点 · 3番 40符 · 立直');
  expect(rows[1]).toContain('1倍役满');
  expect(rows[1]).not.toContain('0符');
});
it('乐平单局摘要展示和牌分与牌型，不添加日麻番符', () => {
  const catalog = replayHandFixture();
  catalog.binding = lepingRoom().binding!;
  const hand = catalog.hands[0];
  hand.result = {
    reason: 'ron',
    winners: ['1'],
    transfers: [{ from_account: '0', to_account: '1', amount: 10 }],
    scores: [{ natural: true, patterns: [{ name: 'seven_pairs', base: 4, dealer: false }] }],
  };
  const rows = replayHandScores(hand, catalog);
  expect(rows[0]).toContain('得分 +10 分 · 七对 4分');
  expect(rows[0]).not.toMatch(/番|符/);
});

it('回放按目标帧重建最新弃牌，前进、后退、摸牌和被鸣后不串帧', () => {
  const page = replayFixture();
  const draw = structuredClone(page.frames[1]);
  draw.step = 2;
  draw.views[0].observation.public!.turn = '2';
  const discard = structuredClone(draw);
  discard.step = 3;
  discard.views[0].observation.public!.players[1].discards = [{ Tile: 45, Called: false }];
  const called = structuredClone(discard);
  called.step = 4;
  called.views[0].observation.public!.players[1].discards![0].Called = true;
  const frames = new Map(
    [...page.frames, draw, discard, called].map((frame) => [frame.step, frame]),
  );
  expect(replayDiscard(frames, 0)).toBeUndefined();
  expect(replayDiscard(frames, 3)).toEqual({ seat: '1', index: 0, tile: 45 });
  expect(replayDiscard(frames, 4)).toEqual(replayDiscard(frames, 3));
  expect(replayDiscard(frames, 2)).toEqual({ seat: '0', index: 0, tile: 13 });
  expect(replayDiscard(frames, 1)).toEqual(replayDiscard(frames, 2));
  frames.delete(1);
  expect(replayDiscard(frames, 2)).toBeUndefined();
});

it('乐平回放使用公开弃牌定位，不需要暗手或规则私有状态', () => {
  const view = lepingView();
  const table = view.observation.public!;
  table.phase = 'response';
  table.turn = '2';
  table.players[2].discards = [{ Tile: 48, Called: false }];
  const frame = {
    step: 0,
    session_step: 0,
    revision: 1,
    views: [{ seat: '0', observation: view.observation }],
  };
  expect(replayDiscard(new Map([[0, frame]]), 0)).toEqual({ seat: '2', index: 0, tile: 48 });
});

it('两种回放都识别相邻公开帧中的摸牌和出牌，响应及跳转不补播', () => {
  for (const engine of ['riichi', 'leping']) {
    const page = replayFixture();
    const before = page.frames[0];
    const frame = page.frames[1];
    delete frame.views[0].observation.public!.result;
    if (engine === 'leping') {
      before.views[0].observation = structuredClone(lepingView().observation);
      frame.views[0].observation = structuredClone(before.views[0].observation);
      const old = before.views[0].observation.public!;
      const current = frame.views[0].observation.public!;
      current.remaining = old.remaining - 1;
      current.players[0].discards = [{ Tile: 16, Called: false }];
      current.players[2].hand_count++;
    }
    if (engine === 'riichi') frame.views[0].observation.public!.players[2].hand_count++;
    expect(replayTileSounds(before, frame)).toEqual(['tile-discard-3', 'tile-draw-2']);
    expect(replayTileSounds(undefined, before)).toEqual([]);
    expect(replayTileSounds(frame, before)).toEqual([]);
    const jumped = structuredClone(frame);
    jumped.step = 4;
    expect(replayTileSounds(before, jumped)).toEqual([]);
    const response = structuredClone(frame);
    response.step++;
    expect(replayTileSounds(frame, response)).toEqual([]);
    frame.views[0].observation.public!.hand_id = 'other-hand';
    expect(replayTileSounds(before, frame)).toEqual([]);
  }
});

it('回放快照跨过多次弃牌时不连播积压音效', () => {
  const page = replayFixture();
  delete page.frames[1].views[0].observation.public!.result;
  page.frames[1].views[0].observation.public!.players[2].discards = [{ Tile: 68, Called: false }];
  expect(replayTileSounds(page.frames[0], page.frames[1])).toEqual([]);
});

it('整场成绩使用两种玩法的终局结果，不将进行中或解散记录当作正式排名', () => {
  const rows = ['0', '1', '2', '3'].map((seat, i) => ({
    seat,
    rank: i + 1,
    points: [33000, 25000, 23000, 19000][i],
    result_hundredths: [4300, 500, -1700, -3100][i],
  }));
  const record = {
    id: 'session',
    status: 'ended',
    steps: 2,
    review_available: true,
    binding: replayFixture().binding,
    result: { ranking: rows },
  };
  expect(replayFinalScores(record)).toEqual(rows);
  expect(replayFinalScores({ ...record, status: 'running' })).toEqual([]);
  expect(replayFinalScores({ ...record, status: 'cancelled' })).toEqual([]);
  expect(replayFinalScores({ ...record, result: undefined })).toEqual([]);
  expect(replayFinalScores({ ...record, result: { ranking: rows.slice(0, 3) } })).toEqual([]);
  expect(replayFinalScores({ ...record, binding: lepingRoom().binding!, result: rows })).toEqual(
    rows,
  );
});

it('乐平多响结算以公开手牌和零号和牌张展示，切换视角不漏张也不改写历史', () => {
  const page = replayFixture();
  const raw = lepingView();
  page.binding = lepingRoom().binding!;
  page.hand_id = raw.observation.public!.hand_id;
  const table = raw.observation.public!;
  table.result = {
    hand_id: page.hand_id,
    reason: 'ron',
    winners: ['0', '1'],
    source: '2',
    tile: 0,
    transfers: [],
    scores: [],
    ledger_batches: [],
  };
  for (let i = 0; i < 2; i++) {
    table.players[i].hand = [...Array.from({ length: 13 }, (_, n) => 16 + i * 32 + n), 0];
    table.players[i].hand_count = 14;
  }
  page.frames[0].views = page.members.map((member) => ({
    seat: member.seat,
    observation: structuredClone(raw.observation),
  }));
  const before = JSON.stringify(page);
  for (const seat of ['0', '1', '2']) {
    const value = replayView(page, page.frames[0], seat, true);
    for (const winner of ['0', '1']) {
      expect(value.drawn[winner]).toBe(0);
      expect(
        value.view.observation
          .public!.players.find((player) => player.seat === winner)!
          .hand!.filter((tile) => tile === 0),
      ).toHaveLength(1);
    }
  }
  expect(JSON.stringify(page)).toBe(before);
});

it('乐平原始回放识别吃碰及三种杠', () => {
  for (const [kind, sound] of [
    ['chi', 'call-chi'],
    ['pon', 'call-pon'],
    ['ankan', 'call-kan'],
    ['minkan', 'call-kan'],
    ['kakan', 'call-kan'],
  ]) {
    const page = replayFixture();
    const before = page.frames[0],
      after = page.frames[1];
    const observation = lepingView().observation;
    observation.public.players[1].melds = [];
    if (kind === 'kakan')
      observation.public.players[1].melds = [
        { kind: 'pon', tiles: [0, 1, 2], from: 0, discard: 0 },
      ];
    before.views[0].observation = structuredClone(observation);
    observation.public.players[1].melds = [
      { kind, tiles: kind.endsWith('kan') ? [0, 1, 2, 3] : [0, 1, 2], from: 0, discard: 0 },
    ];
    after.views[0].observation = observation;
    expect(replayTileSounds(before, after)).toEqual([sound]);
  }
});
