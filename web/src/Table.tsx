import { tableSizing } from './tableSizing';
import { winParticipants, completeWinningHand } from './winMoment';
import { doraTypes, unseenTileCounts } from './visibility';
import { trackDiscard, type DiscardMarker } from './discard';
import {
  type CSSProperties,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import type { Action, Player, PublicTable, Room, View } from './types';
import {
  memberName,
  relativeSeatIndex,
  autoWinEligible,
  furitenReasons,
  actionNames,
  actionTiles,
  actionExternalTile,
  mergeChiOptions,
  discardOption,
  orderedHand,
  concealedHandSlot,
  seatWind,
  tileInfo,
} from './game';
import { Tile, TileTheme } from './Tile';
import { DoraWall } from './DoraWall';

function Melds({
  player,
  table,
  showAll = false,
}: {
  player: Player;
  table: PublicTable;
  showAll?: boolean;
}) {
  return (
    <div className="melds">
      {(player.melds ?? []).map((meld, index) => {
        const source = table.players[meld.From]?.discards?.[meld.Discard]?.Tile;
        const tiles = [...meld.Meld.Tiles].sort((a, b) => a - b);
        const relative = relativeSeatIndex(table, table.players.indexOf(player), meld.From);
        const calledPosition = relative === 3 ? 0 : relative === 2 ? 1 : 2;
        if (source !== undefined && tiles.includes(source)) {
          tiles.splice(tiles.indexOf(source), 1);
          tiles.splice(Math.min(calledPosition, tiles.length), 0, source);
        }
        return (
          <span
            className="meld"
            key={index}
            title={`${meld.Meld.Kind} ${meld.From < 0 ? '暗杠' : `来自${table.players[meld.From]?.seat}席`}`}
          >
            {meld.hidden
              ? Array.from({ length: 4 }, (_, i) => <Tile back key={i} />)
              : tiles.map((tile, i) => (
                  <span key={tile} className={tile === source ? 'called-tile' : ''}>
                    <Tile
                      id={tile}
                      back={!showAll && meld.Meld.Kind === 'closed_kan' && (i === 0 || i === 3)}
                    />
                  </span>
                ))}
          </span>
        );
      })}
    </div>
  );
}
export function Table({
  room,
  view,
  user,
  enabled,
  onAction,
  autoWin,
  onAutoWin,
  now,
  review,
  reviewControls,
  winMoment = false,
  onFinishWin,
}: {
  room: Room;
  view: View;
  user: string;
  enabled: boolean;
  onAction: (action: Action) => void;
  autoWin: boolean;
  onAutoWin: (enabled: boolean) => void;
  now: number;
  review?: {
    allHands: boolean;
    drawn: Record<string, number>;
    latestDiscard?: DiscardMarker;
  };
  reviewControls?: ReactNode;
  winMoment?: boolean;
  onFinishWin?: () => void;
}) {
  const layout = useRef<HTMLDivElement>(null);
  const [sizing, setSizing] = useState(() => tableSizing(900, 760, false));
  const { scale, handWidth } = sizing;
  useLayoutEffect(() => {
    const element = layout.current;
    if (!element) return;
    const resize = () => {
      const compact = window.matchMedia('(max-width: 700px), (max-height: 600px)').matches;
      const next = tableSizing(element.clientWidth, element.clientHeight, compact);
      setSizing((previous) =>
        previous.scale === next.scale &&
        previous.handWidth === next.handWidth &&
        previous.boardWidth === next.boardWidth &&
        previous.boardHeight === next.boardHeight &&
        previous.centerWidth === next.centerWidth
          ? previous
          : next,
      );
    };
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  const readOnly = view.status === 'replay';
  const table = view.observation.public!;
  const win = winMoment ? winParticipants(table) : undefined;
  const [discardFrame, setDiscardFrame] = useState(() => trackDiscard(undefined, table));
  useLayoutEffect(() => {
    if (!readOnly) setDiscardFrame((previous) => trackDiscard(previous, table));
  }, [table, readOnly]);
  const latestDiscard = readOnly
    ? review?.latestDiscard
    : discardFrame.hand === table.hand_id
      ? discardFrame.latest
      : undefined;
  const leping = table.leping;
  const namespace = leping ? 'leping' : 'riichi';
  const tileLabel = (id: number) => tileInfo(id, !leping).label;
  const playerName = (seat: string) => {
    const member = room.members.find((member) => member.seat === seat);
    return member ? memberName(member) : seat;
  };
  const ownMember = room.members.find((m) => m.user === user);
  const own = ownMember?.seat;
  const ownIndex = table.players.findIndex((p) => p.seat === own);
  const actions = view.observation.actions ?? [];
  const furiten = furitenReasons(view);
  const eligible = autoWinEligible(room, view, user);
  const windowId = table.decision_id ?? table.hand_id;
  const [choice, setChoice] = useState({
    windowId,
    riichi: false,
  });
  const riichi = choice.windowId === windowId && choice.riichi;
  const ownWinner = table.result?.winners?.includes(own ?? '') ?? false;
  const handSource = completeWinningHand(
    table,
    own,
    (ownWinner ? table.players[ownIndex]?.hand : undefined) ?? view.observation.private?.hand ?? [],
  );
  const winningTile = table.result?.winning_tile;
  const drawn =
    ownWinner && winningTile !== undefined && handSource.includes(winningTile)
      ? winningTile
      : (view.observation.private?.drawn ?? -1);
  const hand = orderedHand(handSource, drawn);
  const hasRiichi = actions.some((a) => a.action_type === 'riichi.riichi_discard');
  const riichiMode = riichi && hasRiichi;
  const canAct = enabled && view.status === 'running';
  const selectionScope = JSON.stringify([view.session_id, table.hand_id, riichiMode]);
  const [selection, setSelection] = useState<{ scope: string; tile: number } | null>(null);
  const selected =
    canAct &&
    !autoWin &&
    selection?.scope === selectionScope &&
    !readOnly &&
    !table.result &&
    hand.includes(selection.tile)
      ? selection.tile
      : undefined;
  useLayoutEffect(() => {
    if (selection && selected === undefined) setSelection(null);
  }, [selection, selected]);
  const [waitScope, setWaitScope] = useState('');
  const showWaits = !readOnly && waitScope === selectionScope;
  const selectedWaits = showWaits
    ? (view.observation.private?.waits ?? [])
    : selected === undefined
      ? []
      : (view.observation.private?.discard_waits?.[selected] ?? []);
  const unseen = selectedWaits.length ? unseenTileCounts(table, hand) : [];
  const timer = view.timers?.find((t) => t.id === table.decision_id);
  const seconds = timer ? Math.max(0, Math.ceil((Date.parse(timer.deadline) - now) / 1000)) : null;
  const expiryAttempt = useRef('');
  const expiryKey = `${view.session_id}/${table.decision_id}`;
  const expiryAction =
    selected !== undefined
      ? (discardOption(actions, selected, riichiMode) ?? discardOption(actions, drawn, false))
      : discardOption(actions, drawn, false);
  useEffect(() => {
    if (!canAct || readOnly || !timer || !expiryAction || table.result || autoWin) return;
    const remaining = Date.parse(timer.deadline) - Date.now();
    if (remaining <= 0 || expiryAttempt.current === expiryKey) return;
    // Submit before the authoritative deadline to allow for transport and server queuing.
    const handle = setTimeout(
      () => {
        if (expiryAttempt.current === expiryKey || Date.now() >= Date.parse(timer.deadline)) return;
        expiryAttempt.current = expiryKey;
        setSelection(null);
        onAction(expiryAction);
      },
      Math.max(0, remaining - 350),
    );
    return () => clearTimeout(handle);
  }, [canAct, readOnly, timer, expiryAction, expiryKey, table.result, autoWin, onAction]);
  const special = actions.filter(
    (a) => !['riichi.discard', 'riichi.riichi_discard', 'leping.discard'].includes(a.action_type),
  );
  const forcedPass =
    ['response', 'kan_choice'].includes(table.phase) &&
    actions.length === 1 &&
    actions[0].action_type === `${namespace}.pass`;
  const pass = !forcedPass
    ? special.find((action) => action.action_type === `${namespace}.pass`)
    : undefined;
  const callGroups = [
    { id: 'chi', label: '吃', kinds: ['chi'] },
    { id: 'pon', label: '碰', kinds: ['pon'] },
    { id: 'kan', label: '杠', kinds: ['minkan', 'ankan', 'kakan'] },
  ].map((group) => {
    const options = special.filter((action) =>
      group.kinds.includes(action.action_type.split('.')[1]),
    );
    return {
      ...group,
      options: group.id === 'chi' ? mergeChiOptions(options, table, own) : options,
    };
  });
  const winningAction = special.find((action) =>
    ['ron', 'tsumo'].includes(action.action_type.split('.')[1]),
  );
  const canWin = view.status === 'running' && !!winningAction;
  const winLabel = winningAction
    ? leping && winningAction.action_type === 'leping.tsumo'
      ? table.phase === 'kan_choice'
        ? '杠开'
        : '自摸'
      : actionNames[winningAction.action_type]
    : '';
  // Reserve the draw slot through 3n+1 / 3n+2 concealed-hand transitions.
  const slotCount = hand.length ? Math.max(hand.length, Math.ceil(hand.length / 3) * 3 - 1) : 0;
  const standing = hand.filter((tile) => tile !== drawn);
  const handSlots = Array.from({ length: slotCount }, (_, index) =>
    drawn >= 0 && hand.includes(drawn)
      ? index === slotCount - 1
        ? drawn
        : standing[index]
      : hand[index],
  );
  return (
    <TileTheme.Provider
      value={{
        redFives: !leping,
        bonusType: leping?.bonus,
        doraTypes: leping ? [] : doraTypes(table.indicators ?? []),
      }}
    >
      <div
        className={`game-layout ${readOnly ? 'review-table' : ''} ${win ? 'is-win-moment' : ''}`}
        ref={layout}
        style={
          {
            '--table-logical-w': `${sizing.boardWidth}px`,
            '--table-logical-h': `${sizing.boardHeight}px`,
            '--table-screen-h': `${sizing.screenHeight}px`,
            '--center-w': `${sizing.centerWidth}px`,
            '--center-h': `${sizing.centerHeight}px`,
          } as CSSProperties
        }
        role={win ? 'region' : undefined}
        aria-label={win ? '荣和展示' : undefined}
      >
        {win && (
          <span className="visually-hidden" role="status">
            {win.source ? `${playerName(win.source)} · ${win.robbed ? '被抢杠' : '放铳'} → ` : ''}
            {win.winners.map(playerName).join('、')} · {win.robbed ? '抢杠和牌' : '荣和'}
            {win.tile === undefined ? '' : ` ${tileLabel(win.tile)}`}
          </span>
        )}
        <div className="table-stage">
          <div
            className="mahjong-table"
            aria-label="四人麻将牌桌"
            style={{ transform: `scale(${scale})`, '--board-scale': scale } as CSSProperties}
          >
            <div className="table-center" aria-label="四家风位与点数">
              <div className={`round-info ${leping ? 'leping-info' : ''}`}>
                <span className="round-label">{leping ? '乐平麻将' : '东南半庄'}</span>
                <h2>
                  {leping
                    ? `第 ${table.hand_number} / ${leping.limit} 局`
                    : `${table.hand_number < 4 ? '东' : '南'}${(table.hand_number % 4) + 1}局`}
                </h2>
                <div className="table-stats">
                  {leping ? (
                    <>
                      <span>逐笔封顶 {leping.paymentCap} 分</span>
                      <span>逆时针行牌</span>
                    </>
                  ) : (
                    <>
                      <span>{table.honba} 本场</span>
                      <span>供托 {table.riichi_sticks} 根</span>
                    </>
                  )}
                </div>
                {leping && (
                  <div className="table-stats">
                    骰点 {leping.dice[0].join('+')} / {leping.dice[1].join('+')}
                  </div>
                )}
                <div className="wall-remaining">
                  {win ? (
                    <button className="win-skip" onClick={onFinishWin}>
                      查看结算
                    </button>
                  ) : (
                    <>
                      余牌 <b>{table.remaining}</b>
                    </>
                  )}
                </div>
                <div className="table-status">
                  {readOnly
                    ? '回放'
                    : view.status === 'paused'
                      ? '场次已暂停'
                      : table.phase === 'settlement'
                        ? '本局结算'
                        : table.phase === 'ended'
                          ? leping
                            ? '本场结束'
                            : '半庄结束'
                          : table.phase === 'entropy'
                            ? '准备下一局'
                            : '对局中'}
                </div>
              </div>
              {table.players.map((player, index) => {
                const position = ['bottom', 'right', 'top', 'left'][
                  relativeSeatIndex(table, ownIndex, index)
                ];
                const member = room.members.find((member) => member.seat === player.seat);
                const wind = leping
                  ? player.seat === table.dealer
                    ? '庄'
                    : '闲'
                  : seatWind(table, player.seat);
                return (
                  <div
                    key={player.seat}
                    className={`central-seat central-seat-${position} ${table.turn === player.seat ? 'is-current' : ''} ${player.seat === own ? 'is-you' : ''} ${win?.winners.includes(player.seat) ? 'ron-winner' : win?.source === player.seat ? 'ron-source' : ''}`}
                    aria-label={`${member ? memberName(member) : player.seat}：${wind}${leping ? '' : '家'}，${player.points}${leping ? '分' : '点'}`}
                  >
                    <div className="seat-status">
                      <span className={`wind ${player.seat === table.dealer ? 'dealer' : ''}`}>
                        {win?.winners.includes(player.seat)
                          ? '和'
                          : win?.source === player.seat
                            ? '铳'
                            : wind}
                      </span>
                      <strong>{player.points.toLocaleString()}</strong>
                    </div>
                  </div>
                );
              })}
            </div>
            <div className={`dora-tray ${leping ? 'leping-dora-tray' : ''}`} aria-label="宝牌区">
              {leping ? (
                <>
                  <div>
                    <span>指示牌</span>
                    <div className="indicators" aria-label="宝牌指示牌">
                      {(table.indicators ?? []).map((id) => (
                        <Tile id={id} key={id} />
                      ))}
                    </div>
                  </div>
                  <div>
                    <span>宝牌</span>
                    <div className="indicators" aria-label="乐平宝牌">
                      <Tile id={leping.bonus * 4} />
                    </div>
                  </div>
                </>
              ) : (
                <DoraWall table={table} stacked />
              )}
            </div>
            {table.players.map((player, index) => {
              const relative = relativeSeatIndex(table, ownIndex, index);
              const position = ['bottom', 'right', 'top', 'left'][relative];
              const member = room.members.find((m) => m.seat === player.seat);
              const cards = player.hand
                ? completeWinningHand(table, player.seat, player.hand)
                : undefined;
              const won =
                table.result?.winners?.includes(player.seat) &&
                table.result.winning_tile !== undefined &&
                cards?.includes(table.result.winning_tile);
              const drawn = won ? table.result!.winning_tile! : (review?.drawn[player.seat] ?? -1);
              const openHand = cards ? orderedHand(cards, drawn) : [];
              const standing = drawn >= 0 ? openHand.filter((id) => id !== drawn) : openHand;
              const standingSlots =
                readOnly || cards
                  ? Math.max(0, Math.ceil((cards?.length ?? player.hand_count) / 3) * 3 - 2)
                  : 13;
              const slot = (i: number) =>
                drawn >= 0 ? (i === standingSlots ? drawn : standing[i]) : openHand[i];
              const name = member ? memberName(member) : player.seat;
              return (
                <section
                  className={`player player-${position} ${win?.winners.includes(player.seat) ? 'ron-winner' : win?.source === player.seat ? 'ron-source' : ''}`}
                  key={player.seat}
                  aria-label={`${name}的牌区`}
                  style={
                    readOnly ? ({ '--standing-slots': standingSlots } as CSSProperties) : undefined
                  }
                >
                  <div className="player-heading">
                    <span className="player-name">
                      {name}
                      {player.seat === own ? (readOnly ? ' · 当前视角' : ' · 你') : ''}
                    </span>
                    {win?.winners.includes(player.seat) ? (
                      <span className="win-role">{win.robbed ? '抢杠' : '荣和'}</span>
                    ) : win?.source === player.seat ? (
                      <span className="win-role">{win.robbed ? '被抢杠' : '放铳'}</span>
                    ) : null}
                    {table.kan_proposal?.Seat === player.seat && (
                      <span className="kan-announcement">
                        {actionNames[`riichi.${table.kan_proposal.Kind}`] ?? '杠'} ·{' '}
                        {tileInfo(table.kan_proposal.Tile * 4).label.replace(/^赤/, '')}
                      </span>
                    )}
                    {player.seat !== own && (
                      <span className="compact-hand-count">暗牌 {player.hand_count}</span>
                    )}
                    {leping && (
                      <span className="bonus-count">打宝 ×{player.bonus_discards ?? 0}</span>
                    )}
                  </div>
                  {player.seat !== own && (
                    <div className="opponent-hand" aria-label={cards ? '公开手牌' : '他家暗手'}>
                      {Array.from({ length: standingSlots + 1 }, (_, i) => (
                        <span
                          className={`concealed-slot ${i === standingSlots && drawn >= 0 ? 'review-drawn' : ''}`}
                          key={i}
                          data-winning-seat={
                            (readOnly || winMoment) &&
                            table.result?.winners?.includes(player.seat) &&
                            slot(i) === table.result.winning_tile
                              ? player.seat
                              : undefined
                          }
                        >
                          {cards
                            ? slot(i) !== undefined && <Tile id={slot(i)} />
                            : concealedHandSlot(
                                player.hand_count,
                                i === standingSlots ? 13 : i,
                              ) && <Tile back />}
                        </span>
                      ))}
                    </div>
                  )}
                  <Melds player={player} table={table} showAll={review?.allHands} />
                  {!leping && player.riichi && (
                    <span
                      className="riichi-stick"
                      role="img"
                      aria-label={`${name}已立直`}
                      title="已立直"
                    />
                  )}
                  <div className="river" aria-label={`${name}的牌河`}>
                    {(player.discards ?? []).map((discard, i) => (
                      <span
                        key={i}
                        data-river-tile={discard.Tile}
                        data-ron-claimed={
                          readOnly &&
                          table.result?.reason === 'ron' &&
                          table.result.winning_tile === discard.Tile
                            ? true
                            : undefined
                        }
                        className={`river-tile ${win?.source === player.seat && win.tile === discard.Tile ? 'ron-source-tile' : ''} ${discard.Called ? 'claimed' : ''} ${latestDiscard?.seat === player.seat && latestDiscard.index === i ? 'latest-discard' : ''} ${discard.Declaration ? 'declaration' : ''} ${selected !== undefined && Math.floor(discard.Tile / 4) === Math.floor(selected / 4) ? 'selected-match' : ''} ${player.seat === own && view.observation.private?.furiten?.tiles?.includes(Math.floor(discard.Tile / 4)) ? 'furiten-tile' : ''}`}
                        aria-label={
                          latestDiscard?.seat === player.seat && latestDiscard.index === i
                            ? `最新弃牌：${tileLabel(discard.Tile)}`
                            : undefined
                        }
                        title={
                          player.seat === own &&
                          view.observation.private?.furiten?.tiles?.includes(
                            Math.floor(discard.Tile / 4),
                          )
                            ? '弃牌振听：当前待牌曾被自己打出；禁止所有荣和，仍可自摸'
                            : discard.Called
                              ? '已被鸣走（历史弃牌）'
                              : discard.Declaration
                                ? '立直宣言牌'
                                : ''
                        }
                      >
                        <Tile id={discard.Tile} />
                      </span>
                    ))}
                  </div>
                </section>
              );
            })}
          </div>
        </div>
        <section
          className="hand-panel"
          aria-label="本人手牌与操作"
          style={
            {
              '--hand-tile-w': `${handWidth}px`,
              '--hand-tile-h': `${handWidth * 1.36}px`,
            } as CSSProperties
          }
        >
          {!readOnly && (
            <div className="action-options turn-options">
              {hasRiichi && (
                <button
                  className={`action-button ${riichiMode ? 'accent' : ''}`}
                  disabled={!canAct}
                  onClick={() => {
                    onAutoWin(false);
                    setChoice({ windowId, riichi: !riichiMode });
                  }}
                  aria-pressed={riichiMode}
                >
                  <span className="action-title">{riichiMode ? '取消立直' : '立直'}</span>
                </button>
              )}
              {(forcedPass
                ? []
                : special.filter(
                    (action) =>
                      action.action_type !== `${namespace}.pass` &&
                      !['chi', 'pon', 'minkan', 'ankan', 'kakan', 'ron', 'tsumo'].includes(
                        action.action_type.split('.')[1],
                      ),
                  )
              ).map((action) => {
                const name = actionNames[action.action_type] ?? action.action_type;
                return (
                  <button
                    className="action-button"
                    disabled={!canAct}
                    key={action.action_id}
                    onClick={() => onAction(action)}
                    aria-label={name}
                    title={name}
                  >
                    <span className="action-title">{name}</span>
                  </button>
                );
              })}
            </div>
          )}
          <div className="hand-hints">
            {!readOnly && callGroups.some((group) => group.options.length > 0) && (
              <section className="call-previews" role="region" aria-label="吃碰杠浮牌提醒">
                {callGroups.flatMap((group) =>
                  group.options.map((action, index) => (
                    <button
                      className="call-preview"
                      key={action.action_id}
                      aria-label={`选择${group.label}牌${index + 1}`}
                      title={actionTiles(action, table, own).map(tileLabel).join('、')}
                      disabled={!canAct}
                      onClick={() => {
                        onAutoWin(false);
                        onAction(action);
                      }}
                    >
                      <span className="option-tiles">
                        {actionTiles(action, table, own).map((tile) => (
                          <span
                            key={tile}
                            className={`call-tile ${tile === actionExternalTile(action, table, own) ? 'external-tile' : ''}`}
                            aria-label={
                              tile === actionExternalTile(action, table, own)
                                ? `他家弃牌：${tileLabel(tile)}`
                                : undefined
                            }
                          >
                            <Tile id={tile} />
                          </span>
                        ))}
                      </span>
                    </button>
                  )),
                )}
              </section>
            )}
            {(selectedWaits.length > 0 || showWaits) && (
              <div
                className="wait-preview"
                role="status"
                aria-label={showWaits ? '当前听牌提示' : '提牌听牌提示'}
                title={
                  showWaits
                    ? '当前常驻手牌的结构待牌；未见张数不等于牌山余量，不保证当前可和。'
                    : '打出所选牌后的结构待牌；余张为本人未见张数，包含他家暗手和未公开牌山，不保证当前可和或能摸到。'
                }
              >
                <span className="wait-preview-label">
                  待牌<small>未见张数</small>
                </span>
                {showWaits && eligible && (
                  <label className="wait-auto-win">
                    <input
                      type="checkbox"
                      checked={autoWin}
                      onChange={(event) => onAutoWin(event.target.checked)}
                    />
                    自动和牌
                  </label>
                )}
                {selectedWaits.map((type) => (
                  <span
                    className={`wait-preview-tile ${unseen[type] === 0 ? 'exhausted' : ''}`}
                    key={type}
                    aria-label={`${tileLabel(type * 4 + 1)}，未见${unseen[type]}张`}
                  >
                    <Tile id={type * 4 + 1} />
                    <small>余 {unseen[type]}</small>
                  </span>
                ))}
              </div>
            )}
          </div>
          {canWin && (
            <span className="visually-hidden" role="status" aria-label="和牌提示">
              可和牌
            </span>
          )}
          {readOnly && (
            <div className="hand-top visually-hidden">
              <span>{ownMember ? memberName(ownMember) : ''}的手牌</span>
              <span>回放 · 只读</span>
            </div>
          )}
          {readOnly && reviewControls}
          <div className="hand-row">
            <div className="own-hand">
              {handSlots.map((id, index) => {
                const option =
                  id === undefined ? undefined : discardOption(actions, id, riichiMode);
                return (
                  <span
                    key={index}
                    data-winning-seat={
                      (readOnly || winMoment) &&
                      table.result?.winners?.includes(own ?? '') &&
                      id === table.result.winning_tile
                        ? own
                        : undefined
                    }
                    className={`hand-slot ${index === slotCount - 1 ? 'drawn-slot' : ''} ${id === undefined ? 'reserved' : ''}`}
                  >
                    {id !== undefined && (
                      <button
                        className={`hand-tile ${riichiMode && option ? 'riichi-candidate' : ''} ${id === drawn ? 'drawn' : ''} ${selected === id ? 'selected' : ''}`}
                        aria-pressed={selected === id}
                        aria-description={
                          readOnly
                            ? undefined
                            : selected === id
                              ? option
                                ? '再次点击打出此牌'
                                : '已预提，轮到自家后优先出牌'
                              : '点击提起此牌'
                        }
                        disabled={!canAct || readOnly || !!table.result || (riichiMode && !option)}
                        onClick={() => {
                          onAutoWin(false);
                          setWaitScope('');
                          if (selected !== id) {
                            setSelection({ scope: selectionScope, tile: id });
                            return;
                          }
                          if (!option) return;
                          setSelection(null);
                          setChoice({ windowId, riichi: false });
                          onAction(option);
                        }}
                        aria-label={`${readOnly ? '手牌' : riichiMode ? '立直打出' : '打出'}${tileLabel(id)}`}
                      >
                        <Tile id={id} />
                      </button>
                    )}
                  </span>
                );
              })}
            </div>
            {!readOnly && (
              <div className="action-bar" aria-label="本人操作">
                <button
                  className={`auto-win-toggle ${autoWin || canWin ? 'active' : ''}`}
                  aria-label={canWin ? winLabel : eligible ? '查看听牌' : '自动和牌'}
                  aria-pressed={canWin ? undefined : autoWin}
                  aria-description={furiten.length ? furiten.join('、') : undefined}
                  disabled={canWin ? !canAct : !autoWin && (!eligible || !enabled)}
                  onClick={() => {
                    if (canWin && winningAction) {
                      onAutoWin(false);
                      onAction(winningAction);
                    } else {
                      setChoice({ windowId, riichi: false });
                      if (eligible) setWaitScope(showWaits ? '' : selectionScope);
                      else onAutoWin(!autoWin);
                    }
                  }}
                  title={
                    canWin
                      ? winLabel
                      : eligible
                        ? '查看当前待牌'
                        : autoWin
                          ? '取消自动和牌'
                          : '开启自动和牌'
                  }
                >
                  和
                </button>
                <span
                  className={`action-time ${seconds !== null && seconds <= 5 ? 'urgent' : ''}`}
                  role="timer"
                  aria-label="本人操作剩余时间"
                  style={{
                    visibility:
                      view.status === 'running' &&
                      actions.length > 0 &&
                      !forcedPass &&
                      seconds !== null
                        ? 'visible'
                        : 'hidden',
                  }}
                >
                  <b>
                    {seconds !== null && seconds > 5 && table.phase === 'turn'
                      ? seconds - 5
                      : (seconds ?? 0)}
                  </b>
                  <small>
                    {seconds !== null && seconds > 5 && table.phase === 'turn' ? '+5秒' : '秒'}
                  </small>
                </span>
                {pass && (
                  <button
                    className="action-button pass-action"
                    disabled={!canAct}
                    onClick={() => onAction(pass)}
                  >
                    过
                  </button>
                )}
              </div>
            )}
          </div>
        </section>
      </div>
    </TileTheme.Provider>
  );
}
