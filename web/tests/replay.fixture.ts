import type { ReplayFrame, ReplayPage, ReplayHandList } from '../src/replay';
import type { PublicTable } from '../src/types';

export function replayFixture(): ReplayPage {
  const members = ['you', 'right', 'opposite', 'left'].map((user, index) => ({
    user,
    seat: String(index),
    ready: true,
  }));
  const publicTable: PublicTable = {
    hand_id: 'review-hand',
    decision_id: 'review-window',
    hand_number: 0,
    dealer: '0',
    turn: '0',
    phase: 'turn',
    honba: 0,
    riichi_sticks: 0,
    remaining: 69,
    indicators: [124],
    indicator_positions: [0],
    players: members.map((member) => ({
      seat: member.seat,
      points: 25000,
      hand_count: 13,
      melds: [],
      discards: [],
      riichi: false,
      double_riichi: false,
    })),
  };
  publicTable.players[0].melds = [
    { Meld: { Kind: 'pon', Tiles: [16, 17, 18] }, From: 3, Discard: 0 },
  ];
  publicTable.players[3].discards = [{ Tile: 16, Called: true, Declaration: false }];
  const frame = (step: number): ReplayFrame => {
    const table = structuredClone(publicTable);
    if (step) {
      table.turn = '1';
      table.remaining = 68;
      table.players[0].discards = [{ Tile: 13, Called: false, Declaration: false }];
      table.result = {
        hand_id: table.hand_id,
        reason: 'ron',
        winners: ['1'],
        winning_tile: 13,
        scores: [
          { Han: 3, Fu: 40, Yakuman: 0, Dora: 0, Yaku: [{ Name: 'riichi', Han: 1, Yakuman: 0 }] },
        ],
      };
    }
    return {
      step,
      session_step: step,
      revision: step + 1,
      views: members.map((member, index) => {
        const drawn = step === 0 && index === 0 ? 13 : -1;
        const hand = Array.from({ length: index === 0 ? 10 : 13 }, (_, i) => index * 32 + i);
        if (drawn >= 0) hand.push(drawn);
        table.players[index].hand_count = hand.length;
        if (step && index === 1) {
          table.players[index].hand = [...hand, 13];
          table.players[index].hand_count++;
        }
        return {
          seat: member.seat,
          observation: {
            version: 'riichi/v1.0.0',
            public: table,
            private: {
              hand,
              drawn,
              tenpai: false,
              waits: null,
              discard_waits: null,
              furiten: { discard: false, temporary: false, riichi: false, tiles: null },
            },
            actions: [
              {
                action_id: 'untrusted',
                action_type: 'riichi.discard',
                parameters: { tiles: [hand[0]] },
              },
            ],
          },
        };
      }),
    };
  };
  return {
    session_id: 'review-session',
    hand_id: 'review-hand',
    start_step: 0,
    session_steps: 5,
    steps: 2,
    from: 0,
    mode: 'all',
    members,
    binding: { descriptor: { engine_id: 'riichi' }, rules: { normalized_config: {} } },
    frames: [frame(0), frame(1)],
  };
}

export function replayHandFixture(): ReplayHandList {
  const page = replayFixture();
  return {
    session_id: page.session_id,
    binding: page.binding,
    members: page.members,
    review_available: true,
    hands: [
      {
        hand_id: page.hand_id,
        number: 1,
        progress: {
          hand_id: page.hand_id,
          dealer_seat: '0',
          details: { hand_number: 0, honba: 0 },
        },
        status: 'completed',
        start_step: 0,
        end_step: 1,
        steps: 2,
        changes: { '0': -1000, pool: 1000 },
        result: {
          reason: 'ron',
          winners: ['1'],
          scores: [
            { Han: 3, Fu: 40, Yakuman: 0, Dora: 0, Yaku: [{ Name: 'riichi', Han: 1, Yakuman: 0 }] },
          ],
        },
      },
      {
        hand_id: 'review-hand-2',
        number: 2,
        progress: {
          hand_id: 'review-hand-2',
          dealer_seat: '0',
          details: { hand_number: 0, honba: 1 },
        },
        status: 'interrupted',
        start_step: 3,
        end_step: 4,
        steps: 2,
        changes: {},
      },
    ],
  };
}
