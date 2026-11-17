import { describe, expect, it, vi } from 'vitest';
import { existsSync } from 'node:fs';
import {
  actionCommand,
  actionTiles,
  actionExternalTile,
  discardOption,
  mergeChiOptions,
  orderedHand,
  seatWind,
  tileInfo,
} from './game';
import type { Action, PublicTable, Room, View } from './types';

describe('实体牌展示', () => {
  it('136 个实体均有本地素材，三赤五不与普通五混淆', () => {
    const names = new Set<string>();
    for (let id = 0; id < 136; id++) {
      const info = tileInfo(id);
      expect(existsSync(`public/tiles/${info.file}.svg`)).toBe(true);
      names.add(info.file);
    }
    expect(names.size).toBe(37);
    expect([16, 52, 88].map((id) => tileInfo(id).label)).toEqual(['赤5万', '赤5筒', '赤5索']);
    expect(tileInfo(17).label).toBe('5万');
    expect(tileInfo(108).label).toBe('东');
    expect(() => tileInfo(136)).toThrow();
  });
  it('理牌不改写权威手牌，摸入牌独立放在末尾', () => {
    const hand = [20, 16, 17, 0];
    expect(orderedHand(hand, 16)).toEqual([0, 17, 20, 16]);
    expect(hand).toEqual([20, 16, 17, 0]);
  });
  it('自风按当前庄位计算，而不是按固定席位号', () => {
    const table = {
      dealer: '2',
      players: ['0', '1', '2', '3'].map((seat) => ({ seat })),
    } as PublicTable;
    expect(['0', '1', '2', '3'].map((seat) => seatWind(table, seat))).toEqual([
      '西',
      '北',
      '东',
      '南',
    ]);
  });
});
describe('动作提交', () => {
  const action: Action = {
    action_id: 'a',
    action_type: 'riichi.discard',
    parameters: { tiles: [17] },
  };
  const riichi: Action = {
    action_id: 'r',
    action_type: 'riichi.riichi_discard',
    parameters: { tiles: [16] },
  };
  const room = { id: 'room', session_id: 'session' } as Room;
  const view = {
    session_id: 'session',
    observation: { public: { decision_id: 'window' }, actions: [action] },
  } as View;
  it('局域网 HTTP 无 randomUUID 时动作请求仍有独立幂等编号', () => {
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) });
    try {
      const first = actionCommand(room, view, action);
      const second = actionCommand(room, view, action);
      expect(first.request_id).toMatch(/^[0-9a-f]{32}$/);
      expect(first.request_id).not.toBe(second.request_id);
    } finally {
      vi.unstubAllGlobals();
    }
  });
  it('相同牌面的不同实体只能选择服务端允许的那个', () => {
    expect(discardOption([action, riichi], 16, false)).toBeUndefined();
    expect(discardOption([action, riichi], 16, true)).toBe(riichi);
    expect(discardOption([action, riichi], 17, false)).toBe(action);
  });
  it('提交原动作和原参数，禁止旧窗口与旧场次选择', () => {
    expect(actionCommand(room, view, action)).toMatchObject({
      room_id: 'room',
      session_id: 'session',
      decision_id: 'window',
      action_id: 'a',
      parameters: { tiles: [17] },
    });
    expect(() => actionCommand(room, view, riichi)).toThrow();
    expect(() => actionCommand({ ...room, session_id: 'new' }, view, action)).toThrow();
  });
});

