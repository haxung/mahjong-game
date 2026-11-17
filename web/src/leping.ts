import { decodeDiscardWaits, decodeTileTypes, projectRiichi } from './observation';
import type { RiichiWireView, WireSnapshot } from './observation';
import type { Action, Meld, PublicTable, Room, Snapshot, View } from './types';

export interface LepingMeld {
  kind: string;
  tiles: number[] | null;
  from: number;
  discard: number;
}
export interface LepingResult {
  hand_id: string;
  reason: string;
  winners: string[] | null;
  source?: string;
  tile?: number;
  transfers: { from_account: string; to_account: string; amount: number }[] | null;
  scores?:
    | { natural: boolean; patterns: { name: string; base: number; dealer: boolean }[] | null }[]
    | null;
  ledger_batches: string[];
}
export interface LepingTable {
  hand_id: string;
  decision_id?: string;
  dealer: string;
  turn: string;
  hand_number: number;
  limit: number;
  phase: string;
  remaining: number;
  indicator: number;
  bonus: number;
  dice: [[number, number], [number, number]];
  payment_cap: number;
  players: {
    seat: string;
    points: number;
    hand_count: number;
    hand?: number[];
    melds: LepingMeld[] | null;
    discards: { Tile: number; Called: boolean }[] | null;
    bonus_discards: number;
  }[];
  result?: LepingResult;
  final?: { seat: string; rank: number; points: number }[];
}
export interface LepingPrivate {
  waits?: string | null;
  discard_waits?: Record<string, string> | null;
  tenpai: boolean;
  hand: number[] | null;
  drawn: number;
  melds: LepingMeld[] | null;
  blocked: boolean;
  missed_pon: boolean[];
  missed_win: boolean[];
}
export interface LepingWireView {
  session_id: string;
  status: string;
  observation: {
    version: 'leping/v1.0.0';
    public: LepingTable;
    private?: LepingPrivate;
    actions?: Action[] | null;
  };
  timers: View['timers'];
}
const meldKinds: Record<string, string> = {
  ankan: 'closed_kan',
  minkan: 'open_kan',
  kakan: 'added_kan',
};
function displayMeld(meld: LepingMeld): Meld {
  return {
    Meld: { Kind: meldKinds[meld.kind] ?? meld.kind, Tiles: meld.tiles ?? [] },
    From: meld.from,
    Discard: meld.discard,
    hidden: meld.kind === 'ankan' && meld.tiles === null,
  };
}
// Normalize presentation only: authoritative option IDs, parameters, tile IDs and seat order stay intact.
export function projectLeping(view: LepingWireView, room: Room | undefined, user: string): View {
  const table = view.observation.public;
  if (!table || !Array.isArray(table.players))
    return {
      ...view,
      observation: { version: view.observation.version, actions: view.observation.actions },
    };
  const own = room?.members.find((member) => member.user === user)?.seat;
  const privateView = view.observation.private;
  const display: PublicTable = {
    hand_id: table.hand_id,
    hand_number: table.hand_number,
    dealer: table.dealer,
    turn: table.turn,
    phase: table.phase,
    remaining: table.remaining,
    decision_id: table.decision_id,
    honba: 0,
    riichi_sticks: 0,
    indicators: [table.indicator],
    players: table.players.map((player) => ({
      seat: player.seat,
      points: player.points,
      hand_count: player.hand_count,
      hand: player.hand,
      riichi: false,
      double_riichi: false,
      bonus_discards: player.bonus_discards,
      discards: player.discards?.map((discard) => ({ ...discard, Declaration: false })) ?? null,
      melds:
        (player.seat === own && privateView ? privateView.melds : player.melds)?.map(displayMeld) ??
        null,
    })),
    result: table.result
      ? {
          hand_id: table.result.hand_id,
          reason: table.result.reason,
          winners: table.result.winners,
          scores: [],
          winning_tile: table.result.tile,
        }
      : undefined,
    final: table.final,
    leping: {
      limit: table.limit,
      bonus: table.bonus,
      dice: table.dice,
      paymentCap: table.payment_cap,
      result: table.result,
    },
  };
  return {
    ...view,
    observation: {
      version: view.observation.version,
      public: display,
      private: privateView
        ? {
            hand: privateView.hand,
            drawn: privateView.drawn,
            tenpai: privateView.tenpai,
            waits: decodeTileTypes(privateView.waits),
            discard_waits: decodeDiscardWaits(privateView.discard_waits),
            leping: privateView,
          }
        : undefined,
      actions: view.observation.actions,
    },
  };
}
export function projectSnapshot(snapshot: WireSnapshot, user: string): Snapshot {
  return {
    ...snapshot,
    views: snapshot.views?.map((view) => {
      switch (view.observation.version) {
        case 'leping/v1.0.0':
          return projectLeping(
            view as LepingWireView,
            snapshot.rooms?.find((room) => room.session_id === view.session_id),
            user,
          );
        case 'riichi/v1.0.0':
          return projectRiichi(view as RiichiWireView);
        default:
          throw new Error('不支持的牌桌视图版本');
      }
    }),
  };
}
export const lepingReasons: Record<string, string> = {
  tsumo: '自摸',
  ron: '点炮和牌',
  rob: '抢杠和牌',
  reward: '四宝讨赏',
  exhaustive_reward: '流局四宝自动讨赏',
  exhaustive: '普通流局',
  four_identical: '首圈四张同牌流局',
  three_indicators: '首圈三张指示牌流局',
};
export const lepingPatterns: Record<string, string> = {
  plain: '平和',
  half_flush: '混一色',
  full_flush: '清一色',
  all_honors: '字一色',
  all_triplets: '碰碰和',
  seven_pairs: '七对',
  unconnected: '十三烂',
  seven_honors: '七字全',
  kan_win: '杠开',
  rob_kan: '抢杠',
  heaven: '天和',
  earth: '地和',
};
