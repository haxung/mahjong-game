import { useWinMoment } from './winMoment';
import type { PublicTable } from './types';
import type { Sound } from './audio';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { GameClient } from './client';
import { memberName } from './game';
import { Table } from './Table';
import { usePlayViewport } from './usePlayViewport';
import { FinalScores } from './FinalScores';
import { Result } from './Result';
import {
  replayView,
  replayTileSounds,
  replayDiscard,
  replayCue,
  replayHandTitle,
  replayHandResult,
  replayHandScores,
  replayFinalScores,
} from './replay';
import type { ReplayFrame, ReplayPage, ReplayRecord, ReplayHand, ReplayHandList } from './replay';

export function ReplayDialog({
  client,
  user,
  onClose,
  onSound,
  onSilence,
}: {
  client: Pick<GameClient, 'request'>;
  user: string;
  onClose: () => void;
  onSound: (sound: Sound) => void;
  onSilence: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [records, setRecords] = useState<ReplayRecord[]>([]);
  const [record, setRecord] = useState<ReplayRecord>();
  const [cancelledTable, setCancelledTable] = useState<PublicTable>();
  const [catalog, setCatalog] = useState<ReplayHandList>();
  const [hand, setHand] = useState<ReplayHand>();
  const viewport = usePlayViewport(!!hand);
  const [page, setPage] = useState<ReplayPage>();
  const [step, setStep] = useState(0);
  const [seat, setSeat] = useState('');
  const [all, setAll] = useState(true);
  const [playing, setPlaying] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [controlsVisible, setControlsVisible] = useState(true);
  const [speed, setSpeed] = useState(1000);
  const cache = useRef(new Map<number, ReplayFrame>());
  const request = useRef(0);
  const targetStep = useRef(0);
  const alive = useRef(true);
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    const restoreLayer = () => {
      if (!element?.open) return;
      // Fullscreen enters the top layer after an already-open modal.
      const focused = document.activeElement;
      element.close();
      element.showModal();
      if (focused instanceof HTMLElement && element.contains(focused)) focused.focus();
    };
    document.addEventListener('fullscreenchange', restoreLayer);
    return () => {
      document.removeEventListener('fullscreenchange', restoreLayer);
      element?.close();
    };
  }, []);
  useEffect(() => onSilence, [onSilence]);
  const loadRecords = async () => {
    setLoading(true);
    setError('');
    try {
      const value = await client.request<ReplayRecord[]>('/v1/records');
      if (alive.current) setRecords([...value].reverse());
    } catch (error) {
      if (alive.current) setError(error instanceof Error ? error.message : '加载记录失败');
    } finally {
      if (alive.current) setLoading(false);
    }
  };
  useEffect(() => {
    alive.current = true;
    void loadRecords();
    return () => {
      alive.current = false;
      request.current++;
    };
  }, [client, user]);
  const loadHands = async (selected: ReplayRecord) => {
    const serial = ++request.current;
    setLoading(true);
    setError('');
    try {
      const value = await client.request<ReplayHandList>(
        `/v1/review/${encodeURIComponent(selected.id)}/hands`,
      );
      if (!alive.current || serial !== request.current) return;
      if (value.session_id !== selected.id) throw new Error('牌局目录与场次不一致');
      setCancelledTable(undefined);
      const last = value.hands.at(-1);
      if (selected.status === 'cancelled' && last?.steps) {
        const terminal = await client.request<ReplayPage>(
          `/v1/review/${encodeURIComponent(selected.id)}?hand_id=${encodeURIComponent(last.hand_id)}&mode=self&from=${last.steps - 1}&limit=1`,
        );
        if (!alive.current || serial !== request.current) return;
        const frame = terminal.frames.find((frame) => frame.step === last.steps - 1);
        if (
          terminal.session_id !== selected.id ||
          terminal.hand_id !== last.hand_id ||
          terminal.mode !== 'self' ||
          terminal.start_step !== last.start_step ||
          terminal.steps !== last.steps ||
          !frame?.views.length ||
          frame.session_step !== last.start_step + last.steps - 1 ||
          frame.revision !== frame.session_step + 1
        )
          throw new Error('解散成绩与场次不一致');
        setCancelledTable(
          replayView(terminal, frame, frame.views[0].seat, false).view.observation.public,
        );
      }
      setCatalog(value);
    } catch (error) {
      if (alive.current && serial === request.current)
        setError(error instanceof Error ? error.message : '加载牌局失败');
    } finally {
      if (alive.current && serial === request.current) setLoading(false);
    }
  };
  const seek = async (target: number, selectedHand = hand, audible = false) => {
    if (!record || !selectedHand || target < 0 || target >= selectedHand.steps) return;
    const selected = record;
    const previousFrame = cache.current.get(step);
    const playFrame = (next: ReplayFrame) => {
      if (audible && selectedHand.hand_id === hand?.hand_id && target === step + 1)
        for (const sound of replayTileSounds(previousFrame, next)) onSound(sound);
    };
    if (!audible) onSilence();
    targetStep.current = target;
    const serial = ++request.current;
    setError('');
    const cached = cache.current.get(target);
    if (cached) {
      playFrame(cached);
      setLoading(false);
      setStep(target);
      return;
    }
    setLoading(true);
    try {
      const from = Math.max(0, Math.floor(target / 32) * 32 - 1);
      const mode = selected.review_available ? 'all' : 'self';
      const value = await client.request<ReplayPage>(
        `/v1/review/${encodeURIComponent(selected.id)}?hand_id=${encodeURIComponent(selectedHand.hand_id)}&mode=${mode}&from=${from}&limit=33`,
      );
      if (!alive.current || serial !== request.current) return;
      if (
        value.session_id !== selected.id ||
        value.hand_id !== selectedHand.hand_id ||
        value.start_step !== selectedHand.start_step ||
        value.mode !== mode ||
        !value.frames.some((frame) => frame.step === target)
      )
        throw new Error('回放数据与请求不一致');
      for (const frame of value.frames) {
        if (
          !Number.isInteger(frame.step) ||
          frame.step < 0 ||
          frame.step >= selectedHand.steps ||
          frame.session_step !== value.start_step + frame.step ||
          frame.revision !== frame.session_step + 1 ||
          !frame.views.length
        )
          throw new Error('回放步骤格式错误');
        replayView(value, frame, frame.views[0].seat, true);
      }
      for (const frame of value.frames) cache.current.set(frame.step, frame);
      while (cache.current.size > 96) cache.current.delete(cache.current.keys().next().value!);
      playFrame(cache.current.get(target)!);
      setPage(value);
      setStep(target);
      setSeat((previous) =>
        value.frames[0].views.some((view) => view.seat === previous)
          ? previous
          : (value.frames[0].views.find((view) =>
              value.members.some((member) => member.seat === view.seat && member.user === user),
            )?.seat ?? value.frames[0].views[0].seat),
      );
    } catch (error) {
      if (alive.current && serial === request.current) {
        setError(error instanceof Error ? error.message : '加载回放失败');
        setPlaying(false);
      }
    } finally {
      if (alive.current && serial === request.current) setLoading(false);
    }
  };
  const frame = cache.current.get(step);
  const latestDiscard = useMemo(() => replayDiscard(cache.current, step), [page, step]);
  const current =
    page && frame && seat ? replayView(page, frame, seat, all && page.mode === 'all') : undefined;
  const cue = page && frame ? replayCue(page, frame, cache.current.get(step - 1)) : '';
  const winMoment = useWinMoment(
    current?.view.observation.public,
    `${record?.id}-${hand?.hand_id}-${step}`,
  );
  useEffect(() => {
    if (!playing || loading || !hand) return;
    if (step >= hand.steps - 1) {
      setPlaying(false);
      return;
    }
    const timer = setTimeout(
      () => void seek(step + 1, undefined, true),
      cue === '响应处理' ? 0 : speed,
    );
    return () => clearTimeout(timer);
  }, [playing, loading, step, record?.id, hand?.hand_id, hand?.steps, speed, cue]);
  const clearPlayer = () => {
    onSilence();
    request.current++;
    cache.current.clear();
    setPage(undefined);
    setPlaying(false);
    setLoading(false);
    setError('');
    setStep(0);
    setControlsVisible(true);
  };
  const openRecord = (value: ReplayRecord) => {
    clearPlayer();
    setHand(undefined);
    setCatalog(undefined);
    setCancelledTable(undefined);
    setSeat('');
    setAll(value.review_available);
    setRecord(value);
    void loadHands(value);
  };
  const openHand = (value: ReplayHand) => {
    clearPlayer();
    setHand(value);
    void seek(0, value);
  };
  const backHands = () => {
    clearPlayer();
    setHand(undefined);
  };
  const backRecords = () => {
    clearPlayer();
    setHand(undefined);
    setCatalog(undefined);
    setCancelledTable(undefined);
    setRecord(undefined);
  };
  const engine = record?.binding.descriptor.engine_id ?? '';
  const cancelled = record?.status === 'cancelled';
  const scoresTitle = cancelled ? '解散时成绩' : '整场累计成绩';
  const finalScores = cancelled
    ? (cancelledTable?.players ?? [])
    : record
      ? replayFinalScores(record)
      : [];
  const handIndex = catalog?.hands.findIndex((value) => value.hand_id === hand?.hand_id) ?? -1;
  return (
    <dialog
      className={`replay-dialog ${hand ? 'is-playing replay-player' : ''}`}
      ref={dialog}
      aria-label="对局记录与回放"
      onCancel={onClose}
      data-table-layout={viewport.layout}
      style={hand ? { height: viewport.height } : undefined}
    >
      <header className="replay-heading">
        <h2 className={hand ? 'visually-hidden' : undefined}>
          {hand ? replayHandTitle(hand, engine) : record ? '牌局列表' : '对局记录'}
        </h2>
        <div>
          {hand && (
            <button aria-label="返回牌局列表" title="返回牌局列表" onClick={backHands}>
              <ReplayIcon name="back" />
            </button>
          )}
          {record && !hand && (
            <button aria-label="返回场次列表" title="返回场次列表" onClick={backRecords}>
              返回场次列表
            </button>
          )}
          {hand && (
            <button
              aria-label={viewport.isFullscreen ? '退出全屏' : '进入全屏'}
              title={viewport.hint || (viewport.isFullscreen ? '退出全屏' : '进入全屏')}
              onClick={() => void viewport.toggleFullscreen()}
            >
              <ReplayIcon name="fullscreen" />
            </button>
          )}
          {hand && (
            <button
              aria-label={controlsVisible ? '隐藏回放操作' : '显示回放操作'}
              title={controlsVisible ? '隐藏回放操作' : '显示回放操作'}
              aria-pressed={!controlsVisible}
              onClick={() => setControlsVisible((value) => !value)}
            >
              <ReplayIcon name={controlsVisible ? 'eye' : 'eye-off'} />
            </button>
          )}
          {hand && catalog && finalScores.length > 0 && (
            <details name="replay-popover" className="replay-settings replay-final-scores">
              <summary aria-label={scoresTitle} title={scoresTitle}>
                <ReplayIcon name="trophy" />
              </summary>
              <div className="replay-controls">
                <FinalScores
                  standings={finalScores}
                  members={catalog.members}
                  leping={engine === 'leping'}
                  cancelled={cancelled}
                  pool={cancelledTable ? cancelledTable.riichi_sticks * 1000 : undefined}
                />
              </div>
            </details>
          )}
          {hand && (
            <details name="replay-popover" className="replay-settings">
              <summary aria-label="回放设置" title="回放设置">
                <ReplayIcon name="settings" />
              </summary>
              <div className="replay-controls">
                <ReplayChoice
                  label="观看方位"
                  value={seat}
                  disabled={!page || loading}
                  options={(page?.members ?? [])
                    .filter(
                      (member) =>
                        page?.mode === 'all' ||
                        frame?.views.some((view) => view.seat === member.seat),
                    )
                    .map((member) => ({ value: member.seat, label: memberName(member) }))}
                  onChange={setSeat}
                />
                {record?.review_available && (
                  <ReplayChoice
                    label="回放模式"
                    value={all ? 'all' : 'player'}
                    options={[
                      { value: 'all', label: '四家明牌' },
                      { value: 'player', label: '玩家视角' },
                    ]}
                    onChange={(value) => setAll(value === 'all')}
                  />
                )}
                <ReplayChoice
                  label="播放速度"
                  value={String(speed)}
                  options={[
                    { value: '1500', label: '慢速' },
                    { value: '1000', label: '正常' },
                    { value: '400', label: '快速' },
                  ]}
                  onChange={(value) => setSpeed(Number(value))}
                />
              </div>
            </details>
          )}
          <button aria-label="关闭回放" title="关闭回放" onClick={onClose}>
            {hand ? <ReplayIcon name="close" /> : '关闭回放'}
          </button>
        </div>
      </header>
      {error && (
        <p role="alert" className="notice error">
          {error}
          <button
            disabled={loading}
            onClick={() =>
              hand
                ? void seek(targetStep.current)
                : record
                  ? void loadHands(record)
                  : void loadRecords()
            }
          >
            重试
          </button>
        </p>
      )}
      {!record ? (
        <section className="record-list" aria-label="对局记录列表">
          {loading && <p>正在加载记录…</p>}
          {!loading && !records.length && !error && <p>暂无对局记录</p>}
          {records.map((value) => (
            <article key={value.id} className="record-row">
              <div>
                <strong>
                  {value.binding.descriptor.engine_id === 'leping' ? '乐平麻将' : '日麻半庄'}
                </strong>
                <small>{value.id}</small>
                <span>
                  {{ ended: '已结束', running: '进行中', paused: '已暂停', cancelled: '已解散' }[
                    value.status
                  ] ?? value.status}{' '}
                  · {value.steps} 步{!value.review_available ? ' · 仅本人视角' : ''}
                </span>
              </div>
              <button disabled={!value.steps} onClick={() => openRecord(value)}>
                查看牌局
              </button>
            </article>
          ))}
        </section>
      ) : !hand ? (
        <section className="record-list" aria-label="单局列表">
          {catalog && finalScores.length > 0 && (
            <FinalScores
              standings={finalScores}
              members={catalog.members}
              leping={engine === 'leping'}
              cancelled={cancelled}
              pool={cancelledTable ? cancelledTable.riichi_sticks * 1000 : undefined}
            />
          )}
          {loading && <p>正在加载牌局…</p>}
          {!loading && catalog && !catalog.hands.length && <p>尚无已发牌牌局</p>}
          {catalog?.hands.map((value) => {
            const dealer = catalog.members.find(
              (member) => member.seat === value.progress.dealer_seat,
            );
            const other = Object.entries(value.changes)
              .filter(([account]) => !catalog.members.some((member) => member.seat === account))
              .reduce((total, [, change]) => total + change, 0);
            return (
              <article className="record-row hand-record-row" key={value.hand_id}>
                <div>
                  <strong>{replayHandTitle(value, engine)}</strong>
                  <span>
                    {dealer ? `庄家 ${memberName(dealer)} · ` : ''}
                    {replayHandResult(value, catalog)}
                  </span>
                  <small>
                    第 {value.number} 局 · {value.steps} 步 ·{' '}
                    {
                      {
                        completed: '已结算',
                        in_progress: '进行中',
                        paused: '已暂停',
                        interrupted: '已中止',
                      }[value.status]
                    }
                  </small>
                  {replayHandScores(value, catalog).map((summary) => (
                    <p className="hand-score-summary" key={summary}>
                      {summary}
                    </p>
                  ))}
                  <div className="hand-record-changes">
                    {catalog.members.map((member) => (
                      <span
                        key={member.seat}
                        className={(value.changes[member.seat] ?? 0) >= 0 ? 'positive' : 'negative'}
                      >
                        {memberName(member)} {(value.changes[member.seat] ?? 0) > 0 ? '+' : ''}
                        {value.changes[member.seat] ?? 0}
                        {engine === 'leping' ? '分' : '点'}
                      </span>
                    ))}
                    {other !== 0 && (
                      <span>
                        供托变化 {other > 0 ? '+' : ''}
                        {other}点
                      </span>
                    )}
                  </div>
                </div>
                <button disabled={loading} onClick={() => openHand(value)}>
                  回放
                </button>
              </article>
            );
          })}
        </section>
      ) : (
        <>
          <span className="visually-hidden" role="status" aria-label="回放动作">
            {loading ? '正在加载…' : cue}
          </span>
          {current ? (
            <Table
              key={`table-${record.id}-${hand.hand_id}-${seat}`}
              room={current.room}
              view={current.view}
              user={current.user}
              enabled={false}
              onAction={() => {}}
              autoWin={false}
              onAutoWin={() => {}}
              now={0}
              winMoment={winMoment.active}
              onFinishWin={winMoment.finish}
              review={{
                allHands: all && page?.mode === 'all',
                drawn: current.drawn,
                latestDiscard,
              }}
              reviewControls={
                <nav className="replay-navigation" aria-label="回放控制" hidden={!controlsVisible}>
                  <div className="replay-transport">
                    <button
                      aria-label="上一局"
                      title="上一局"
                      disabled={loading || handIndex <= 0}
                      onClick={() => catalog && openHand(catalog.hands[handIndex - 1])}
                    >
                      <ReplayIcon name="previous-hand" />
                    </button>
                    <button
                      aria-label="开局"
                      title="开局"
                      disabled={loading || step === 0}
                      onClick={() => {
                        setPlaying(false);
                        void seek(0);
                      }}
                    >
                      <ReplayIcon name="first" />
                    </button>
                    <button
                      aria-label="上一步"
                      title="上一步"
                      disabled={loading || step === 0}
                      onClick={() => {
                        setPlaying(false);
                        void seek(step - 1);
                      }}
                    >
                      <ReplayIcon name="previous" />
                    </button>
                    <button
                      aria-label={playing ? '暂停' : '播放'}
                      title={playing ? '暂停' : '播放'}
                      aria-pressed={playing}
                      disabled={loading || !current || step >= hand.steps - 1}
                      onClick={() => {
                        if (playing) onSilence();
                        setPlaying(!playing);
                      }}
                    >
                      <ReplayIcon name={playing ? 'pause' : 'play'} />
                    </button>
                    <button
                      aria-label="下一步"
                      title="下一步"
                      disabled={loading || step >= hand.steps - 1}
                      onClick={() => {
                        setPlaying(false);
                        void seek(step + 1, undefined, true);
                      }}
                    >
                      <ReplayIcon name="next" />
                    </button>
                    <button
                      aria-label="结尾"
                      title="结尾"
                      disabled={loading || step >= hand.steps - 1}
                      onClick={() => {
                        setPlaying(false);
                        void seek(hand.steps - 1);
                      }}
                    >
                      <ReplayIcon name="last" />
                    </button>
                    <button
                      aria-label="下一局"
                      title="下一局"
                      disabled={loading || !catalog || handIndex >= catalog.hands.length - 1}
                      onClick={() => catalog && openHand(catalog.hands[handIndex + 1])}
                    >
                      <ReplayIcon name="next-hand" />
                    </button>
                  </div>
                  <ReplayProgress
                    step={step}
                    total={hand.steps}
                    disabled={loading}
                    onPause={() => {
                      setPlaying(false);
                      onSilence();
                    }}
                    onSeek={(target) => {
                      void seek(target);
                    }}
                  />
                </nav>
              }
            />
          ) : (
            <div className="replay-empty">{loading ? '正在加载牌局…' : '暂时无法显示此步'}</div>
          )}

          {current &&
            !current.view.observation.public?.result &&
            step === hand.steps - 1 &&
            hand.status !== 'completed' && (
              <div className="replay-end-note" role="status" aria-label="回放记录结束">
                {
                  {
                    interrupted: '本局已中止，未结算',
                    paused: '本局已暂停，尚未结算',
                    in_progress: '已到当前记录末尾，本局尚未结束',
                  }[hand.status]
                }
              </div>
            )}
          {current?.view.observation.public?.result && !winMoment.active && (
            <details
              className="replay-result"
              key={`settlement-${record.id}-${hand.hand_id}-${step}`}
              open
            >
              <summary aria-label="本局结算详情" title="本局结算详情">
                <ReplayIcon name="list" />
                <span className="replay-result-caption">本局结算</span>
              </summary>
              <Result table={current.view.observation.public} room={current.room} />
            </details>
          )}
        </>
      )}
    </dialog>
  );
}

