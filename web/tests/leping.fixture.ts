import type { LepingWireView } from '../src/leping';
import type { Room } from '../src/types';

export function lepingRoom(): Room {
  return {
    id: 'leping-room',
    host: 'you',
    status: 'running',
    session_id: 'leping-session',
    kind: 'friend',
    join_code: '071628',
    binding: {
      descriptor: { engine_id: 'leping' },
      rules: { normalized_config: { hands: 16, payment_cap: 40 } },
    },
    members: ['you', 'right', 'opposite', 'left'].map((user, index) => ({
      user,
      seat: String(index),
      ready: true,
    })),
  };
}
export function lepingView(): LepingWireView {
  return {
    session_id: 'leping-session',
    status: 'running',
    timers: [],
    observation: {
      version: 'leping/v1.0.0',
      public: {
        hand_id: 'leping-hand1',
        decision_id: 'l1',
        dealer: '0',
        turn: '0',
        hand_number: 1,
        limit: 16,
        phase: 'turn',
        remaining: 49,
        indicator: 108,
        bonus: 28,
        dice: [
          [2, 2],
          [1, 3],
        ],
        payment_cap: 40,
        players: ['0', '1', '2', '3'].map((seat) => ({
          seat,
          points: 0,
          hand_count: seat === '0' ? 14 : seat === '1' ? 10 : 13,
          melds: seat === '1' ? [{ kind: 'ankan', tiles: null, from: -1, discard: -1 }] : [],
          discards: [],
          bonus_discards: seat === '2' ? 2 : 0,
        })),
      },
      private: {
        tenpai: false,
        hand: [16, 20, 24, 36, 40, 44, 72, 76, 80, 108, 112, 116, 120, 124],
        drawn: 124,
        melds: [],
        blocked: false,
        missed_pon: Array(34).fill(false),
        missed_win: Array(34).fill(false),
      },
      actions: [
        {
          action_id: 'discard124',
          action_type: 'leping.discard',
          parameters: { Kind: 'discard', Tiles: [124], Meld: 0 },
        },
      ],
    },
  };
}
