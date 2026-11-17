import { useState } from 'react';
import type { GameClient } from './client';
import type { RoomPreview } from './types';

export function JoinRoom({ client, enabled }: { client: GameClient; enabled: boolean }) {
  const [code, setCode] = useState('');
  const [preview, setPreview] = useState<RoomPreview | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const valid = /^[0-9]{5,8}$/.test(code.trim());
  const submit = async () => {
    if (!enabled || busy || !valid) return;
    if (preview) {
      if (preview.joinable)
        await client.command('room.join', {
          room_id: preview.room_id,
          join_code: preview.join_code,
        });
      setPreview(null);
      return;
    }
    setBusy(true);
    setError('');
    try {
      setPreview(
        await client.request<RoomPreview>('/v1/rooms/resolve', {
          method: 'POST',
          body: JSON.stringify({ join_code: code.trim() }),
        }),
      );
    } catch (error) {
      setError(error instanceof Error ? error.message : '无法查找房间，请稍后重试');
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}
    >
      <label htmlFor="room-code-input">房间号</label>
      <div className="input-row">
        <input
          id="room-code-input"
          value={code}
          disabled={busy}
          onChange={(event) => {
            setCode(event.target.value);
            setPreview(null);
            setError('');
          }}
          inputMode="numeric"
          pattern="\s*[0-9]{5,8}\s*"
          placeholder="输入 5～8 位房间号"
          required
        />
        <button disabled={!enabled || busy || !valid || (preview !== null && !preview.joinable)}>
          {busy ? '查找中…' : preview ? '确认加入' : '查找房间'}
        </button>
      </div>
      {preview && (
        <div className="room-preview" role="status">
          <p>房主：{preview.host}</p>
          <p>
            {preview.count} / {preview.capacity} 人 ·{' '}
            {preview.status === 'waiting' ? '等待开场' : '对局进行中'}
          </p>
          {!preview.joinable && <p>当前无法加入，可稍后重新查找。</p>}
          <button type="button" disabled={busy || !enabled} onClick={() => setPreview(null)}>
            重新查找
          </button>
        </div>
      )}
      {error && <p role="alert">{error}</p>}
    </form>
  );
}
