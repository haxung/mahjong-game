import type { RiichiSnapshot } from './observation';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GameClient } from './client';
import { lepingRoom, lepingView } from '../tests/leping.fixture';
import type { Action } from './types';

class Socket {
  static sockets: Socket[] = [];
  onopen?: () => void;
  onclose?: () => void;
  onmessage?: (event: { data: string }) => void;
  send = vi.fn();
  close = vi.fn();
  constructor() {
    Socket.sockets.push(this);
  }
  snapshot(sequence: number, data: unknown) {
    this.onmessage?.({ data: JSON.stringify({ type: 'snapshot', sequence, data }) });
  }
}
const login = { token: 'secret', user: 'alice', expires_at: '2099-01-01T00:00:00Z' };
const json = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status });
const pass: Action = { action_id: 'pass', action_type: 'riichi.pass', parameters: {} };
function responseSnapshot(
  actions: Action[] = [pass],
  decision = 'window',
  status = 'running',
  phase = 'response',
): RiichiSnapshot {
  return {
    rooms: [{ id: 'room', status: 'running', session_id: 'session' }],
    views: [
      {
        session_id: 'session',
        status,
        observation: {
          version: 'riichi/v1.0.0',
          public: { phase, decision_id: decision },
          actions,
        },
      },
    ],
  } as RiichiSnapshot;
}

