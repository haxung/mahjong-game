import { useCallback, useEffect, useState } from 'react';
import type { GameClient } from './client';
import {
  audioSettingsKey,
  loadAudioSettings,
  SoundPlayer,
  SoundTracker,
  type Sound,
} from './audio';

export function useGameAudio(client: GameClient, replaying: boolean) {
  const [settings, setSettings] = useState(loadAudioSettings);
  const [message, setMessage] = useState('');
  const [player] = useState(() => new SoundPlayer(settings, setMessage));
  useEffect(() => {
    player.configure(settings);
    try {
      localStorage.setItem(audioSettingsKey, JSON.stringify(settings));
    } catch {
      // Storage may be disabled; sound settings still work for the current page.
    }
  }, [player, settings]);
  useEffect(() => {
    const tracker = new SoundTracker();
    const update = () => {
      const state = client.getState();
      const audible = !document.hidden && !replaying;
      const paused = state.snapshot?.views?.some((view) => view.status === 'paused');
      player.setMusic(
        audible && !!state.login && state.connection === 'ready' && !paused,
        replaying && !document.hidden && !!state.login,
      );
      for (const sound of tracker.observe(state, audible)) player.play(sound);
    };
    const unsubscribe = client.subscribe(update);
    document.addEventListener('visibilitychange', update);
    update();
    return () => {
      unsubscribe();
      document.removeEventListener('visibilitychange', update);
      player.stop();
    };
  }, [client, player, replaying]);
  const replaySound = useCallback(
    (sound: Sound) => {
      if (replaying) player.play(sound);
    },
    [player, replaying],
  );
  const stopReplay = useCallback(() => player.stop(), [player]);
  return {
    replaySound,
    stopReplay,
    unlock: () => player.unlock(),
    controls: (
      <details className="audio-controls">
        <summary>声音{message ? ' · 待重试' : settings.muted ? ' · 已静音' : ''}</summary>
        <div className="audio-panel">
          <label>
            <input
              type="checkbox"
              checked={settings.muted}
              onChange={(event) => setSettings({ ...settings, muted: event.target.checked })}
            />
            全部静音
          </label>
          <label>
            背景音乐
            <input
              aria-label="背景音乐音量"
              type="range"
              min="0"
              max="100"
              value={Math.round(settings.music * 100)}
              onChange={(event) =>
                setSettings({ ...settings, music: Number(event.target.value) / 100 })
              }
            />
          </label>
          <label>
            游戏音效
            <input
              aria-label="游戏音效音量"
              type="range"
              min="0"
              max="100"
              value={Math.round(settings.effects * 100)}
              onChange={(event) =>
                setSettings({ ...settings, effects: Number(event.target.value) / 100 })
              }
            />
          </label>
          <small>交互后播放 · 后台静音 · 回放支持摸打及吃碰杠和音效</small>
          {message && (
            <div role="status">
              {message}
              <button type="button" onClick={() => player.unlock()}>
                重试声音
              </button>
            </div>
          )}
          <a href="/audio/SOURCE.md" target="_blank" rel="noreferrer">
            音材来源 / CC0
          </a>
        </div>
      </details>
    ),
    interact: (target: EventTarget) => {
      player.unlock();
      if (!(target instanceof Element) || replaying) return;
      if (target.closest('.audio-controls')) return;
      const button = target.closest('button');
      if (!button || button.disabled) return;
      if (button.classList.contains('hand-tile')) {
        if (button.getAttribute('aria-pressed') !== 'true') player.play('ui-select');
      } else player.play('ui-click');
    },
  };
}
