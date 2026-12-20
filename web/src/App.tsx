import { Select } from './Select';
import { useWinMoment } from './winMoment';
import { useEffect, useState, useSyncExternalStore } from 'react';
import { GameClient } from './client';
import { actionCommand, memberName } from './game';
import type { Action } from './types';
import { Tile } from './Tile';
import { JoinRoom } from './JoinRoom';
import { Table } from './Table';
import { ReplayDialog } from './ReplayDialog';
import { SettlementDialog } from './SettlementDialog';
import { DissolutionDialog } from './DissolutionDialog';
import { RulesHelp } from './RulesHelp';
import { usePlayViewport } from './usePlayViewport';
import { useGameAudio } from './useGameAudio';

const client = new GameClient();
export function App() {
  const state = useSyncExternalStore(client.subscribe, client.getState);
  const [user, setUser] = useState('');
  const [replaying, setReplaying] = useState(false);
  const audio = useGameAudio(client, replaying);
  const [botCount, setBotCount] = useState(3);
  const [engine, setEngine] = useState<'riichi' | 'leping'>('riichi');
  const [hands, setHands] = useState(16);
  const [paymentCap, setPaymentCap] = useState('40');
  const [loggingIn, setLoggingIn] = useState(false);
  const [now, setNow] = useState(Date.now());
  const [dissolving, setDissolving] = useState(false);
  const [dismissedResult, setDismissedResult] = useState('');
  useEffect(() => {
    client.restore();
    const timer = setInterval(() => setNow(Date.now()), 250);
    return () => {
      clearInterval(timer);
      client.logout();
    };
  }, []);
  const room =
    state.snapshot?.rooms?.find((r) => r.status !== 'closed') ?? state.snapshot?.rooms?.at(-1);
  const view = state.snapshot?.views?.find((v) => v.session_id === room?.session_id);
  const table =
    view && ['riichi/v1.0.0', 'leping/v1.0.0'].includes(view.observation.version)
      ? view.observation.public
      : undefined;
  const resultKey =
    table?.result && view ? JSON.stringify([view.session_id, table.result.hand_id]) : '';
  const winMoment = useWinMoment(table, resultKey);
  const playing = (room?.status === 'running' || winMoment.active) && !!table;
  const viewport = usePlayViewport(playing);
  const activeEngine = table?.leping ? 'leping' : (room?.binding?.descriptor.engine_id ?? engine);
  const config: Record<string, number> =
    engine === 'leping' ? { hands, payment_cap: Number(paymentCap) } : {};
  const configValid =
    engine === 'riichi' ||
    (Number.isInteger(Number(paymentCap)) &&
      Number(paymentCap) >= 1 &&
      Number(paymentCap) <= 10000);
  const frozen = room?.binding?.rules.normalized_config;
  useEffect(() => {
    const binding = state.snapshot?.ticket?.binding;
    if (binding?.descriptor.engine_id === 'leping') {
      setEngine('leping');
      setHands(binding.rules.normalized_config.hands ?? 16);
      setPaymentCap(String(binding.rules.normalized_config.payment_cap ?? 40));
    } else if (binding?.descriptor.engine_id === 'riichi') setEngine('riichi');
  }, [state.snapshot?.ticket?.binding]);
  const guideBinding =
    room && room.status !== 'closed' ? room.binding : state.snapshot?.ticket?.binding;
  const guideEngine =
    (room && room.status !== 'closed'
      ? activeEngine
      : (guideBinding?.descriptor.engine_id ?? engine)) === 'leping'
      ? 'leping'
      : 'riichi';
  const guideConfig = guideBinding?.rules.normalized_config;
  const rulesHelp = (
    <RulesHelp
      engine={guideEngine}
      hands={guideConfig?.hands ?? hands}
      paymentCap={guideConfig?.payment_cap ?? Number(paymentCap)}
      playing={playing}
    />
  );
  const username = state.login?.user ?? '';
  const own = room?.members.find((m) => m.user === username);
  const enabled = state.connection === 'ready' && !state.pending;
  const act = (action: Action) => {
    if (!room || !view || view.status !== 'running') return;
    try {
      void client.send(actionCommand(room, view, action));
    } catch {
      client.reconnect();
    }
  };
  const logout = () => {
    client.logout();
    setReplaying(false);
    setDissolving(false);
    setDismissedResult('');
  };
  return (
    <div
      className={`app-shell ${playing ? 'is-playing' : ''}`}
      data-table-layout={viewport.layout}
      style={playing ? { height: viewport.height } : undefined}
      onPointerDownCapture={audio.unlock}
      onKeyDownCapture={audio.unlock}
      onClickCapture={(event) => audio.interact(event.target)}
    >
      {!playing && (
        <header className="app-header">
          <a className="brand" href="/" aria-label="竹间牌话首页">
            <span className="brand-mark">竹</span>
            <span>
              竹间牌话<small>ONLINE MAHJONG</small>
            </span>
          </a>
          <div className="header-right">
            {audio.controls}
            <span className="preset">
              {activeEngine === 'leping'
                ? `乐平麻将 · ${table?.leping?.limit ?? frozen?.hands ?? hands}局`
                : '四人日麻 · 东南半庄'}
            </span>
            {rulesHelp}
            {state.login && (
              <>
                <span className={`connection ${state.connection}`}>
                  <i />
                  {
                    { ready: '已同步', connecting: '连接中', stopped: '已断线', offline: '离线' }[
                      state.connection
                    ]
                  }
                </span>
                <button
                  className="text-button"
                  disabled={room?.status === 'running'}
                  title={room?.status === 'running' ? '请先完成当前对局' : '查看对局记录和回放'}
                  onClick={() => {
                    client.setAutoWin(false);
                    setReplaying(true);
                  }}
                >
                  对局记录
                </button>
                <span>{username}</span>
                <button className="text-button" onClick={logout}>
                  退出登录
                </button>
              </>
            )}
          </div>
        </header>
      )}
      {state.error && (
        <div className="notice error" role="alert">
          <span>{state.error}</span>
          <button onClick={client.clearError} aria-label="关闭提示">
            ×
          </button>
        </div>
      )}
      {state.pending && !state.sending && (
        <div className="notice">
          <span>上次操作的结果尚未确认，确认前已暂停新操作。</span>
          <button onClick={() => void client.retry()}>重试原请求</button>
        </div>
      )}
      {state.login && state.connection !== 'ready' && (
        <div className="notice">
          <span>
            牌桌暂停交互，重新同步后恢复。{state.connection === 'connecting' ? '正在尝试连接…' : ''}
          </span>
          <button onClick={client.reconnect}>重新连接</button>
          <button onClick={logout}>重新登录</button>
        </div>
      )}
      {!state.login ? (
        <main className="login-layout">
          <section className="welcome">
            <span className="eyebrow">A TABLE FOR FOUR</span>
            <h1>
              牌逢知己，
              <br />
              再来一局。
            </h1>
            <p>
              四人一桌，日麻与乐平。
              <br />
              从一张牌开始，和朋友静享对局。
            </p>
            <div className="hero-tiles">
              <Tile id={0} />
              <Tile id={40} />
              <Tile id={80} />
              <Tile id={124} />
            </div>
            <span className="welcome-rule">四人日麻 · 乐平麻将</span>
          </section>
          <section className="panel login-panel">
            <span className="eyebrow">WELCOME TO THE TABLE</span>
            <h2>入座之前</h2>
            <p className="muted">开发环境使用昵称登录。每位玩家使用不同昵称。</p>
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (!user.trim() || loggingIn) return;
                setLoggingIn(true);
                void client.login(user.trim()).finally(() => setLoggingIn(false));
              }}
            >
              <label htmlFor="nickname">你的昵称</label>
              <input
                id="nickname"
                autoComplete="nickname"
                maxLength={64}
                value={user}
                onChange={(event) => setUser(event.target.value)}
                placeholder="例如：青山"
                required
              />
              <button className="accent full" disabled={loggingIn || !user.trim()}>
                {loggingIn ? '正在入座…' : '进入大厅 →'}
              </button>
            </form>
            <small className="muted">当前为本地开发接入，昵称没有密码保护。</small>
          </section>
        </main>
      ) : (
        <main>
          {!room || room.status === 'closed' ? (
            <section className="lobby">
              <div className="lobby-intro">
                <span className="eyebrow">THE LOBBY</span>
                <h1>今天，和谁同桌？</h1>
                <p className="muted">邀请三位朋友，或等待新的牌友。</p>
              </div>
              <section className="panel game-settings" aria-label="玩法设置">
                <label>
                  玩法
                  <Select
                    aria-label="玩法"
                    value={engine}
                    disabled={!!state.snapshot?.ticket || !enabled}
                    onChange={(value) => setEngine(value as 'riichi' | 'leping')}
                    options={[
                      { value: 'riichi', label: '四人日麻 · 东南半庄' },
                      { value: 'leping', label: '乐平麻将' },
                    ]}
                  />
                </label>
                {engine === 'leping' && (
                  <>
                    <label>
                      场长
                      <Select
                        aria-label="乐平场长"
                        value={String(hands)}
                        disabled={!!state.snapshot?.ticket || !enabled}
                        onChange={(value) => setHands(Number(value))}
                        options={[
                          { value: '16', label: '16 局' },
                          { value: '24', label: '24 局' },
                        ]}
                      />
                    </label>
                    <label>
                      每笔支付封顶（分）
                      <input
                        aria-label="乐平支付封顶"
                        type="number"
                        min={1}
                        max={10000}
                        step={1}
                        value={paymentCap}
                        disabled={!!state.snapshot?.ticket}
                        onChange={(event) => setPaymentCap(event.target.value)}
                      />
                    </label>
                    <small>连庄、流局均计入场长；封顶包含打宝累计。</small>
                    {!configValid && <span role="alert">封顶须为 1～10000 的整数</span>}
                  </>
                )}
              </section>
              <div className="lobby-grid">
                <section className="panel">
                  <span className="card-number">01 / 好友同桌</span>
                  <h2>开一桌好友局</h2>
                  <p className="muted">创建房间后，把房间号发给朋友。</p>
                  <button
                    className="accent"
                    disabled={!enabled || !configValid || !!state.snapshot?.ticket}
                    onClick={() =>
                      void client.command('room.create', { engine_id: engine, config })
                    }
                  >
                    创建房间
                  </button>
                </section>
                <section className="panel">
                  <span className="card-number">02 / 机器人练习</span>
                  <h2>{engine === 'leping' ? '乐平机器人练习' : '日麻机器人练习'}</h2>
                  <p className="muted">
                    {engine === 'leping'
                      ? '与机器人练习乐平麻将，也可邀请朋友入座。'
                      : '与机器人练习四人日麻，也可邀请朋友入座。'}
                  </p>
                  <div className="training-options">
                    <label htmlFor="training-bots">机器人数量</label>
                    <Select
                      id="training-bots"
                      aria-label="机器人数量"
                      value={String(botCount)}
                      disabled={!!state.snapshot?.ticket || !enabled}
                      onChange={(value) => setBotCount(Number(value))}
                      options={[1, 2, 3].map((n) => ({ value: String(n), label: `${n} 名机器人` }))}
                    />
                  </div>
                  <button
                    className="accent"
                    disabled={!enabled || !configValid || !!state.snapshot?.ticket}
                    onClick={() =>
                      void client.command('room.create', {
                        engine_id: engine,
                        config,
                        bot_count: botCount,
                      })
                    }
                  >
                    创建练习房
                  </button>
                </section>
                <section className="panel">
                  <span className="card-number">03 / 加入房间</span>
                  <h2>朋友在等你</h2>
                  <JoinRoom client={client} enabled={enabled && !state.snapshot?.ticket} />
                </section>
                <section className="panel">
                  <span className="card-number">04 / 随机匹配</span>
                  <h2>{state.snapshot?.ticket ? '寻找同桌牌友…' : '随机匹配'}</h2>
                  <p className="muted">
                    相同玩法与配置，四人确认入场后可换位，全员准备后自动开场。
                  </p>
                  {state.snapshot?.ticket ? (
                    <>
                      <button
                        disabled={!enabled}
                        onClick={() =>
                          void client.command('match.cancel', {
                            ticket_id: state.snapshot!.ticket!.ticket_id,
                          })
                        }
                      >
                        取消匹配
                      </button>
                      {state.snapshot.reservation && (
                        <div className="match-confirm">
                          <p>
                            已找到牌友 · 剩余{' '}
                            {Math.max(
                              0,
                              Math.ceil(
                                (Date.parse(state.snapshot.reservation.deadline) - now) / 1000,
                              ),
                            )}{' '}
                            秒
                          </p>
                          <button
                            className="accent"
                            disabled={!enabled || state.snapshot.ticket.confirmed}
                            onClick={() =>
                              void client.command('match.confirm', {
                                ticket_id: state.snapshot!.ticket!.ticket_id,
                                reservation_id: state.snapshot!.reservation!.id,
                              })
                            }
                          >
                            {state.snapshot.ticket.confirmed ? '已确认，等待其他人' : '确认入场'}
                          </button>
                        </div>
                      )}
                    </>
                  ) : (
                    <button
                      disabled={!enabled || !configValid}
                      onClick={() =>
                        void client.command('match.join', { engine_id: engine, config })
                      }
                    >
                      开始匹配
                    </button>
                  )}
                </section>
              </div>
              {room?.status === 'closed' && (
                <div className="notice">
                  上一房间已关闭。
                  {view?.status === 'cancelled' ? '场次已取消，不计为正常完赛。' : ''}
                </div>
              )}
            </section>
          ) : (
            <>
              <section className={`room-toolbar ${playing ? 'playing-toolbar' : ''}`}>
                <div>
                  <span className="eyebrow">
                    {room.members.some((m) => m.bot)
                      ? 'TRAINING TABLE'
                      : room.kind === 'match'
                        ? 'MATCHED TABLE'
                        : 'FRIENDS TABLE'}
                  </span>
                  <h2>
                    {room.status === 'waiting'
                      ? '等你入座'
                      : view?.status === 'ended'
                        ? '本场已结束'
                        : '对局进行中'}
                  </h2>
                </div>
                <div className="room-id">
                  {room.kind === 'friend' ? (
                    <>
                      <label>房间号</label>
                      <code data-testid="room-code">{room.join_code}</code>
                    </>
                  ) : (
                    <span>随机匹配</span>
                  )}
                </div>
                <div className="room-tools">
                  {playing && (
                    <>
                      {audio.controls}
                      {rulesHelp}
                      <span className={`connection ${state.connection}`}>
                        <i />
                        {state.connection === 'ready' ? '已同步' : '重连中'}
                      </span>
                      <button
                        className="orientation-button"
                        onClick={() => void viewport.toggleFullscreen()}
                        title={viewport.hint || '全屏游戏'}
                      >
                        {viewport.isFullscreen ? '退出全屏' : '全屏'}
                      </button>
                    </>
                  )}
                  {room.status === 'waiting' ? (
                    <button
                      disabled={!enabled}
                      onClick={() => void client.command('room.leave', { room_id: room.id })}
                    >
                      离开房间
                    </button>
                  ) : (
                    <button disabled={!enabled} onClick={() => setDissolving(true)}>
                      投票解散
                    </button>
                  )}
                </div>
              </section>
              {room.dissolution && (
                <div className="notice dissolution-progress">
                  解散投票：{Object.values(room.votes ?? {}).filter(Boolean).length} /{' '}
                  {room.dissolution.required} 票同意。
                  {room.votes?.[username] ? '你已投同意票。' : '可点击“投票解散”参与。'}
                </div>
              )}
              {room.status === 'waiting' && (
                <section className="panel waiting-panel">
                  <div className="seats">
                    {Array.from({ length: 4 }, (_, index) => {
                      const member = room.members.find((m) => m.seat === String(index));
                      return (
                        <div className={`seat-card ${member ? 'occupied' : ''}`} key={index}>
                          <span className="avatar">
                            {member?.bot ? '机' : (member?.user.slice(0, 1) ?? '＋')}
                          </span>
                          <h3>
                            座位 {index + 1} · {member ? memberName(member) : '虚位以待'}
                            {member?.user === username ? ' · 你' : ''}
                          </h3>
                          <span className="muted">
                            {member
                              ? `${member.user === room.host ? '房主 · ' : ''}${member.ready ? '已准备' : '等待准备'}`
                              : '邀请好友加入'}
                          </span>
                          {member?.user !== username && (
                            <button
                              disabled={!enabled || !!room.seat_swap}
                              onClick={() =>
                                void client.command('room.seat', {
                                  room_id: room.id,
                                  target_seat: String(index),
                                  target_user: member?.user ?? '',
                                })
                              }
                            >
                              {member && !member.bot && room.members.length === 4
                                ? '申请换位'
                                : '切换到此座'}
                            </button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                  {room.seat_swap && (
                    <div className="notice" role="status">
                      {room.members.find((m) => m.user === room.seat_swap?.from)?.user} 请求与{' '}
                      {room.members.find((m) => m.user === room.seat_swap?.to)?.user} 换位。
                      {room.seat_swap.to === username && (
                        <button
                          disabled={!enabled}
                          onClick={() =>
                            void client.command('room.swap.accept', {
                              room_id: room.id,
                              swap_id: room.seat_swap!.id,
                            })
                          }
                        >
                          同意换位
                        </button>
                      )}
                      {[room.seat_swap.from, room.seat_swap.to].includes(username) && (
                        <button
                          disabled={!enabled}
                          onClick={() =>
                            void client.command('room.swap.cancel', {
                              room_id: room.id,
                              swap_id: room.seat_swap!.id,
                            })
                          }
                        >
                          {room.seat_swap.from === username ? '撤回申请' : '拒绝换位'}
                        </button>
                      )}
                    </div>
                  )}
                  <div className="waiting-actions">
                    {room.host === username && room.kind === 'friend' && (
                      <label>
                        房间机器人数量
                        <Select
                          aria-label="房间机器人数量"
                          value={String(room.members.filter((m) => m.bot).length)}
                          disabled={!enabled}
                          onChange={(value) =>
                            void client.command('room.bots', {
                              room_id: room.id,
                              bot_count: Number(value),
                            })
                          }
                          options={[0, 1, 2, 3].map((n) => ({
                            value: String(n),
                            label: `${n} 名`,
                            disabled: n + room.members.filter((m) => !m.bot).length > 4,
                          }))}
                        />
                      </label>
                    )}
                    <button
                      className="accent"
                      disabled={!enabled || own?.ready || !!room.seat_swap}
                      onClick={() => void client.command('room.ready', { room_id: room.id })}
                    >
                      {own?.ready ? '已准备' : '准备'}
                    </button>
                    {room.host === username && room.kind === 'friend' && (
                      <button
                        disabled={
                          !enabled ||
                          !!room.seat_swap ||
                          room.members.length !== 4 ||
                          !room.members.every((m) => m.ready)
                        }
                        onClick={() => void client.command('room.start', { room_id: room.id })}
                      >
                        {activeEngine === 'leping' ? '开始本场' : '开始半庄'}
                      </button>
                    )}
                    <p className="muted">
                      {room.kind === 'match'
                        ? '全员准备后自动开场，任一玩家离开将关闭匹配房。'
                        : activeEngine === 'leping'
                          ? `乐平 ${frozen?.hands ?? 16} 局 · 每笔支付封顶 ${frozen?.payment_cap ?? 40} 分。真人准备后由房主开始，机器人自动准备。`
                          : '机器人自动准备，四席齐备后由房主开始。机器人不参与解散投票。'}
                    </p>
                  </div>
                </section>
              )}
              {view &&
                (table?.players?.length === 4 ? (
                  <Table
                    key={view.session_id}
                    room={room}
                    view={view}
                    user={username}
                    enabled={enabled && view.status === 'running' && room.status === 'running'}
                    onAction={act}
                    autoWin={state.autoWin}
                    onAutoWin={client.setAutoWin}
                    now={now}
                    winMoment={winMoment.active}
                    onFinishWin={winMoment.finish}
                  />
                ) : (
                  <div className="panel">
                    <h2>{view.status === 'preparing' ? '正在准备牌桌…' : '无法显示当前牌桌'}</h2>
                    <p>
                      视图版本：{view.observation.version || '等待发牌'}。支持当前日麻 riichi/v1.0.0
                      与乐平 leping/v1.0.0。
                    </p>
                  </div>
                ))}
            </>
          )}
          {table?.result && room && !winMoment.active && resultKey !== dismissedResult && (
            <SettlementDialog
              key={resultKey}
              table={table}
              room={room}
              user={username}
              now={now}
              enabled={enabled}
              pending={!!state.pending}
              sending={state.sending}
              error={state.error}
              onRetry={() => void client.retry()}
              onContinue={() => {
                if (room.continuation && view)
                  void client.command('game.continue', {
                    room_id: room.id,
                    session_id: view.session_id,
                    continuation_id: room.continuation.id,
                  });
                else setDismissedResult(resultKey);
              }}
            />
          )}
        </main>
      )}
      {replaying && state.login && (
        <ReplayDialog
          key={username}
          client={client}
          user={username}
          onSound={audio.replaySound}
          onSilence={audio.stopReplay}
          onClose={() => setReplaying(false)}
        />
      )}
      {room?.status === 'running' && (
        <DissolutionDialog
          key={`${room.id}/${room.session_id}`}
          room={room}
          user={username}
          manual={dissolving}
          enabled={enabled}
          onClose={() => setDissolving(false)}
          onVote={() =>
            void client.command('room.dissolve', { room_id: room.id, session_id: room.session_id })
          }
        />
      )}
      <footer>
        <span>竹间牌话 · {activeEngine === 'leping' ? '乐平麻将' : '现代四人日麻'}</span>
        <span>
          规则预设 {activeEngine === 'leping' ? 'leping/v1.0.0' : 'riichi-modern/v1.0.0'} ·{' '}
          <a href="/tiles/SOURCE.md" target="_blank" rel="noreferrer">
            牌面素材
          </a>
          {' · '}
          <a href="/audio/SOURCE.md" target="_blank" rel="noreferrer">
            音材来源
          </a>
          {' · '}
          <a href="/licenses/THIRD-PARTY.txt" target="_blank" rel="noreferrer">
            第三方许可证
          </a>
          {' · '}
          <a href="/licenses/AGPL-3.0.txt" target="_blank" rel="noreferrer">
            AGPL-3.0
          </a>
          {' · '}
          <a
            href={import.meta.env.VITE_SOURCE_URL || 'https://github.com/haxung/mahjong-game'}
            target="_blank"
            rel="noreferrer"
          >
            源码
          </a>
          <br />
          <span>© 2026 haxung 及贡献者 · 软件按许可证条款提供，无担保</span>
        </span>
      </footer>
    </div>
  );
}
