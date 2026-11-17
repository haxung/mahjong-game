import type { FinalStanding } from './FinalScores';
import { confirmedMeldSound, discardSound, type Sound } from './audio';
import { trackDiscard, type DiscardFrame } from './discard';
import type { Member, Room, View, HandResult } from './types';
import type { RiichiWireView, WireSnapshot } from './observation';
import type { LepingWireView, LepingResult } from './leping';
import { projectSnapshot, lepingReasons } from './leping';
import { scoreYakuNames } from './labels';
import { lepingPatterns } from './leping';
import { memberName, reasonNames, tileInfo } from './game';

export interface ReplayRecord {
  id: string;
  status: string;
  steps: number;
  review_available: boolean;
  result?: FinalStanding[] | { reason?: string; ranking?: FinalStanding[] };
  verification_policy?: string;
  binding: NonNullable<Room['binding']>;
}
export function replayFinalScores(record: ReplayRecord): FinalStanding[] {
  if (record.status !== 'ended') return [];
  const result = record.result;
  const rows =
    record.binding.descriptor.engine_id === 'leping'
      ? Array.isArray(result)
        ? result
        : []
      : !Array.isArray(result)
        ? (result?.ranking ?? [])
        : [];
  if (
    rows.length !== 4 ||
    new Set(rows.map((row) => row.seat)).size !== 4 ||
    rows.some(
      (row) =>
        !Number.isInteger(row.rank) ||
        row.rank < 1 ||
        row.rank > 4 ||
        !Number.isFinite(row.points) ||
        (row.result_hundredths !== undefined && !Number.isInteger(row.result_hundredths)),
    )
  )
    return [];
  return rows;
}

