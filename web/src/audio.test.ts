import { afterEach, describe, expect, it, vi } from 'vitest';
import { defaultAudioSettings, loadAudioSettings, SoundPlayer, SoundTracker } from './audio';
import { replayTileSounds, type ReplayFrame } from './replay';
import type { ClientState } from './client';
import type { RiichiWireView } from './observation';
import type { PublicTable } from './types';

function fixture(version = 'riichi/v1.0.0'): ClientState {
  return {
    autoWin: false,
    connection: 'ready',
    login: { user: 'you', token: 'token', expires_at: '2099-01-01' },
    error: '',
    pending: null,
    sending: false,
    snapshot: {
      rooms: [
        {
          id: 'room',
          host: 'you',
          kind: 'friend',
          status: 'running',
          session_id: 'session',
          members: [{ user: 'you', seat: '0', ready: true }],
        },
      ],
      views: [
        {
          session_id: 'session',
          status: 'running',
          timers: [],
          observation: {
            version,
            public: {
              hand_id: 'hand',
              hand_number: 0,
              phase: 'turn',
              turn: '1',
              dealer: '0',
              remaining: 60,
              honba: 0,
              riichi_sticks: 0,
              indicators: [],
              decision_id: 'a',
              players: ['0', '1', '2', '3'].map((seat) => ({
                seat,
                points: 25000,
                hand_count: 13,
                riichi: false,
                double_riichi: false,
                melds: [],
                discards: [],
              })),
            },
            private: { hand: [0, 4], drawn: -1 },
            actions: [],
          },
        },
      ],
    },
  };
}
const table = (state: ClientState): PublicTable => state.snapshot!.views![0].observation.public!;
function observer(state: ClientState) {
  const tracker = new SoundTracker();
  return { tracker, observe: (audible = true) => tracker.observe(structuredClone(state), audible) };
}
afterEach(() => vi.unstubAllGlobals());

