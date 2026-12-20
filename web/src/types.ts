import type { LepingPrivate, LepingResult } from './leping';
export interface Action {
  action_id: string;
  action_type: string;
  parameters?: {
    tiles?: number[];
    meld_index?: number;
    Kind?: string;
    Tiles?: number[] | null;
    Meld?: number;
  };
}
export interface Member {
  name?: string;
  bot?: string;
  user: string;
  seat: string;
  ready: boolean;
}
export interface Continuation {
  id: string;
  deadline: string;
  confirmed: Record<string, boolean>;
}
export interface RoomPreview {
  room_id: string;
  join_code: string;
  host: string;
  count: number;
  capacity: number;
  status: string;
  joinable: boolean;
}
export interface Room {
  seat_swap?: { id: string; from: string; to: string };
  binding?: {
    descriptor: { engine_id: string };
    rules: { normalized_config: { hands?: number; payment_cap?: number } };
  };
  continuation?: Continuation;
  id: string;
  host: string;
  members: Member[];
  status: string;
  session_id?: string;
  kind: 'friend' | 'match';
  join_code?: string;
  votes?: Record<string, boolean>;
  dissolution?: { required: number; electorate: string[]; presence_epoch?: string };
}
export interface Meld {
  hidden?: boolean;
  Meld: { Kind: string; Tiles: number[] };
  From: number;
  Discard: number;
}
export interface Player {
  seat: string;
  points: number;
  hand_count: number;
  hand?: number[] | null;
  melds: Meld[] | null;
  discards: { Tile: number; Called: boolean; Declaration: boolean }[] | null;
  riichi: boolean;
  double_riichi: boolean;
  bonus_discards?: number;
}
export interface Settlement {
  version: string;
  balances: { account: string; before: number; change: number; after: number }[] | null;
  lines:
    | {
        from: string;
        to: string;
        amount: number;
        base: number;
        honba: number;
        deposits: number;
        reason: string;
      }[]
    | null;
}
export interface Score {
  Han: number;
  Fu: number;
  Yakuman: number;
  Dora: number;
  Yaku: { Name: string; Han: number; Yakuman: number }[] | null;
  breakdown?: {
    version: string;
    shape?: { groups: { kind: string; tile: number; open: boolean }[] | null };
    fu: {
      raw: number;
      rounding: number;
      total: number;
      items: { kind: string; fu: number }[] | null;
    };
    bonus: {
      total: number;
      dora: number;
      kan_dora: number;
      ura: number;
      kan_ura: number;
      aka: number;
    };
    points: { base: number; limit: string };
  };
}
export interface HandResult {
  hand_id: string;
  reason: string;
  winners: string[] | null;
  scores: Score[] | null;
  tenpai?: string[] | null;
  winning_tile?: number;
  settlement?: Settlement;
}
export interface PublicTable {
  leping?: {
    limit: number;
    bonus: number;
    dice: [[number, number], [number, number]];
    paymentCap: number;
    result?: LepingResult;
  };
  hand_id: string;
  hand_number: number;
  dealer: string;
  turn: string;
  phase: string;
  honba: number;
  riichi_sticks: number;
  remaining: number;
  decision_id?: string;
  players: Player[];
  indicator_positions?: number[];
  indicators: number[] | null;
  ura_indicators?: number[] | null;
  result?: HandResult;
  final?: { seat: string; rank: number; points: number; result_hundredths?: number }[] | null;
  final_settlement?: Settlement;
  kan_proposal?: { Seat: string; Kind: string; Tile: number };
}
export interface View {
  session_id: string;
  status: string;
  observation: {
    version: string;
    public?: PublicTable;
    private?: {
      hand: number[] | null;
      drawn: number;
      tenpai?: boolean;
      waits?: number[] | null;
      discard_waits?: Record<string, number[]> | null;
      leping?: LepingPrivate;
      furiten?: { discard: boolean; temporary: boolean; riichi: boolean; tiles: number[] | null };
    };
    actions?: Action[] | null;
  };
  timers: { id: string; kind: string; deadline: string }[] | null;
}
export interface Snapshot {
  rooms: Room[] | null;
  views?: View[] | null;
  ticket?: {
    ticket_id: string;
    confirmed: boolean;
    reservation?: string;
    binding?: Room['binding'];
  };
  reservation?: { id: string; deadline: string; users: string[] };
}
export interface Command {
  target_seat?: string;
  target_user?: string;
  swap_id?: string;
  join_code?: string;
  protocol_version: 'v1.0.0';
  request_id: string;
  type: string;
  bot_count?: number;
  room_id?: string;
  session_id?: string;
  engine_id?: string;
  config?: Record<string, number>;
  decision_id?: string;
  action_id?: string;
  parameters?: Action['parameters'];
  ticket_id?: string;
  reservation_id?: string;
  continuation_id?: string;
}
export interface Login {
  token: string;
  user: string;
  expires_at: string;
}