describe('鸣牌选项牌型', () => {
  const players: PublicTable['players'] = ['0', '1', '2', '3'].map((seat) => ({
    seat,
    points: 25000,
    hand_count: 13,
    melds: [],
    discards: [],
    riichi: false,
    double_riichi: false,
  }));
  players[0].melds = [{ Meld: { Kind: 'pon', Tiles: [17, 18, 19] }, From: 1, Discard: 0 }];
  players[1].discards = [{ Tile: 19, Called: false, Declaration: false }];
  const table: PublicTable = {
    hand_id: 'hand',
    hand_number: 0,
    dealer: '0',
    turn: '1',
    phase: 'response',
    honba: 0,
    riichi_sticks: 0,
    remaining: 60,
    indicators: [],
    indicator_positions: [],
    players,
  };
  it('两玩法按实体识别他家弃牌，加杠沿用原碰牌来源，暗杠没有他家牌', () => {
    for (const engine of ['riichi', 'leping']) {
      for (const kind of ['chi', 'pon', 'minkan', 'kakan']) {
        const action: Action = {
          action_id: kind,
          action_type: `${engine}.${kind}`,
          parameters:
            engine === 'leping' ? { Tiles: [16], Meld: 0 } : { tiles: [16], meld_index: 0 },
        };
        expect(actionExternalTile(action, table, '0')).toBe(19);
        expect(
          actionTiles(action, table, '0').filter(
            (tile) => tile === actionExternalTile(action, table, '0'),
          ),
        ).toEqual([19]);
      }
      expect(
        actionExternalTile({ action_id: 'closed', action_type: `${engine}.ankan` }, table, '0'),
      ).toBeUndefined();
    }
    const withoutSource = {
      ...table,
      players: table.players.map((player) => ({ ...player, discards: [] })),
    };
    expect(
      actionExternalTile({ action_id: 'added', action_type: 'riichi.kakan' }, withoutSource, '0'),
    ).toBeUndefined();
  });
  it('明杠展示包括被鸣牌的四张实体，不改写提交参数', () => {
    const option: Action = {
      action_id: 'kan',
      action_type: 'riichi.minkan',
      parameters: { tiles: [16, 17, 18] },
    };
    expect(actionTiles(option, table, '0')).toEqual([16, 17, 18, 19]);
    expect(option.parameters!.tiles).toEqual([16, 17, 18]);
  });
  it('吃碰展示完整三张，加杠补齐已有碰牌', () => {
    expect(
      actionTiles(
        { action_id: 'pon', action_type: 'riichi.pon', parameters: { tiles: [16, 17] } },
        table,
        '0',
      ),
    ).toEqual([16, 17, 19]);
    expect(
      actionTiles(
        { action_id: 'chi', action_type: 'riichi.chi', parameters: { tiles: [12, 20] } },
        table,
        '0',
      ),
    ).toEqual([12, 19, 20]);
    expect(
      actionTiles(
        {
          action_id: 'added',
          action_type: 'riichi.kakan',
          parameters: { tiles: [16], meld_index: 0 },
        },
        table,
        '0',
      ),
    ).toEqual([16, 17, 18, 19]);
    expect(table.players[0].melds![0].Meld.Tiles).toEqual([17, 18, 19]);
  });
});

it('相同吃法合并实体副本，仅赤五差异分别保留，乐平五牌均按普通牌合并', () => {
  const table = { turn: '1', players: [{ seat: '1', discards: [{ Tile: 20 }] }] } as PublicTable;
  const options: Action[] = [
    { action_id: 'normal-a', action_type: 'riichi.chi', parameters: { tiles: [12, 17] } },
    { action_id: 'normal-b', action_type: 'riichi.chi', parameters: { tiles: [13, 18] } },
    { action_id: 'red', action_type: 'riichi.chi', parameters: { tiles: [12, 16] } },
    { action_id: 'other-shape', action_type: 'riichi.chi', parameters: { tiles: [17, 24] } },
  ];
  const before = JSON.stringify(options);
  expect(mergeChiOptions(options, table, '0')).toEqual([options[0], options[2], options[3]]);
  expect(mergeChiOptions(options, table, '0')[0]).toBe(options[0]);
  expect(JSON.stringify(options)).toBe(before);
  table.leping = {
    limit: 16,
    bonus: 28,
    dice: [
      [1, 1],
      [1, 1],
    ],
    paymentCap: 40,
  };
  expect(mergeChiOptions(options, table, '0')).toEqual([options[0], options[3]]);
});
