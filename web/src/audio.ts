import type { ClientState } from './client';
import type { LepingTable } from './leping';
import type { PublicTable, View } from './types';

export type Sound =
  | 'tile-draw-1'
  | 'tile-draw-2'
  | 'tile-discard-3'
  | 'call-chi'
  | 'call-pon'
  | 'call-kan'
  | 'dice-roll'
  | 'ui-select'
  | 'ui-click'
  | 'ui-confirm'
  | 'ui-error'
  | 'ui-turn'
  | 'win'
  | 'draw-game'
  | 'match-end';

export const discardSound: Sound = 'tile-discard-3';

export interface AudioSettings {
  muted: boolean;
  music: number;
  effects: number;
}
export const defaultAudioSettings: AudioSettings = { muted: false, music: 0.18, effects: 0.55 };
export const audioSettingsKey = 'mahjong-audio-v1.0.0';
export function loadAudioSettings(): AudioSettings {
  try {
    const value = JSON.parse(localStorage.getItem(audioSettingsKey) ?? 'null');
    const volume = (n: unknown, fallback: number) =>
      typeof n === 'number' && Number.isFinite(n) && n >= 0 && n <= 1 ? n : fallback;
    return {
      muted: typeof value?.muted === 'boolean' ? value.muted : false,
      music: volume(value?.music, defaultAudioSettings.music),
      effects: volume(value?.effects, defaultAudioSettings.effects),
    };
  } catch {
    return { ...defaultAudioSettings };
  }
}

function actionable(view: View): string {
  const table = view.observation.public;
  return table?.decision_id &&
    !table.result &&
    (view.observation.actions ?? []).some((a) => !a.action_type.endsWith('.pass'))
    ? table.decision_id
    : '';
}

// Identify one confirmed structural change without guessing through skipped actions.
export function confirmedMeldSound(
  before: PublicTable | LepingTable,
  after: PublicTable | LepingTable,
): Sound | undefined {
  const changes = after.players.flatMap((player) => {
    const prior = before.players.find((row) => row.seat === player.seat);
    if (!prior) return [];
    const normalize = (meld: NonNullable<typeof player.melds>[number]) =>
      'Meld' in meld
        ? meld
        : {
            Meld: {
              Kind:
                (
                  { ankan: 'closed_kan', minkan: 'open_kan', kakan: 'added_kan' } as Record<
                    string,
                    string
                  >
                )[meld.kind] ?? meld.kind,
              Tiles: meld.tiles ?? [],
            },
          };
    const old = (prior.melds ?? []).map(normalize);
    const current = (player.melds ?? []).map(normalize);
    const same = (a: (typeof old)[number], b: (typeof old)[number]) =>
      a.Meld.Kind === b.Meld.Kind && a.Meld.Tiles.length === b.Meld.Tiles.length;
    if (old.length === current.length && old.every((meld, i) => same(meld, current[i]))) return [];
    if (current.length === old.length + 1 && old.every((meld, i) => same(meld, current[i])))
      return [current.at(-1)!.Meld.Kind];
    const changed = current.filter((meld, i) => !old[i] || !same(old[i], meld));
    if (
      current.length === old.length &&
      changed.length === 1 &&
      changed[0].Meld.Kind === 'added_kan'
    )
      return ['added_kan'];
    return ['unknown'];
  });
  if (changes.length !== 1) return undefined;
  return (
    {
      sequence: 'call-chi',
      chi: 'call-chi',
      triplet: 'call-pon',
      pon: 'call-pon',
      open_kan: 'call-kan',
      closed_kan: 'call-kan',
      added_kan: 'call-kan',
    } as Record<string, Sound>
  )[changes[0]];
}

