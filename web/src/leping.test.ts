import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { actionCommand, actionTiles, discardOption, relativeSeatIndex, tileInfo } from './game';
import { projectLeping, projectSnapshot } from './leping';
import { Result } from './Result';
import { lepingRoom, lepingView } from '../tests/leping.fixture';

describe('乐平客户端投影', () => {
  it('拒绝不支持的快照，不透传为当前牌桌', () => {
    for (const version of ['riichi/v2.0.0', 'leping/v2.0.0', 'unknown']) {
      const raw = lepingView();
      Object.assign(raw.observation, { version });
      expect(() => projectSnapshot({ rooms: [], views: [raw] }, 'you')).toThrow(
        '不支持的牌桌视图版本',
      );
    }
  });
  it('不改变实体、席位、动作及权威参数，处理隐蔽暗杠和本人副露', () => {
    const raw = lepingView(),
      room = lepingRoom();
    raw.observation.private!.melds = [
      { kind: 'ankan', tiles: [0, 1, 2, 3], from: -1, discard: -1 },
    ];
    const before = JSON.stringify(raw);
    const view = projectLeping(raw, room, 'you');
    expect(view.observation.public!.players.map((p) => p.seat)).toEqual(['0', '1', '2', '3']);
    expect(view.observation.public!.players[1].melds![0]).toMatchObject({
      hidden: true,
      Meld: { Tiles: [] },
    });
    expect(view.observation.public!.players[0].melds![0].Meld.Tiles).toEqual([0, 1, 2, 3]);
    const action = raw.observation.actions![0];
    expect(discardOption(view.observation.actions!, 124, false)).toBe(action);
    expect(actionCommand(room, view, action)).toMatchObject({
      session_id: raw.session_id,
      decision_id: 'l1',
      action_id: action.action_id,
      parameters: action.parameters,
    });
    expect(JSON.stringify(raw)).toBe(before);
  });
  it('四个视角都把逆时针下一家放在右边，日麻映射保持不变', () => {
    const table = projectLeping(lepingView(), lepingRoom(), 'you').observation.public!;
    const before = JSON.stringify(table.players);
    for (let viewer = 0; viewer < 4; viewer++) {
      expect(
        [0, 3, 2, 1].map((offset) => relativeSeatIndex(table, viewer, (viewer + offset) % 4)),
      ).toEqual([0, 1, 2, 3]);
    }
    expect(JSON.stringify(table.players)).toBe(before);
    const riichi = { ...table, leping: undefined };
    for (let viewer = 0; viewer < 4; viewer++) {
      expect(
        [0, 1, 2, 3].map((offset) => relativeSeatIndex(riichi, viewer, (viewer + offset) % 4)),
      ).toEqual([0, 1, 2, 3]);
    }
  });
  it('乐平无赤牌，吃字牌及加杠按服务端牌型显示而不套日麻规则', () => {
    expect(tileInfo(16, false)).toEqual({ file: 'Man5', label: '5万' });
    expect(tileInfo(52, false).label).toBe('5筒');
    expect(tileInfo(88, false).label).toBe('5索');
    const raw = lepingView();
    raw.observation.public.turn = '3';
    raw.observation.public.players[3].discards = [{ Tile: 108, Called: false }];
    const view = projectLeping(raw, lepingRoom(), 'you');
    const chi = {
      action_id: 'honor',
      action_type: 'leping.chi',
      parameters: { Kind: 'chi', Tiles: [112, 120], Meld: 0 },
    };
    expect(actionTiles(chi, view.observation.public!, '0')).toEqual([108, 112, 120]);
  });
  it('未发牌视图保持准备状态，不渲染伪造牌局', () => {
    const raw = lepingView();
    Object.assign(raw.observation, { public: { phase: 'preparing' } });
    expect(projectLeping(raw, lepingRoom(), 'you').observation.public).toBeUndefined();
    const snapshot = projectSnapshot({ rooms: [], views: [] }, 'you');
    expect(snapshot.views).toEqual([]);
  });
  it('结算使用实际转账和公开手牌，不套番符、马点或赤牌', () => {
    const raw = lepingView();
    Object.assign(raw.observation.public, {
      phase: 'ended',
      hand_number: 16,
      final: [{ seat: '0', rank: 1, points: 80 }],
      result: {
        hand_id: 'leping-hand1',
        reason: 'ron',
        winners: ['0'],
        source: '2',
        tile: 0,
        scores: [{ natural: true, patterns: [{ name: 'all_honors', base: 32, dealer: true }] }],
        transfers: [{ from_account: '2', to_account: '0', amount: 40 }],
        ledger_batches: ['leping-hand1/settlement'],
      },
    });
    raw.observation.public.players[0].hand = [0, 16, 20];
    raw.observation.public.players[0].points = 80;
    const table = projectLeping(raw, lepingRoom(), 'you').observation.public!;
    const html = renderToStaticMarkup(createElement(Result, { table, room: lepingRoom() }));
    expect(html).toContain('字一色 32分');
    expect(html).toContain('逐笔封顶');
    expect(html).toContain('整场累计成绩');
    expect(html).toContain('Man5.svg');
    expect(html).not.toContain('Man5-Dora');
    expect(html).not.toContain('番');
    expect(html).not.toContain('符');
    expect(html.match(/src="\/tiles\/Man1.svg"/g)).toHaveLength(1);
    expect(html).toContain('40');
  });
  it('讨赏与特殊流局不伪造和牌分或套用普通流局支付', () => {
    for (const reason of [
      'reward',
      'exhaustive_reward',
      'exhaustive',
      'four_identical',
      'three_indicators',
    ]) {
      const raw = lepingView();
      raw.observation.public.result = {
        hand_id: 'hand',
        reason,
        winners: reason.includes('reward') ? ['0'] : [],
        transfers: [{ from_account: '1', to_account: '0', amount: 5 }],
        ledger_batches: ['batch'],
      };
      raw.observation.public.players[0].hand = [16, 20, 24];
      const table = projectLeping(raw, lepingRoom(), 'you').observation.public!;
      const html = renderToStaticMarkup(createElement(Result, { table, room: lepingRoom() }));
      expect(html).toContain('right');
      expect(html).toContain('5');
      expect(html).not.toContain('番');
      expect(html).not.toContain('符');
      if (reason.includes('reward')) {
        expect(html).toContain('讨赏手牌');
        expect(html).not.toContain('和牌牌型');
      }
    }
  });
});