export interface ReplayFrame {
  step: number;
  session_step: number;
  revision: number;
  views: {
    seat: string;
    observation: RiichiWireView['observation'] | LepingWireView['observation'];
  }[];
}
export interface ReplayHand {
  hand_id: string;
  number: number;
  progress: {
    hand_id: string;
    dealer_seat?: string;
    round_label?: string;
    details?: { hand_number?: number; honba?: number };
  };
  status: 'completed' | 'in_progress' | 'paused' | 'interrupted';
  start_step: number;
  end_step: number;
  steps: number;
  changes: Record<string, number>;
  result?: Omit<Partial<HandResult>, 'scores'> & {
    reason: string;
    transfers?: LepingResult['transfers'];
    scores?: HandResult['scores'] | LepingResult['scores'];
  };
}
export interface ReplayHandList {
  session_id: string;
  binding: ReplayRecord['binding'];
  members: Member[];
  review_available: boolean;
  hands: ReplayHand[];
}
export function replayHandTitle(hand: ReplayHand, engine: string): string {
  const number = hand.progress.details?.hand_number;
  return engine === 'riichi' && number !== undefined
    ? `${number < 4 ? '东' : '南'}${(number % 4) + 1}局 · ${hand.progress.details?.honba ?? 0} 本场`
    : `第 ${hand.number} 局`;
}
export function replayHandResult(hand: ReplayHand, catalog: ReplayHandList): string {
  if (!hand.result)
    return {
      in_progress: '尚未结算',
      paused: '已暂停',
      interrupted: '已中止',
      completed: '已结算',
    }[hand.status];
  const names = (hand.result.winners ?? []).map((seat) => {
    const member = catalog.members.find((member) => member.seat === seat);
    return member ? memberName(member) : seat;
  });
  const reasons = catalog.binding.descriptor.engine_id === 'leping' ? lepingReasons : reasonNames;
  return `${reasons[hand.result.reason] ?? hand.result.reason}${names.length ? ' · ' + names.join('、') : ''}`;
}
export function replayHandScores(hand: ReplayHand, catalog: ReplayHandList): string[] {
  const result = hand.result;
  if (!result) return [];
  return (result.winners ?? []).map((seat, index) => {
    const member = catalog.members.find((member) => member.seat === seat);
    const name = member ? memberName(member) : seat;
    if (catalog.binding.descriptor.engine_id === 'leping') {
      const score = (result.scores as LepingResult['scores'])?.[index];
      const gain = (result.transfers ?? []).reduce(
        (sum, line) =>
          sum +
          (line.to_account === seat ? line.amount : 0) -
          (line.from_account === seat ? line.amount : 0),
        0,
      );
      const patterns =
        score?.patterns
          ?.map((pattern) => `${lepingPatterns[pattern.name] ?? pattern.name} ${pattern.base}分`)
          .join(' · ') ||
        (['reward', 'exhaustive_reward'].includes(result.reason) ? '四宝讨赏' : '无牌型记录');
      return `${name}：得分 ${gain >= 0 ? '+' : ''}${gain} 分 · ${patterns}`;
    }
    const score = (result.scores as HandResult['scores'])?.[index];
    const gain =
      result.settlement?.balances?.find((balance) => balance.account === seat)?.change ??
      hand.changes[seat] ??
      0;
    const points =
      result.reason === 'nagashi'
        ? '满贯'
        : score?.Yakuman
          ? `${score.Yakuman}倍役满`
          : score
            ? `${score.Han}番 ${score.Fu}符`
            : '';
    const patterns = score ? scoreYakuNames(score).join(' · ') : '';
    return `${name}：得分 ${gain >= 0 ? '+' : ''}${gain} 点 · ${points}${patterns ? ' · ' + patterns : ''}`;
  });
}
export interface ReplayPage {
  session_id: string;
  hand_id: string;
  start_step: number;
  session_steps: number;
  steps: number;
  from: number;
  mode: 'all' | 'self';
  members: Member[];
  binding: NonNullable<Room['binding']>;
  frames: ReplayFrame[];
}
export function replayTileSounds(before: ReplayFrame | undefined, frame: ReplayFrame): Sound[] {
  if (!before || frame.step !== before.step + 1) return [];
  const old = before.views[0]?.observation.public;
  const table = frame.views[0]?.observation.public;
  if (!old || !table || old.hand_id !== table.hand_id) return [];
  if (table.result && !old.result) return [table.result.winners?.length ? 'win' : 'draw-game'];
  if (table.result || old.result) return [];
  const deltas = table.players.map((player) => {
    const prior = old.players.find((row) => row.seat === player.seat)?.discards ?? [];
    const current = player.discards ?? [];
    return prior.every((tile, index) => current[index]?.Tile === tile.Tile)
      ? current.length - prior.length
      : -1;
  });
  if (deltas.some((delta) => delta < 0) || deltas.reduce((sum, delta) => sum + delta, 0) > 1)
    return [];
  const sounds: Sound[] = [];
  const meldSound = confirmedMeldSound(old, table);
  if (meldSound) sounds.push(meldSound);
  const discarded = deltas.indexOf(1);
  if (discarded >= 0) sounds.push(discardSound);
  if (
    old.remaining - table.remaining === 1 &&
    table.players.some((player) => {
      const prior = old.players.find((row) => row.seat === player.seat);
      return prior && player.hand_count === prior.hand_count + 1;
    })
  )
    sounds.push(table.remaining % 2 ? 'tile-draw-1' : 'tile-draw-2');
  return sounds;
}

// Only a contiguous cached prefix can establish the last discard at this frame.
export function replayDiscard(frames: ReadonlyMap<number, ReplayFrame>, step: number) {
  let start = step;
  while (frames.has(start - 1)) start--;
  let previous: DiscardFrame | undefined;
  for (let index = start; index <= step; index++) {
    const table = frames.get(index)?.views[0]?.observation.public;
    if (!table || !Array.isArray(table.players)) return undefined;
    previous = trackDiscard(previous, table);
  }
  return previous?.latest;
}