describe('连接和确认', () => {
  let client: GameClient;
  let fetchMock: ReturnType<typeof vi.fn>;
  beforeEach(async () => {
    Socket.sockets = [];
    vi.stubGlobal('WebSocket', Socket);
    vi.stubGlobal('location', { protocol: 'https:', host: 'game.test' });
    vi.stubGlobal('sessionStorage', { setItem: vi.fn(), getItem: vi.fn(), removeItem: vi.fn() });
    fetchMock = vi.fn().mockResolvedValue(json(login));
    vi.stubGlobal('fetch', fetchMock);
    client = new GameClient();
    await client.login('alice');
    Socket.sockets[0].onopen?.();
    Socket.sockets[0].snapshot(1, { rooms: [] });
  });
  afterEach(() => {
    client.logout();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });
  it('认证首帧发送 token，旧连接及倒序快照不能覆盖当前状态', () => {
    const old = Socket.sockets[0];
    expect(JSON.parse(old.send.mock.calls[0][0])).toEqual({
      protocol_version: 'v1.0.0',
      token: 'secret',
    });
    old.snapshot(5, { rooms: [], marker: 'latest' });
    old.snapshot(4, { rooms: [], marker: 'stale' });
    expect(client.getState().snapshot).toHaveProperty('marker', 'latest');
    client.reconnect();
    old.snapshot(6, { rooms: [], marker: 'retired' });
    Socket.sockets[1].snapshot(1, { rooms: [], marker: 'new connection' });
    expect(client.getState().snapshot).toHaveProperty('marker', 'new connection');
  });
  it('损坏的待牌报文保留上个有效快照并报告解析错误', () => {
    const previous = client.getState().snapshot;
    Socket.sockets[0].snapshot(2, {
      rooms: [],
      views: [
        {
          session_id: 'broken',
          status: 'running',
          timers: [],
          observation: {
            version: 'riichi/v1.0.0',
            private: { hand: [], drawn: -1, discard_waits: { 108: [28] } },
          },
        },
      ],
    });
    expect(client.getState().snapshot).toBe(previous);
    expect(client.getState().error).toContain('无法解析服务端快照');
    expect(Socket.sockets[0].close).toHaveBeenCalledOnce();
  });
  it('局域网 HTTP 没有 randomUUID 时仍可提交不同的创建请求', async () => {
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) });
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    await client.command('room.create', { engine_id: 'riichi', config: {} });
    await client.command('room.create', { engine_id: 'riichi', config: {} });
    const commands = fetchMock.mock.calls.slice(1).map((call) => JSON.parse(call[1].body));
    expect(commands).toHaveLength(2);
    expect(commands[0]).toMatchObject({ type: 'room.create', engine_id: 'riichi' });
    expect(commands[0].request_id).toMatch(/^[0-9a-f]{32}$/);
    expect(commands[0].request_id).not.toBe(commands[1].request_id);
    expect(client.getState().pending).toBeNull();
  });
  it('确认丢失时阻止新命令，重试保持完全相同的请求', async () => {
    fetchMock
      .mockRejectedValueOnce(new TypeError('network failed'))
      .mockResolvedValueOnce(json({ code: 'OK' }));
    await client.command('room.create', { engine_id: 'riichi', config: {} });
    expect(client.getState().pending?.type).toBe('room.create');
    const originalBody = fetchMock.mock.calls[1][1].body;
    await client.command('room.join', { room_id: 'other' });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await client.retry();
    expect(fetchMock.mock.calls[2][1].body).toBe(originalBody);
    expect(client.getState().pending).toBeNull();
  });
  it('刷新页面后仍使用同一请求确认结果', async () => {
    const command = {
      protocol_version: 'v1.0.0',
      request_id: 'pending-id',
      type: 'room.create',
      engine_id: 'riichi',
      config: {},
    };
    vi.stubGlobal('sessionStorage', {
      getItem: (key: string) =>
        key === 'mahjong-login'
          ? JSON.stringify(login)
          : JSON.stringify({ token: login.token, command }),
      setItem: vi.fn(),
      removeItem: vi.fn(),
    });
    client.logout();
    client.restore();
    expect(client.getState().pending).toEqual(command);
    fetchMock.mockResolvedValueOnce(json({ code: 'OK' }));
    await client.retry();
    expect(JSON.parse(fetchMock.mock.calls.at(-1)![1].body)).toEqual(command);
    expect(client.getState().pending).toBeNull();
  });
  it('自动重连有上限，成功快照也不会让同账号争抢无限持续', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(() => Promise.resolve(json({ rooms: [] })));
    for (let i = 0; i < 5; i++) {
      Socket.sockets.at(-1)!.onclose?.();
      await vi.advanceTimersByTimeAsync(10000);
      Socket.sockets.at(-1)!.snapshot(1, { rooms: [] });
    }
    Socket.sockets.at(-1)!.onclose?.();
    expect(Socket.sockets).toHaveLength(6);
    expect(client.getState().connection).toBe('stopped');
  });
  it('只有过可选时自动提交原动作，同一窗口只提交一次', async () => {
    fetchMock.mockResolvedValueOnce(json({ code: 'OK' }));
    Socket.sockets[0].snapshot(2, responseSnapshot());
    await vi.waitFor(() => expect(client.getState().pending).toBeNull());
    expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toMatchObject({
      type: 'game.action',
      room_id: 'room',
      session_id: 'session',
      decision_id: 'window',
      action_id: 'pass',
      parameters: {},
    });
    Socket.sockets[0].snapshot(3, responseSnapshot());
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
  it.each(['riichi.chi', 'riichi.pon', 'riichi.minkan', 'riichi.ron', 'unknown.action'])(
    '有 %s 可选时保留手动选择',
    (action_type) => {
      Socket.sockets[0].snapshot(2, responseSnapshot([pass, { action_id: 'choice', action_type }]));
      expect(fetchMock).toHaveBeenCalledTimes(1);
    },
  );
  it.each(['paused', 'replay', 'cancelled'])('%s 视图不能自动过牌', (status) => {
    Socket.sockets[0].snapshot(2, responseSnapshot([pass], 'window', status));
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
  it('本人回合即使只返回过也不自动操作', () => {
    Socket.sockets[0].snapshot(2, responseSnapshot([pass], 'window', 'running', 'turn'));
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
  it('上一个命令确认前到达的新窗口，确认后继续自动过牌', async () => {
    let resolve!: (response: Response) => void;
    fetchMock
      .mockImplementationOnce(
        () =>
          new Promise<Response>((r) => {
            resolve = r;
          }),
      )
      .mockResolvedValueOnce(json({ code: 'OK' }));
    Socket.sockets[0].snapshot(2, responseSnapshot([pass], 'first'));
    Socket.sockets[0].snapshot(3, responseSnapshot([pass], 'second'));
    expect(fetchMock).toHaveBeenCalledTimes(2);
    resolve(json({ code: 'OK' }));
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    expect(JSON.parse(fetchMock.mock.calls[2][1].body).decision_id).toBe('second');
  });
  it('自动过牌确认丢失时保留原请求，不因新快照重复创建命令', async () => {
    fetchMock
      .mockRejectedValueOnce(new TypeError('network failed'))
      .mockResolvedValueOnce(json({ code: 'OK' }));
    Socket.sockets[0].snapshot(2, responseSnapshot());
    await vi.waitFor(() => expect(client.getState().sending).toBe(false));
    const body = fetchMock.mock.calls[1][1].body;
    Socket.sockets[0].snapshot(3, responseSnapshot());
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await client.retry();
    expect(fetchMock.mock.calls[2][1].body).toBe(body);
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
  it('出牌确认后，在新快照到达前连续提交也不重复发送', async () => {
    fetchMock.mockImplementation(() => Promise.resolve(json({ code: 'OK' })));
    const action = {
      room_id: 'room',
      session_id: 'session',
      decision_id: 'decision',
      action_id: 'discard',
    };
    await client.command('game.action', action);
    await client.command('game.action', action);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await client.command('game.action', { ...action, decision_id: 'next' });
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
  it('继续确认成功后，同一屏障不重复提交，新屏障仍可确认', async () => {
    fetchMock.mockImplementation(() => Promise.resolve(json({ code: 'OK' })));
    const target = { room_id: 'room', session_id: 'session', continuation_id: 'c1' };
    await client.command('game.continue', target);
    await client.command('game.continue', target);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await client.command('game.continue', { ...target, continuation_id: 'c2' });
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
  it('业务拒绝解除等待并提示稳定错误，不改变快照', async () => {
    fetchMock.mockResolvedValueOnce(json({ code: 'STALE_WINDOW' }));
    const snapshot = client.getState().snapshot;
    await client.command('game.action');
    expect(client.getState().pending).toBeNull();
    expect(client.getState().error).toBe('操作窗口已结束');
    expect(client.getState().snapshot).toBe(snapshot);
  });
  it('退出期间完成的旧请求不能写入新登录状态', async () => {
    let resolve!: (response: Response) => void;
    fetchMock.mockImplementationOnce(
      () =>
        new Promise<Response>((r) => {
          resolve = r;
        }),
    );
    const sending = client.command('room.create');
    client.logout();
    resolve(json({ code: 'STALE_WINDOW' }));
    await sending;
    expect(client.getState().error).toBe('');
    expect(client.getState().pending).toBeNull();
  });
  function tenpaiSnapshot(actions: Action[], decision = 'auto', phase = 'turn'): RiichiSnapshot {
    const snapshot = responseSnapshot(actions, decision, 'running', phase);
    Object.assign(snapshot.rooms![0], { members: [{ user: 'alice', seat: '0' }] });
    Object.assign(snapshot.views![0].observation.public!, {
      hand_id: 'hand1',
      players: [{ seat: '0', riichi: false }],
    });
    snapshot.views![0].observation.private = {
      hand: [0, 16],
      drawn: 16,
      tenpai: true,
      waits: 'Ag==',
      furiten: { discard: false, temporary: false, riichi: false, tiles: null },
    };
    return snapshot;
  }
  it('自动和牌默认关闭，只能听牌开启，开启优先合法和牌且同窗口仅提交一次', async () => {
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues.bind(crypto) });
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const ron: Action = { action_id: 'ron', action_type: 'riichi.ron' };
    const snapshot = tenpaiSnapshot([ron, pass], 'auto', 'response');
    Socket.sockets[0].snapshot(2, snapshot);
    await vi.advanceTimersByTimeAsync(1000);
    expect(client.getState().autoWin).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[1][1].body).action_id).toBe('ron');
    Socket.sockets[0].snapshot(3, snapshot);
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
  it('已立直也允许开启，并且真实断线立即关闭开关', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const snapshot = tenpaiSnapshot([
      { action_id: 'drawn', action_type: 'riichi.discard', parameters: { tiles: [16] } },
    ]);
    snapshot.views![0].observation.private!.tenpai = false;
    snapshot.views![0].observation.public!.players[0].riichi = true;
    Socket.sockets[0].snapshot(2, snapshot);
    client.setAutoWin(true);
    expect(client.getState().autoWin).toBe(true);
    Socket.sockets[0].onclose?.();
    expect(client.getState().autoWin).toBe(false);
    await vi.advanceTimersByTimeAsync(400);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
  it('只摸切服务端允许的摸入实体牌，取消开关立即撤销待执行操作', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const snapshot = tenpaiSnapshot([
      { action_id: 'hand', action_type: 'riichi.discard', parameters: { tiles: [0] } },
      { action_id: 'drawn', action_type: 'riichi.discard', parameters: { tiles: [16] } },
    ]);
    Socket.sockets[0].snapshot(2, snapshot);
    client.setAutoWin(true);
    client.setAutoWin(false);
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[1][1].body).action_id).toBe('drawn');
  });
  it('振听不会阻止合法自摸，响应时放弃吃碰杠，不能猜测不存在的和牌', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const snapshot = tenpaiSnapshot([
      { action_id: 'tsumo', action_type: 'riichi.tsumo' },
      { action_id: 'drawn', action_type: 'riichi.discard', parameters: { tiles: [16] } },
    ]);
    snapshot.views![0].observation.private!.furiten = {
      discard: true,
      temporary: true,
      riichi: false,
      tiles: 'Ag==',
    };
    Socket.sockets[0].snapshot(2, snapshot);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[1][1].body).action_id).toBe('tsumo');
    const response = tenpaiSnapshot(
      [{ action_id: 'pon', action_type: 'riichi.pon' }, pass],
      'response2',
      'response',
    );
    Socket.sockets[0].snapshot(3, response);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[2][1].body).action_id).toBe('pass');
  });
  it('失去听牌、新局或断线都会取消自动设置，旧窗口延时不能执行', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const action: Action = {
      action_id: 'drawn',
      action_type: 'riichi.discard',
      parameters: { tiles: [16] },
    };
    const snapshot = tenpaiSnapshot([action]);
    Socket.sockets[0].snapshot(2, snapshot);
    client.setAutoWin(true);
    snapshot.views![0].observation.private!.tenpai = false;
    Socket.sockets[0].snapshot(3, snapshot);
    await vi.advanceTimersByTimeAsync(1000);
    expect(client.getState().autoWin).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    client.setAutoWin(true);
    expect(client.getState().autoWin).toBe(false);
    snapshot.views![0].observation.private!.tenpai = true;
    Socket.sockets[0].snapshot(4, snapshot);
    client.setAutoWin(true);
    snapshot.views![0].observation.public!.hand_id = 'hand2';
    Socket.sockets[0].snapshot(5, snapshot);
    await vi.advanceTimersByTimeAsync(1000);
    expect(client.getState().autoWin).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    client.setAutoWin(true);
    client.reconnect();
    await vi.advanceTimersByTimeAsync(1000);
    expect(client.getState().autoWin).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
  it('自动提交确认丢失保留原请求，重复快照不生成第二个命令', async () => {
    vi.useFakeTimers();
    fetchMock.mockRejectedValueOnce(new TypeError('network failed'));
    const snapshot = tenpaiSnapshot([
      { action_id: 'drawn', action_type: 'riichi.discard', parameters: { tiles: [16] } },
    ]);
    Socket.sockets[0].snapshot(2, snapshot);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    const body = fetchMock.mock.calls[1][1].body;
    Socket.sockets[0].snapshot(3, snapshot);
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(client.getState().pending).not.toBeNull();
    fetchMock.mockResolvedValueOnce(json({ code: 'OK' }));
    await client.retry();
    expect(fetchMock.mock.calls[2][1].body).toBe(body);
  });
  it('乐平仅过牌的响应和杠开窗口自动确认，其他选项必须手动', async () => {
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const raw = lepingView();
    raw.observation.private!.tenpai = true;
    const room = lepingRoom();
    room.members[0].user = 'alice';
    raw.observation.public.phase = 'response';
    raw.observation.actions = [{ action_id: 'lpass', action_type: 'leping.pass', parameters: {} }];
    Socket.sockets[0].snapshot(2, { rooms: [room], views: [raw] });
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toMatchObject({
      decision_id: 'l1',
      action_id: 'lpass',
    });
    raw.observation.public.phase = 'kan_choice';
    raw.observation.public.decision_id = 'l2';
    raw.observation.actions = [
      { action_id: 'kanpass', action_type: 'leping.pass', parameters: {} },
    ];
    Socket.sockets[0].snapshot(3, { rooms: [room], views: [raw] });
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    raw.observation.public.decision_id = 'l3';
    raw.observation.actions.push({
      action_id: 'kanwin',
      action_type: 'leping.tsumo',
      parameters: {},
    });
    Socket.sockets[0].snapshot(4, { rooms: [room], views: [raw] });
    expect(fetchMock).toHaveBeenCalledTimes(3);
    client.setAutoWin(true);
    expect(client.getState().autoWin).toBe(true);
  });
  it('乐平仅听牌可启用，优先和牌否则摸切，过圈不绕过合法选项', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(async () => json({ code: 'OK' }));
    const raw = lepingView();
    const room = lepingRoom();
    room.members[0].user = 'alice';
    const push = (sequence: number) =>
      Socket.sockets[0].snapshot(sequence, { rooms: [room], views: [raw] });
    push(2);
    client.setAutoWin(true);
    expect(client.getState().autoWin).toBe(false);
    raw.observation.private!.tenpai = true;
    raw.observation.private!.blocked = true;
    push(3);
    client.setAutoWin(true);
    client.setAutoWin(false);
    await vi.advanceTimersByTimeAsync(500);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toMatchObject({
      action_id: 'discard124',
      parameters: { Kind: 'discard', Tiles: [124], Meld: 0 },
    });
    raw.observation.public.phase = 'response';
    raw.observation.public.decision_id = 'no-ron';
    raw.observation.actions = [
      {
        action_id: 'pon',
        action_type: 'leping.pon',
        parameters: { Kind: 'pon', Tiles: [0, 1], Meld: 0 },
      },
      {
        action_id: 'pass',
        action_type: 'leping.pass',
        parameters: { Kind: 'pass', Tiles: null, Meld: 0 },
      },
    ];
    push(4);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[2][1].body).action_id).toBe('pass');
    raw.observation.private!.blocked = false;
    raw.observation.public.decision_id = 'ron';
    raw.observation.actions = [
      {
        action_id: 'ron',
        action_type: 'leping.ron',
        parameters: { Kind: 'ron', Tiles: null, Meld: 0 },
      },
      {
        action_id: 'pass2',
        action_type: 'leping.pass',
        parameters: { Kind: 'pass', Tiles: null, Meld: 0 },
      },
    ];
    push(5);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[3][1].body).action_id).toBe('ron');
    raw.observation.public.decision_id = 'kan';
    raw.observation.public.phase = 'kan_choice';
    raw.observation.actions = [
      {
        action_id: 'kan',
        action_type: 'leping.tsumo',
        parameters: { Kind: 'tsumo', Tiles: null, Meld: 0 },
      },
    ];
    push(6);
    client.setAutoWin(false);
    await vi.advanceTimersByTimeAsync(500);
    expect(fetchMock).toHaveBeenCalledTimes(4);
    client.setAutoWin(true);
    await vi.advanceTimersByTimeAsync(400);
    expect(JSON.parse(fetchMock.mock.calls[4][1].body).action_id).toBe('kan');
    raw.observation.public.hand_id = 'new-hand';
    raw.observation.public.decision_id = 'new';
    push(7);
    expect(client.getState().autoWin).toBe(false);
    raw.observation.private!.tenpai = false;
    push(8);
    client.setAutoWin(true);
    expect(client.getState().autoWin).toBe(false);
  });
});
