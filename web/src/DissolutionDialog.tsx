import { useLayoutEffect, useRef, useState } from 'react';
import { memberName } from './game';
import type { Room } from './types';

export function DissolutionDialog({
  room,
  user,
  manual,
  enabled,
  onClose,
  onVote,
}: {
  room: Room;
  user: string;
  manual: boolean;
  enabled: boolean;
  onClose: () => void;
  onVote: () => void;
}) {
  const [dismissed, setDismissed] = useState('');
  const ballot = room.dissolution;
  const key = ballot
    ? JSON.stringify([
        room.id,
        room.session_id,
        ballot.presence_epoch,
        ballot.electorate,
        ballot.required,
      ])
    : '';
  const voters = room.members.filter((member) => room.votes?.[member.user]);
  const eligible = !!ballot?.electorate.includes(user);
  const notify = key !== dismissed && eligible && voters.length > 0 && !room.votes?.[user];
  if (!manual && !notify) return null;
  const close = () => {
    setDismissed(key);
    onClose();
  };
  return (
    <VoteDialog
      room={room}
      voters={voters.map(memberName)}
      user={user}
      enabled={enabled}
      onClose={close}
      onVote={() => {
        close();
        onVote();
      }}
    />
  );
}

function VoteDialog({
  room,
  voters,
  user,
  enabled,
  onClose,
  onVote,
}: {
  room: Room;
  voters: string[];
  user: string;
  enabled: boolean;
  onClose: () => void;
  onVote: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const element = dialog.current;
    const previous = document.activeElement as HTMLElement | null;
    element?.showModal();
    return () => {
      element?.close();
      previous?.focus();
    };
  }, []);
  return (
    <dialog
      ref={dialog}
      className="panel dissolution-dialog"
      aria-labelledby="dissolve-title"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
    >
      <h2 id="dissolve-title">{room.dissolution ? '有人发起解散投票' : '投票解散本场？'}</h2>
      {!!voters.length && (
        <p className="ballot-progress" aria-live="polite">
          {voters.join('、')} 已同意 · {voters.length} / {room.dissolution?.required} 票
        </p>
      )}
      <p>
        多数真人玩家同意后结束当前场次。单人练习可直接结束。保留已经提交的账目，不产生正常完赛成绩。
      </p>
      <p>暂不参与不会投票，也不会取消其他人的同意票。</p>
      <div className="input-row">
        <button autoFocus onClick={onClose}>
          暂不参与
        </button>
        <button
          className="danger"
          disabled={
            !enabled ||
            !!room.votes?.[user] ||
            (!!room.dissolution && !room.dissolution.electorate.includes(user))
          }
          onClick={onVote}
        >
          确认投同意票
        </button>
      </div>
    </dialog>
  );
}