describe.each(['riichi/v1.0.0', 'leping/v1.0.0'])('%s snapshot audio', (version) => {
  it('only sounds on confirmed visible transitions; duplicate snapshots and private hints are silent', () => {
    const state = fixture(version),
      { observe } = observer(state);
    expect(observe()).toEqual([]);
    state.pending = { protocol_version: 'v1.0.0', request_id: '1', type: 'game.action' };
    expect(observe()).toEqual([]);
    table(state).players[1].discards!.push({ Tile: 28, Called: false, Declaration: false });
    expect(observe()).toEqual(['tile-discard-3']);
    expect(observe()).toEqual([]);
    state.snapshot!.views![0].observation.private!.drawn = 132;
    expect(observe()).toEqual([]);
    state.pending = null;
    expect(observe()).toEqual([]);
    table(state).players[1].discards![0].Called = true;
    table(state).players[2].melds!.push({
      Meld: { Kind: 'triplet', Tiles: [28, 29, 30] },
      From: 1,
      Discard: 0,
    });
    expect(observe()).toEqual(['call-pon']);
    table(state).remaining--;
    table(state).players[3].hand_count++;
    expect(observe()).toEqual(['tile-draw-1']);
    expect(observe()).toEqual([]);
  });
  it('resets on reconnect, replay, background, paused state, account and session changes', () => {
    const state = fixture(version),
      { observe } = observer(state);
    observe();
    state.connection = 'connecting';
    expect(observe()).toEqual([]);
    table(state).players[0].discards!.push({ Tile: 0, Called: false, Declaration: false });
    state.connection = 'ready';
    expect(observe()).toEqual([]);
    expect(observe(false)).toEqual([]);
    table(state).players[0].discards!.push({ Tile: 4, Called: false, Declaration: false });
    expect(observe()).toEqual([]);
    state.snapshot!.views![0].status = 'paused';
    expect(observe()).toEqual([]);
    state.snapshot!.views![0].status = 'running';
    expect(observe()).toEqual([]);
    state.login!.user = 'other';
    expect(observe()).toEqual([]);
    state.login!.user = 'you';
    expect(observe()).toEqual([]);
    state.snapshot!.rooms![0].session_id = 'next';
    state.snapshot!.views![0].session_id = 'next';
    expect(observe()).toEqual([]);
  });
  it('does not reconstruct multi-action jumps; notifies once for each meaningful window', () => {
    const state = fixture(version),
      { observe } = observer(state);
    observe();
    table(state).players[1].discards = [0, 4].map((Tile) => ({
      Tile,
      Called: false,
      Declaration: false,
    }));
    state.snapshot!.views![0].observation.actions = [
      { action_id: 'pon', action_type: 'riichi.pon' },
    ];
    expect(observe()).toEqual([]);
    expect(observe()).toEqual([]);
    table(state).decision_id = 'b';
    expect(observe()).toEqual(['ui-turn']);
    state.snapshot!.views![0].observation.actions = [
      { action_id: 'pass', action_type: 'riichi.pass' },
    ];
    expect(observe()).toEqual([]);
    state.snapshot!.views![0].observation.actions = [
      { action_id: 'pon', action_type: 'riichi.pon' },
    ];
    expect(observe()).toEqual([]);
  });
  it('plays one settlement sound, suppresses action sounds and never repeats on continue or reopening', () => {
    const state = fixture(version),
      { observe } = observer(state);
    observe();
    table(state).result = { hand_id: 'hand', reason: 'ron', winners: ['1', '2'], scores: [] };
    table(state).players[1].discards!.push({ Tile: 28, Called: false, Declaration: false });
    expect(observe()).toEqual(['win']);
    expect(observe()).toEqual([]);
    table(state).final = [{ seat: '1', rank: 1, points: 30000 }];
    expect(observe()).toEqual(['match-end']);
    expect(observe()).toEqual([]);
    table(state).hand_id = 'hand2';
    delete table(state).result;
    delete table(state).final;
    expect(observe()).toEqual(['dice-roll']);
    table(state).result = { hand_id: 'hand2', reason: 'exhaustive_draw', winners: [], scores: [] };
    expect(observe()).toEqual(['draw-game']);
  });
});
it('sounds on a locally observed waiting-room start, but not an already-running first snapshot', () => {
  const state = fixture(),
    { observe } = observer(state);
  state.snapshot!.rooms![0].status = 'waiting';
  expect(observe()).toEqual([]);
  state.snapshot!.rooms![0].status = 'running';
  expect(observe()).toEqual(['dice-roll']);
  expect(observe()).toEqual([]);
});
it('errors do not repeat and uncertain requests never produce confirmation', () => {
  const state = fixture(),
    { observe } = observer(state);
  observe();
  state.pending = { type: 'room.ready', protocol_version: 'v1.0.0', request_id: '1' };
  observe();
  state.error = 'unconfirmed';
  expect(observe()).toEqual(['ui-error']);
  expect(observe()).toEqual([]);
  state.error = '';
  observe();
  state.pending = null;
  expect(observe()).toEqual(['ui-confirm']);
});
it('uses safe preferences when storage is disabled or volumes are malformed', () => {
  vi.stubGlobal('localStorage', {
    getItem: () => JSON.stringify({ muted: true, music: -1, effects: '1' }),
  });
  expect(loadAudioSettings()).toEqual({ ...defaultAudioSettings, muted: true });
  vi.stubGlobal('localStorage', {
    getItem: () => {
      throw Error('blocked');
    },
  });
  expect(loadAudioSettings()).toEqual(defaultAudioSettings);
});
it('unlocks BGM after interaction, limits effects, stops on mute/background and handles rejected playback', async () => {
  const instances: FakeAudio[] = [];
  class FakeAudio {
    paused = true;
    volume = 1;
    loop = false;
    onended: (() => void) | null = null;
    onerror: (() => void) | null = null;
    play = vi.fn(() => {
      this.paused = false;
      return Promise.resolve();
    });
    pause = vi.fn(() => {
      this.paused = true;
    });
    constructor(public src: string) {
      instances.push(this);
    }
  }
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('document', { hidden: false });
  const report = vi.fn();
  const player = new SoundPlayer(defaultAudioSettings, report);
  player.setMusic(true);
  player.play('ui-click');
  expect(instances).toHaveLength(0);
  player.unlock();
  expect(instances[0].loop).toBe(true);
  expect(instances[0].paused).toBe(false);
  for (let i = 0; i < 8; i++) player.play('ui-click');
  expect(instances).toHaveLength(5);
  player.configure({ ...defaultAudioSettings, muted: true });
  expect(instances.every((a) => a.paused)).toBe(true);
  player.configure(defaultAudioSettings);
  expect(instances[0].paused).toBe(false);
  player.setMusic(false);
  expect(instances.every((a) => a.paused)).toBe(true);
  vi.stubGlobal('document', { hidden: true });
  player.play('win');
  expect(instances).toHaveLength(5);
  vi.stubGlobal('document', { hidden: false });
  player.play('win');
  instances.at(-1)!.onended?.();
  player.stop();
  instances[0].play.mockRejectedValueOnce(Error('blocked'));
  player.setMusic(true);
  await Promise.resolve();
  expect(report).toHaveBeenCalledWith(expect.stringContaining('重试声音'));
  player.setMusic(false);
  player.play('tile-draw-1');
  const replayEffect = instances.at(-1)!;
  player.setMusic(false, true);
  expect(replayEffect.paused).toBe(false);
  expect(instances[0].paused).toBe(true);
  player.setMusic(false);
  expect(replayEffect.paused).toBe(true);
});

