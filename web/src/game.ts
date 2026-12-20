import type { Action, Command, Member, PublicTable, Room, View } from './types';

const honors = ['Ton', 'Nan', 'Shaa', 'Pei', 'Haku', 'Hatsu', 'Chun'];
const honorLabels = ['东', '南', '西', '北', '白', '发', '中'];
export function tileInfo(id: number, redFives = true): { file: string; label: string } {
  if (!Number.isInteger(id) || id < 0 || id > 135) throw new Error('非法实体牌');
  const kind = Math.floor(id / 4);
  if (kind >= 27) return { file: honors[kind - 27], label: honorLabels[kind - 27] };
  const suit = Math.floor(kind / 9),
    value = (kind % 9) + 1;
  const red = redFives && value === 5 && id % 4 === 0;
  return {
    file: `${['Man', 'Pin', 'Sou'][suit]}${value}${red ? '-Dora' : ''}`,
    label: `${red ? '赤' : ''}${value}${['万', '筒', '索'][suit]}`,
  };
}
// Normalize to screen order: bottom, right, top, left. Leping's wire seats are clockwise.
export function relativeSeatIndex(table: PublicTable, viewer: number, player: number): number {
  return ((table.leping ? viewer - player : player - viewer) + 4) % 4;
}
export function seatWind(table: PublicTable, seat: string): string {
  const dealer = table.players.findIndex((p) => p.seat === table.dealer);
  const index = table.players.findIndex((p) => p.seat === seat);
  return ['东', '南', '西', '北'][(index - dealer + 4) % 4];
}
export function orderedHand(hand: number[], drawn: number): number[] {
  return [...hand].sort((a, b) => (a === drawn ? 1 : b === drawn ? -1 : a - b));
}
export function concealedHandSlot(count: number, slot: number): boolean {
  const extra = count % 3 === 2;
  return slot === 13 ? extra : slot < count - Number(extra);
}
export function actionTileIDs(action: Action): number[] {
  return (
    (action.action_type.startsWith('leping.')
      ? action.parameters?.Tiles
      : action.parameters?.tiles) ?? []
  );
}
export function discardOption(
  actions: Action[],
  tile: number,
  riichi: boolean,
): Action | undefined {
  return actions.find(
    (a) =>
      (riichi
        ? a.action_type === 'riichi.riichi_discard'
        : ['riichi.discard', 'leping.discard'].includes(a.action_type)) &&
      actionTileIDs(a)[0] === tile,
  );
}
function addedMeld(action: Action, table: PublicTable, seat: string | undefined) {
  return table.players.find((player) => player.seat === seat)?.melds?.[
    (action.action_type.startsWith('leping.')
      ? action.parameters?.Meld
      : action.parameters?.meld_index) ?? 0
  ];
}

export function actionExternalTile(
  action: Action,
  table: PublicTable,
  seat: string | undefined,
): number | undefined {
  if (
    [
      'riichi.chi',
      'riichi.pon',
      'riichi.minkan',
      'leping.chi',
      'leping.pon',
      'leping.minkan',
    ].includes(action.action_type)
  ) {
    return table.players.find((player) => player.seat === table.turn)?.discards?.at(-1)?.Tile;
  }
  if (['riichi.kakan', 'leping.kakan'].includes(action.action_type)) {
    const meld = addedMeld(action, table, seat);
    const tile = meld && table.players[meld.From]?.discards?.[meld.Discard]?.Tile;
    return tile !== undefined && meld?.Meld.Tiles.includes(tile) ? tile : undefined;
  }
  return undefined;
}

export function actionTiles(
  action: Action,
  table: PublicTable,
  seat: string | undefined,
): number[] {
  const tiles = [...actionTileIDs(action)];
  if (
    [
      'riichi.chi',
      'riichi.pon',
      'riichi.minkan',
      'leping.chi',
      'leping.pon',
      'leping.minkan',
    ].includes(action.action_type)
  ) {
    const called = actionExternalTile(action, table, seat);
    if (called !== undefined) tiles.push(called);
  } else if (['riichi.kakan', 'leping.kakan'].includes(action.action_type)) {
    const meld = addedMeld(action, table, seat);
    tiles.push(...(meld?.Meld.Tiles ?? []));
  }
  return tiles.sort((a, b) => a - b);
}