// Full snapshots describe visible state, not an ordered action stream.
export class SoundTracker {
  private previous: { user: string; view: View } | undefined;
  private error = '';
  private initialized = false;
  private waitingRoom = '';
  private notifiedWindow = '';
  private pending: ClientState['pending'] = null;
  reset() {
    this.previous = undefined;
    this.error = '';
    this.pending = null;
    this.initialized = false;
    this.waitingRoom = '';
    this.notifiedWindow = '';
  }
  observe(state: ClientState, audible: boolean): Sound[] {
    if (!audible || !state.login || state.connection !== 'ready') {
      this.reset();
      return [];
    }
    const sounds: Sound[] = [];
    if (this.initialized && state.error && state.error !== this.error) sounds.push('ui-error');
    if (
      this.pending &&
      !state.pending &&
      !state.error &&
      !['game.action', 'game.continue'].includes(this.pending.type)
    )
      sounds.push('ui-confirm');
    this.initialized = true;
    this.pending = state.pending;
    this.error = state.error;
    const room = state.snapshot?.rooms?.find((r) => r.status !== 'closed');
    if (room?.status === 'waiting') this.waitingRoom = room.id;
    const view = state.snapshot?.views?.find((v) => v.session_id === room?.session_id);
    const table = view?.observation.public;
    const own = room?.members.find((m) => m.user === state.login?.user)?.seat;
    if (
      room?.status !== 'running' ||
      !view ||
      !table ||
      table.players?.length !== 4 ||
      own === undefined ||
      !['riichi/v1.0.0', 'leping/v1.0.0'].includes(view.observation.version) ||
      !['running', 'ended'].includes(view.status)
    ) {
      this.previous = undefined;
      return sounds;
    }
    const opening = this.waitingRoom === room.id;
    this.waitingRoom = '';
    const previous = this.previous;
    this.previous = { user: state.login.user, view };
    const oldView = previous?.view;
    const old = oldView?.observation.public;
    if (
      previous?.user !== state.login.user ||
      oldView?.session_id !== view.session_id ||
      oldView?.observation.version !== view.observation.version ||
      !old
    ) {
      this.notifiedWindow = actionable(view);
      if (opening && !table.result) sounds.push('dice-roll');
      return sounds;
    }
    if (old.hand_id !== table.hand_id) {
      this.notifiedWindow = actionable(view);
      if (table.hand_id && !table.result && table.players.length === 4) sounds.push('dice-roll');
      return sounds;
    }
    if (table.final?.length && !old.final?.length) return [...sounds, 'match-end'];
    if (table.result && !old.result)
      return [...sounds, table.result.winners?.length ? 'win' : 'draw-game'];
    if (table.result || old.result) return sounds;
    const deltas = table.players.map((player) => {
      const before = old.players.find((p) => p.seat === player.seat);
      const discards = player.discards ?? [];
      const prior = before?.discards ?? [];
      return before && prior.every((d, i) => discards[i]?.Tile === d.Tile)
        ? discards.length - prior.length
        : -1;
    });
    const discarded = deltas.reduce((a, b) => a + b, 0);
    // A jump over multiple discards has no reliable timing; establish a new baseline.
    if (deltas.some((d) => d < 0) || discarded > 1) {
      this.notifiedWindow = actionable(view);
      return sounds;
    }
    if (discarded === 1) sounds.push(discardSound);
    const meldSound = confirmedMeldSound(old, table);
    if (meldSound) sounds.push(meldSound);
    if (
      old.remaining - table.remaining === 1 &&
      table.players.some((player) => {
        const before = old.players.find((p) => p.seat === player.seat);
        return before && player.hand_count === before.hand_count + 1;
      })
    )
      sounds.push(table.remaining % 2 ? 'tile-draw-1' : 'tile-draw-2');
    const window = actionable(view);
    if (window && window !== this.notifiedWindow) {
      this.notifiedWindow = window;
      sounds.push('ui-turn');
    }
    return sounds;
  }
}

export class SoundPlayer {
  private unlocked = false;
  private musicWanted = false;
  private music: HTMLAudioElement | undefined;
  private effects = new Set<HTMLAudioElement>();
  constructor(
    private settings: AudioSettings,
    private report: (message: string) => void,
  ) {}
  configure(settings: AudioSettings) {
    this.settings = settings;
    if (settings.muted || settings.effects === 0) this.stopEffects();
    else for (const audio of this.effects) audio.volume = settings.effects;
    this.syncMusic();
  }
  unlock() {
    this.unlocked = true;
    this.report('');
    if (this.music?.error) this.music.load();
    this.syncMusic();
  }
  setMusic(wanted: boolean, preserveEffects = false) {
    this.musicWanted = wanted;
    if (!wanted && !preserveEffects) this.stopEffects();
    this.syncMusic();
  }
  private start(audio: HTMLAudioElement) {
    void audio.play().catch((error: unknown) => {
      if (error instanceof DOMException && error.name === 'AbortError') return;
      this.report('声音暂不可用，可点击“重试声音”。');
    });
  }
  private syncMusic() {
    if (!this.unlocked || !this.musicWanted || this.settings.muted || !this.settings.music) {
      this.music?.pause();
      return;
    }
    if (!this.music) {
      this.music = new Audio('/audio/bgm/bgm-shop-theme.mp3');
      this.music.loop = true;
      this.music.onerror = () => this.report('背景音乐加载失败，可点击“重试声音”。');
    }
    this.music.volume = this.settings.music;
    if (this.music.paused) this.start(this.music);
  }
  play(sound: Sound) {
    if (!this.unlocked || this.settings.muted || !this.settings.effects || document.hidden) return;
    if (['win', 'draw-game', 'match-end'].includes(sound)) this.stopEffects();
    if (this.effects.size >= 4) return;
    const audio = new Audio(`/audio/sfx/${sound}.mp3`);
    audio.volume = this.settings.effects;
    this.effects.add(audio);
    const release = () => this.effects.delete(audio);
    audio.onended = release;
    audio.onerror = () => {
      release();
      this.report('音效加载失败，可点击“重试声音”。');
    };
    void audio.play().catch((error: unknown) => {
      release();
      if (!(error instanceof DOMException && error.name === 'AbortError'))
        this.report('声音暂不可用，可点击“重试声音”。');
    });
  }
  private stopEffects() {
    for (const audio of this.effects) {
      audio.pause();
      audio.onended = null;
      audio.onerror = null;
    }
    this.effects.clear();
  }
  stop() {
    this.musicWanted = false;
    this.music?.pause();
    this.stopEffects();
  }
}