it('准备态尚无玩家列表时不播放声音，也不打断快照更新', () => {
  const state = fixture();
  const tracker = new SoundTracker();
  const full = structuredClone(state.snapshot!.views![0]);
  state.snapshot!.views![0].status = 'preparing';
  state.snapshot!.views![0].observation.public = {} as PublicTable;
  expect(tracker.observe(state, true)).toEqual([]);
  state.snapshot!.views![0] = full;
  expect(tracker.observe(state, true)).toEqual([]);
});

it('两种玩法的出牌声不随座位或弃牌数量轮换', () => {
  for (const version of ['riichi/v1.0.0', 'leping/v1.0.0']) {
    const state = fixture(version);
    const { observe } = observer(state);
    observe();
    for (const [index, seat] of [0, 1, 0, 3, 0, 2].entries()) {
      table(state).players[seat].discards!.push({
        Tile: index * 4,
        Called: false,
        Declaration: false,
      });
      expect(observe().filter((sound) => sound.startsWith('tile-discard'))).toEqual([
        'tile-discard-3',
      ]);
    }
  }
});

describe.each(['riichi/v1.0.0', 'leping/v1.0.0'])('%s confirmed call cues', (version) => {
  it.each([
    ['sequence', 'call-chi'],
    ['chi', 'call-chi'],
    ['triplet', 'call-pon'],
    ['pon', 'call-pon'],
    ['closed_kan', 'call-kan'],
    ['open_kan', 'call-kan'],
    ['added_kan', 'call-kan'],
  ])('plays %s once in live and forward replay', (kind, sound) => {
    const state = fixture(version);
    const { observe } = observer(state);
    if (kind === 'added_kan')
      table(state).players[1].melds = [
        { Meld: { Kind: 'triplet', Tiles: [0, 1, 2] }, From: 0, Discard: 0 },
      ];
    observe();
    const before = structuredClone(state.snapshot!.views![0]);
    table(state).players[1].melds = [
      {
        Meld: { Kind: kind, Tiles: kind.includes('kan') ? [0, 1, 2, 3] : [0, 1, 2] },
        From: 0,
        Discard: 0,
      },
    ];
    expect(observe()).toEqual([sound]);
    expect(observe()).toEqual([]);
    const frame = (view: typeof before, step: number): ReplayFrame => ({
      step,
      session_step: step,
      revision: step,
      views: [{ seat: '0', observation: view.observation as RiichiWireView['observation'] }],
    });
    const old = frame(before, 0),
      current = frame(state.snapshot!.views![0], 1);
    expect(replayTileSounds(old, current)).toEqual([sound]);
    expect(replayTileSounds(current, old)).toEqual([]);
    expect(replayTileSounds(undefined, current)).toEqual([]);
    expect(replayTileSounds(old, { ...current, step: 5 })).toEqual([]);
  });
  it('does not call for options, proposals, multiple melds or reconnects', () => {
    const state = fixture(version);
    const { observe } = observer(state);
    observe();
    table(state).kan_proposal = { Seat: '1', Kind: 'kakan', Tile: 0 };
    expect(observe()).toEqual([]);
    for (const index of [1, 2])
      table(state).players[index].melds = [
        { Meld: { Kind: 'triplet', Tiles: [0, 1, 2] }, From: 0, Discard: 0 },
      ];
    expect(observe()).toEqual([]);
    state.connection = 'connecting';
    observe();
    table(state).players[3].melds = [
      { Meld: { Kind: 'open_kan', Tiles: [0, 1, 2, 3] }, From: 0, Discard: 0 },
    ];
    state.connection = 'ready';
    expect(observe()).toEqual([]);
  });
  it('replay plays one win cue for multiple winners and stays silent on repeated result', () => {
    const state = fixture(version);
    const before: ReplayFrame = {
      step: 0,
      session_step: 0,
      revision: 0,
      views: [
        {
          seat: '0',
          observation: structuredClone(
            state.snapshot!.views![0].observation,
          ) as RiichiWireView['observation'],
        },
      ],
    };
    table(state).result = { hand_id: 'hand', reason: 'ron', winners: ['1', '2'], scores: [] };
    const after: ReplayFrame = {
      step: 1,
      session_step: 1,
      revision: 1,
      views: [
        {
          seat: '0',
          observation: state.snapshot!.views![0].observation as RiichiWireView['observation'],
        },
      ],
    };
    expect(replayTileSounds(before, after)).toEqual(['win']);
    expect(replayTileSounds(after, { ...after, step: 2 })).toEqual([]);
  });
});