export function actionCommand(room: Room, view: View, action: Action): Command {
  if (
    room.session_id !== view.session_id ||
    !view.observation.public?.decision_id ||
    !(view.observation.actions ?? []).some((a) => a.action_id === action.action_id)
  )
    throw new Error('操作窗口已变化');
  return {
    protocol_version: 'v1.0.0',
    request_id: requestID(),
    type: 'game.action',
    room_id: room.id,
    session_id: view.session_id,
    decision_id: view.observation.public.decision_id,
    action_id: action.action_id,
    parameters: action.parameters ?? {},
  };
}
export const actionNames: Record<string, string> = {
  'riichi.discard': '弃牌',
  'riichi.riichi_discard': '立直',
  'riichi.tsumo': '自摸',
  'riichi.ron': '荣和',
  'riichi.chi': '吃',
  'riichi.pon': '碰',
  'riichi.minkan': '明杠',
  'riichi.ankan': '暗杠',
  'riichi.kakan': '加杠',
  'riichi.pass': '过',
  'riichi.kyuushu': '九种九牌',
  'leping.discard': '弃牌',
  'leping.chi': '吃',
  'leping.pon': '碰',
  'leping.minkan': '明杠',
  'leping.ankan': '暗杠',
  'leping.kakan': '加杠',
  'leping.tsumo': '自摸／杠开',
  'leping.ron': '和牌',
  'leping.reward': '四宝讨赏',
  'leping.pass': '过',
};
export const reasonNames: Record<string, string> = {
  ron: '荣和',
  tsumo: '自摸',
  exhaustive: '荒牌流局',
  nagashi: '流局满贯',
  kyuushu: '九种九牌',
  four_winds: '四风连打',
  four_riichi: '四家立直',
  four_kans: '四杠散了',
};
export const errors: Record<string, string> = {
  UNAUTHENTICATED: '登录已失效，请重新登录',
  INVALID_PARAMETERS: '输入格式不正确，请检查昵称、房间号或玩法配置',
  REQUEST_CONFLICT: '请求编号冲突，请重新同步后再操作',
  ROOM_NOT_FOUND: '房间不存在或房间号已失效',
  ROOM_CODE_UNAVAILABLE: '暂时无法分配房间号，请稍后重试',
  ROOM_FULL: '房间已满',
  ALREADY_OCCUPIED: '你已在房间或匹配队列中',
  INVALID_STATE: '当前状态不允许此操作',
  ILLEGAL_ACTION: '操作已失效，请根据最新牌桌选择',
  STALE_WINDOW: '操作窗口已结束',
  STALE_SWAP: '座位或换位申请已变化，请重新选择',
  STALE_SESSION: '场次已变化',
  STALE_TICKET: '匹配票据已失效',
  STALE_RESERVATION: '匹配预留已失效',
  STALE_CONTINUATION: '结算已结束，请根据最新局面继续',
  DEADLINE_EXCEEDED: '操作已超时',
  REPLAY_NOT_AVAILABLE: '明牌回放仅在整场结束或解散后开放',
  FORBIDDEN: '没有操作权限',
  RATE_LIMITED: '操作过于频繁，请稍后再试',
  BOT_UNSUPPORTED: '当前玩法未提供机器人',
  INVALID_BOT_POLICY: '机器人策略不可用',
  SERVICE_UNAVAILABLE: '服务暂时不可用',
  VERSION_UNSUPPORTED: '客户端与服务端版本不兼容',
  CORRUPT_STATE: '场次状态异常，请联系维护者',
  ENGINE_INVARIANT_BROKEN: '引擎状态异常，请联系维护者',
};

export function memberName(member: Member): string {
  return member.bot ? member.name || `机器人 ${Number(member.seat) + 1}` : member.user;
}

export function autoWinEligible(room: Room, view: View, user: string): boolean {
  const table = view.observation.public;
  const seat = room.members?.find((member) => member.user === user)?.seat;
  if (view.observation.version === 'leping/v1.0.0')
    return (
      view.status === 'running' &&
      room.status === 'running' &&
      seat !== undefined &&
      !!view.observation.private?.leping &&
      !!view.observation.private.tenpai &&
      !!table &&
      ['turn', 'response', 'kan_choice'].includes(table.phase)
    );
  return (
    view.status === 'running' &&
    room.status === 'running' &&
    view.observation.version === 'riichi/v1.0.0' &&
    !!table &&
    ['turn', 'response'].includes(table.phase) &&
    (!!view.observation.private?.tenpai ||
      !!table.players?.find((player) => player.seat === seat)?.riichi)
  );
}
export function autoWinAction(view: View): Action | undefined {
  const actions = view.observation.actions ?? [];
  if (view.observation.version === 'leping/v1.0.0') {
    const win = actions.find((action) =>
      ['leping.tsumo', 'leping.ron'].includes(action.action_type),
    );
    if (win) return win;
    if (['response', 'kan_choice'].includes(view.observation.public?.phase ?? ''))
      return actions.find((action) => action.action_type === 'leping.pass');
    const drawn = view.observation.private?.drawn;
    return actions.find(
      (action) =>
        action.action_type === 'leping.discard' &&
        drawn !== undefined &&
        drawn >= 0 &&
        actionTileIDs(action).length === 1 &&
        actionTileIDs(action)[0] === drawn,
    );
  }
  const win = actions.find((action) => ['riichi.tsumo', 'riichi.ron'].includes(action.action_type));
  if (win) return win;
  if (view.observation.public?.phase === 'response')
    return actions.find((action) => action.action_type === 'riichi.pass');
  const drawn = view.observation.private?.drawn;
  return actions.find(
    (action) =>
      action.action_type === 'riichi.discard' &&
      drawn !== undefined &&
      drawn >= 0 &&
      action.parameters?.tiles?.length === 1 &&
      action.parameters.tiles[0] === drawn,
  );
}
export function furitenReasons(view: View): string[] {
  const flags = view.observation.private?.furiten;
  return [
    flags?.discard ? '弃牌振听' : '',
    flags?.temporary ? '同巡振听' : '',
    flags?.riichi ? '立直振听' : '',
  ].filter(Boolean);
}

export function requestID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

// Physical copies share one visible chi option; red fives remain distinct.
export function mergeChiOptions(
  actions: Action[],
  table: PublicTable,
  seat: string | undefined,
): Action[] {
  const seen = new Set<string>();
  return actions.filter((action) => {
    const key = actionTiles(action, table, seat)
      .map((tile) => tileInfo(tile, !table.leping).file)
      .sort()
      .join('/');
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}
