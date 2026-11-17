import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { PublicTable, Room } from './types';
import { DoraWall } from './DoraWall';
import { Result } from './Result';

export function SettlementDialog({
  table,
  room,
  user,
  now,
  enabled,
  pending,
  sending,
  error,
  onContinue,
  onRetry,
}: {
  table: PublicTable;
  room: Room;
  user: string;
  now: number;
  enabled: boolean;
  pending: boolean;
  sending: boolean;
  error: string;
  onContinue: () => void;
  onRetry: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);
  const revealKey =
    !table.leping &&
    ['ron', 'tsumo'].includes(table.result?.reason ?? '') &&
    table.ura_indicators?.length
      ? table.result?.hand_id
      : undefined;
  const [revealed, setRevealed] = useState<string>();
  const showingUra = !!revealKey && revealed !== revealKey;
  useEffect(() => {
    if (!revealKey) return;
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setRevealed(revealKey);
      return;
    }
    const timer = window.setTimeout(() => setRevealed(revealKey), 2200);
    return () => window.clearTimeout(timer);
  }, [revealKey]);
  const continuation = room.continuation;
  const humans = room.members.filter((member) => !member.bot);
  const confirmed = !!continuation?.confirmed[user];
  const count = humans.filter((member) => continuation?.confirmed[member.user]).length;
  const seconds = continuation
    ? Math.max(0, Math.ceil((Date.parse(continuation.deadline) - now) / 1000))
    : null;
  return (
    <dialog
      ref={dialog}
      className="settlement-dialog"
      aria-label="本局结算"
      onCancel={(event) => event.preventDefault()}
    >
      <div className="settlement-body">
        {showingUra ? (
          <section className="ura-reveal-screen" aria-label="翻里宝牌">
            <span className="eyebrow">URA DORA</span>
            <h2>翻里宝牌</h2>
            <DoraWall table={table} animateUra />
          </section>
        ) : (
          <Result table={table} room={room} />
        )}
      </div>
      <div className="settlement-actions">
        <div>
          {continuation ? (
            <>
              <strong>{confirmed ? '已准备继续' : '本局已结算'}</strong>
              <small>
                {count} / {humans.length} 人已继续 · {seconds} 秒后自动继续
              </small>
            </>
          ) : (
            <strong>查看完成后继续</strong>
          )}
        </div>
        {pending && !sending ? (
          <button className="accent" onClick={onRetry}>
            重试上次操作
          </button>
        ) : (
          <button
            className="accent"
            disabled={!showingUra && (!enabled || confirmed)}
            onClick={showingUra ? () => setRevealed(revealKey) : onContinue}
          >
            {showingUra
              ? '查看牌型与点数'
              : sending
                ? '正在确认…'
                : confirmed
                  ? '等待其他玩家'
                  : table.final?.length
                    ? '完成本场'
                    : '继续'}
          </button>
        )}
      </div>
      {error && (
        <p className="settlement-error" role="alert">
          {error}
        </p>
      )}
    </dialog>
  );
}