function ReplayChoice({
  label,
  value,
  options,
  disabled = false,
  onChange,
}: {
  label: string;
  value: string;
  options: { value: string; label: string }[];
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  return (
    <div className="replay-setting">
      <span>{label}</span>
      <div className="replay-choice" role="radiogroup" aria-label={label}>
        {options.map((option, index) => (
          <button
            key={option.value}
            role="radio"
            aria-checked={value === option.value}
            tabIndex={value === option.value ? 0 : -1}
            disabled={disabled}
            onClick={() => onChange(option.value)}
            onKeyDown={(event) => {
              const next =
                event.key === 'Home'
                  ? 0
                  : event.key === 'End'
                    ? options.length - 1
                    : ['ArrowRight', 'ArrowDown'].includes(event.key)
                      ? (index + 1) % options.length
                      : ['ArrowLeft', 'ArrowUp'].includes(event.key)
                        ? (index + options.length - 1) % options.length
                        : undefined;
              if (next === undefined) return;
              event.preventDefault();
              event.currentTarget.parentElement
                ?.querySelectorAll<HTMLButtonElement>('[role="radio"]')
                [next]?.focus();
              onChange(options[next].value);
            }}
          >
            {option.label}
          </button>
        ))}
      </div>
    </div>
  );
}

function ReplayProgress({
  step,
  total,
  disabled,
  onPause,
  onSeek,
}: {
  step: number;
  total: number;
  disabled: boolean;
  onPause: () => void;
  onSeek: (step: number) => void;
}) {
  const [draft, setDraft] = useState<string>();
  const cancelled = useRef(false);
  return (
    <label
      className="replay-progress"
      title="记录帧：含四家摸牌、出牌、响应与结算，并非个人出牌次数。输入帧号后按回车跳转，Esc 取消"
    >
      <input
        type="number"
        inputMode="numeric"
        aria-label="回放进度"
        aria-valuetext={`${step + 1}/${total}`}
        min={1}
        max={total}
        value={draft ?? step + 1}
        disabled={disabled}
        style={{ width: `${String(total).length + 0.3}ch` }}
        onFocus={(event) => {
          cancelled.current = false;
          onPause();
          event.currentTarget.select();
        }}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={(event) => {
          const value = Number(event.currentTarget.value);
          const skip = cancelled.current;
          cancelled.current = false;
          setDraft(undefined);
          if (
            !skip &&
            event.currentTarget.value !== '' &&
            Number.isInteger(value) &&
            value >= 1 &&
            value <= total &&
            value !== step + 1
          )
            onSeek(value - 1);
        }}
        onKeyDown={(event) => {
          if (event.key === 'Enter' || event.key === 'Escape') {
            event.preventDefault();
            cancelled.current = event.key === 'Escape';
            event.currentTarget.blur();
          }
        }}
      />
      <span aria-hidden="true">/{total}</span>
    </label>
  );
}

type ReplayIconName =
  | 'back'
  | 'trophy'
  | 'eye'
  | 'eye-off'
  | 'list'
  | 'close'
  | 'fullscreen'
  | 'settings'
  | 'previous-hand'
  | 'next-hand'
  | 'first'
  | 'last'
  | 'previous'
  | 'next'
  | 'play'
  | 'pause';
function ReplayIcon({ name }: { name: ReplayIconName }) {
  const paths: Record<ReplayIconName, string> = {
    eye: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12zM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
    'eye-off':
      'M3 3l18 18M9 5.5A12 12 0 0 1 12 5c6 0 10 7 10 7a20 20 0 0 1-3 4M6 6a22 22 0 0 0-4 6s4 7 10 7a12 12 0 0 0 5-1M10 10a3 3 0 0 0 4 4',
    trophy:
      'M8 3h8v6a4 4 0 0 1-8 0V3zM8 5H4v2a5 5 0 0 0 5 5M16 5h4v2a5 5 0 0 1-5 5M12 13v5M8 21h8M9 18h6v3',
    back: 'M14 5l-7 7 7 7',
    list: 'M7 6h13M7 12h13M7 18h13M3 6h.1M3 12h.1M3 18h.1',
    close: 'M6 6l12 12M18 6L6 18',
    fullscreen: 'M8 4H4v4M16 4h4v4M4 16v4h4M20 16v4h-4',
    settings: 'M4 6h16M4 12h16M4 18h16M9 3v6M15 9v6M9 15v6',
    'previous-hand': 'M4 5v14M13 6l-6 6 6 6M21 6l-6 6 6 6',
    'next-hand': 'M20 5v14M11 6l6 6-6 6M3 6l6 6-6 6',
    first: 'M5 5v14M18 6l-8 6 8 6',
    last: 'M19 5v14M6 6l8 6-8 6',
    previous: 'M15 5l-9 7 9 7',
    next: 'M9 5l9 7-9 7',
    play: 'M7 4l13 8-13 8z',
    pause: 'M8 5v14M16 5v14',
  };
  return (
    <svg
      viewBox="0 0 24 24"
      width="18"
      height="18"
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  );
}