export function replayView(page: ReplayPage, frame: ReplayFrame, seat: string, all: boolean) {
  const room: Room = {
    id: `replay-${page.session_id}`,
    session_id: page.session_id,
    host: page.members[0].user,
    kind: 'friend',
    status: 'ended',
    members: page.members,
    binding: page.binding,
  };
  const project = (entry: ReplayFrame['views'][number]) => {
    const member = page.members.find((member) => member.seat === entry.seat)!;
    const wire = {
      rooms: [room],
      views: [
        {
          session_id: page.session_id,
          status: 'replay',
          timers: null,
          observation: entry.observation,
        },
      ],
    } as WireSnapshot;
    const view = projectSnapshot(wire, member.user).views![0];
    return { ...view, observation: { ...view.observation, actions: [] } };
  };
  const entry = frame.views.find((entry) => entry.seat === seat);
  if (!entry) throw new Error('该视角不可用');
  let view = project(entry);
  if (
    !view.observation.public ||
    view.observation.public.hand_id !== page.hand_id ||
    view.observation.public.players?.length !== 4 ||
    !Array.isArray(view.observation.private?.hand)
  )
    throw new Error('该玩法或回放牌局格式暂不支持');
  const drawn: Record<string, number> = { [seat]: view.observation.private?.drawn ?? -1 };
  if (all) {
    const players = new Map<string, View>();
    for (const row of frame.views) {
      const value = project(row);
      players.set(row.seat, value);
      drawn[row.seat] = value.observation.private?.drawn ?? -1;
    }
    view = {
      ...view,
      observation: {
        ...view.observation,
        public: {
          ...view.observation.public!,
          players: view.observation.public!.players.map((player) => {
            const own = players.get(player.seat);
            if (!own) return player;
            return {
              ...player,
              hand: player.hand ?? own.observation.private?.hand,
              melds: own.observation.public!.players.find((row) => row.seat === player.seat)!.melds,
            };
          }),
        },
      },
    };
  }
  const result = view.observation.public!.result;
  const winning = result?.winning_tile;
  if (
    winning !== undefined &&
    result?.winners?.length &&
    ['ron', 'tsumo', 'rob'].includes(result.reason)
  ) {
    const winners = new Set(result.winners);
    const publicTable = view.observation.public!;
    const players = publicTable.players.map((player) => {
      if (!winners.has(player.seat)) return player;
      const cards =
        player.hand ?? (player.seat === seat ? view.observation.private?.hand : undefined);
      if (!cards) return player;
      const hand = cards.includes(winning) ? [...cards] : [...cards, winning];
      drawn[player.seat] = winning;
      return { ...player, hand, hand_count: hand.length };
    });
    const own = players.find((player) => player.seat === seat);
    view = {
      ...view,
      observation: {
        ...view.observation,
        public: { ...publicTable, players },
        private:
          winners.has(seat) && own?.hand
            ? { ...view.observation.private!, hand: own.hand, drawn: winning }
            : view.observation.private,
      },
    };
  }
  return { room, view, drawn, user: page.members.find((member) => member.seat === seat)!.user };
}

export function replayCue(page: ReplayPage, frame: ReplayFrame, previous?: ReplayFrame): string {
  const current = replayView(page, frame, frame.views[0].seat, true);
  const table = current.view.observation.public!;
  if (!previous) return frame.step === 0 ? '配牌' : `第 ${frame.step + 1} 步`;
  const old = replayView(page, previous, previous.views[0].seat, true);
  const before = old.view.observation.public!;
  if (table.hand_id !== before.hand_id) return '新一局配牌';
  const name = (seat: string) => memberName(page.members.find((member) => member.seat === seat)!);
  const label = (id: number) => tileInfo(id, !table.leping).label;
  if (table.result?.hand_id !== before.result?.hand_id && table.result)
    return `本局结算 · ${(table.leping ? lepingReasons : reasonNames)[table.result.reason] ?? table.result.reason}`;
  for (const player of table.players) {
    const prior = before.players.find((row) => row.seat === player.seat)!;
    if ((player.discards?.length ?? 0) > (prior.discards?.length ?? 0)) {
      const tile = player.discards!.at(-1)!.Tile;
      const drawn = old.drawn[player.seat];
      return `${name(player.seat)} · ${drawn === undefined || drawn < 0 ? '出牌' : drawn === tile ? '摸切' : '手切'} ${label(tile)}`;
    }
    if (JSON.stringify(player.melds) !== JSON.stringify(prior.melds))
      return `${name(player.seat)} · 吃碰杠`;
    if (current.drawn[player.seat] >= 0 && current.drawn[player.seat] !== old.drawn[player.seat])
      return `${name(player.seat)} · 摸牌 ${label(current.drawn[player.seat])}`;
    if (player.riichi && !prior.riichi) return `${name(player.seat)} · 立直成立`;
  }
  return '响应处理';
}
