import { projectSnapshot } from './leping';
import type { Command, Login, Snapshot } from './types';
import { actionCommand, autoWinAction, autoWinEligible, errors, requestID } from './game';

export interface ClientState {
  autoWin: boolean;
  login: Login | null;
  snapshot: Snapshot | null;
  connection: 'offline' | 'connecting' | 'ready' | 'stopped';
  error: string;
  pending: Command | null;
  sending: boolean;
}
export class APIError extends Error {
  constructor(public code: string) {
    super(errors[code] ?? code);
  }
}
export class GameClient {
  private state: ClientState = {
    autoWin: false,
    login: null,
    snapshot: null,
    connection: 'offline',
    error: '',
    pending: null,
    sending: false,
  };
  private listeners = new Set<() => void>();
  private socket: WebSocket | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | undefined;
  private retries = 0;
  private generation = 0;
  private autoScope = '';
  private autoTimer: ReturnType<typeof setTimeout> | undefined;
  private autoScheduled = '';
  private autoAttemptWindow = '';
  private autoPassWindow = '';
  private acceptedAction: Pick<Command, 'session_id' | 'decision_id'> | null = null;
  private acceptedContinuation: Pick<Command, 'session_id' | 'continuation_id'> | null = null;
  getState = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  private update(patch: Partial<ClientState>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((listener) => listener());
  }
  clearError = () => this.update({ error: '' });
  async login(user: string) {
    try {
      const login = await this.request<Login>('/v1/dev/login', {
        method: 'POST',
        body: JSON.stringify({ user }),
      });
      this.start(login);
      sessionStorage.setItem('mahjong-login', JSON.stringify(login));
    } catch (error) {
      this.update({ error: this.message(error) });
    }
  }
  restore() {
    try {
      const saved = JSON.parse(sessionStorage.getItem('mahjong-login') ?? 'null') as Login | null;
      if (saved?.token && saved.user && Date.parse(saved.expires_at) > Date.now()) {
        this.start(saved);
        const pending = JSON.parse(sessionStorage.getItem('mahjong-pending') ?? 'null');
        if (pending?.token === saved.token && pending.command?.request_id) {
          this.update({ pending: pending.command, error: '上次操作的结果未确认，请重试原请求。' });
        }
      }
    } catch {
      sessionStorage.removeItem('mahjong-login');
    }
  }
  private start(login: Login) {
    this.disconnect();
    this.retries = 0;
    this.autoPassWindow = '';
    this.autoAttemptWindow = '';
    this.acceptedAction = null;
    this.acceptedContinuation = null;
    this.update({ login, snapshot: null, pending: null, sending: false, error: '' });
    this.connect();
  }
  logout = () => {
    this.disconnect();
    sessionStorage.removeItem('mahjong-login');
    sessionStorage.removeItem('mahjong-pending');
    this.update({
      login: null,
      snapshot: null,
      pending: null,
      sending: false,
      connection: 'offline',
      error: '',
    });
  };
  private disconnect() {
    this.cancelAutoAction();
    this.autoScope = '';
    this.update({ autoWin: false });
    this.generation++;
    clearTimeout(this.retryTimer);
    this.socket?.close();
    this.socket = null;
  }
  reconnect = () => {
    this.disconnect();
    this.retries = 0;
    this.connect();
  };
  private connect() {
    const login = this.state.login;
    if (!login) return;
    const generation = ++this.generation;
    this.update({ connection: 'connecting' });
    const socket = new WebSocket(
      `${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/v1/ws`,
    );
    this.socket = socket;
    let sequence = 0;
    socket.onopen = () => {
      if (generation === this.generation)
        socket.send(JSON.stringify({ protocol_version: 'v1.0.0', token: login.token }));
    };
    socket.onmessage = (event) => {
      if (generation !== this.generation) return;
      try {
        const message = JSON.parse(event.data);
        if (
          message.type === 'snapshot' &&
          Number.isInteger(message.sequence) &&
          message.sequence > sequence
        ) {
          sequence = message.sequence;
          this.update({ snapshot: projectSnapshot(message.data, login.user), connection: 'ready' });
          this.actAutomatically();
        }
      } catch {
        this.update({ error: '无法解析服务端快照，请检查客户端版本' });
        socket.close();
      }
    };
    socket.onclose = () => {
      if (generation !== this.generation) return;
      this.cancelAutoAction();
      this.autoScope = '';
      this.update({ connection: 'connecting', autoWin: false });
      // Retries are bounded across successful reconnects to avoid fighting another tab's connection.
      if (this.retries >= 5) {
        this.update({
          connection: 'stopped',
          error: '连接已停止。可能已在其他窗口登录，请检查后重新连接。',
        });
        return;
      }
      const delay = Math.min(1000 * 2 ** this.retries++, 10000);
      this.retryTimer = setTimeout(() => {
        void this.checkAndReconnect(generation);
      }, delay);
    };
  }
  private async checkAndReconnect(generation: number) {
    try {
      await this.request('/v1/snapshot');
    } catch (error) {
      if (generation !== this.generation) return;
      if (error instanceof APIError && error.code === 'UNAUTHENTICATED') {
        this.update({ connection: 'stopped', error: error.message });
        return;
      }
    }
    if (generation === this.generation) this.connect();
  }
  async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const response = await fetch(path, {
      ...init,
      headers: {
        'Content-Type': 'application/json',
        ...(this.state.login ? { Authorization: `Bearer ${this.state.login.token}` } : {}),
        ...init.headers,
      },
      signal: AbortSignal.timeout(12000),
    });
    const data = await response.json().catch(() => {
      throw new Error(`HTTP ${response.status}：服务未返回 JSON`);
    });
    if (!response.ok) throw new APIError(data.code ?? `HTTP ${response.status}`);
    return data as T;
  }
  command = async (
    type: string,
    fields: Omit<Partial<Command>, 'type' | 'request_id' | 'protocol_version'> = {},
  ) => {
    return this.send({ ...fields, protocol_version: 'v1.0.0', request_id: requestID(), type });
  };
  send = async (command: Command) => {
    if (this.state.pending || this.state.connection !== 'ready') return;
    if (
      command.type === 'game.action' &&
      this.acceptedAction &&
      this.acceptedAction.session_id === command.session_id &&
      this.acceptedAction.decision_id === command.decision_id
    )
      return;
    if (
      command.type === 'game.continue' &&
      this.acceptedContinuation &&
      this.acceptedContinuation.session_id === command.session_id &&
      this.acceptedContinuation.continuation_id === command.continuation_id
    )
      return;
    try {
      sessionStorage.setItem(
        'mahjong-pending',
        JSON.stringify({ token: this.state.login?.token, command }),
      );
    } catch {
      this.update({ error: '无法保存待确认请求，请检查浏览器存储设置。' });
      return;
    }
    this.update({ pending: command });
    await this.submit(command);
  };
  retry = async () => {
    if (this.state.pending && !this.state.sending) await this.submit(this.state.pending);
  };
  private async submit(command: Command) {
    const login = this.state.login;
    this.update({ sending: true, error: '' });
    try {
      const result = await this.request<{ code: string }>('/v1/commands', {
        method: 'POST',
        body: JSON.stringify(command),
      });
      if (this.state.login !== login) return;
      if (result.code === 'SERVICE_UNAVAILABLE') throw new APIError(result.code);
      if (result.code === 'OK' && command.type === 'game.action')
        this.acceptedAction = { session_id: command.session_id, decision_id: command.decision_id };
      if (result.code === 'OK' && command.type === 'game.continue')
        this.acceptedContinuation = {
          session_id: command.session_id,
          continuation_id: command.continuation_id,
        };
      sessionStorage.removeItem('mahjong-pending');
      this.update({
        pending: null,
        sending: false,
        error: result.code === 'OK' ? '' : (errors[result.code] ?? result.code),
      });
    } catch (error) {
      if (this.state.login !== login) return;
      const definitive =
        error instanceof APIError &&
        !['SERVICE_UNAVAILABLE', 'HTTP 500', 'HTTP 502', 'HTTP 503', 'HTTP 504'].includes(
          error.code,
        );
      if (definitive) sessionStorage.removeItem('mahjong-pending');
      this.update({
        sending: false,
        pending: definitive ? null : command,
        error: definitive ? this.message(error) : '操作结果未确认，请用原请求重试。',
      });
    }
    this.actAutomatically();
  }
  private cancelAutoAction() {
    clearTimeout(this.autoTimer);
    this.autoTimer = undefined;
    this.autoScheduled = '';
  }
  setAutoWin = (enabled: boolean) => {
    this.cancelAutoAction();
    const context = this.autoContext();
    const allowed =
      enabled &&
      this.state.connection === 'ready' &&
      !!context &&
      autoWinEligible(context.room, context.view, this.state.login?.user ?? '');
    this.autoScope =
      allowed && context
        ? `${context.view.session_id}/${context.view.observation.public?.hand_id}`
        : '';
    this.update({ autoWin: allowed });
    this.actAutomatically();
  };
  private autoContext() {
    const snapshot = this.state.snapshot;
    const room = snapshot?.rooms?.find((room) => room.status === 'running');
    const view = snapshot?.views?.find((view) => view.session_id === room?.session_id);
    return room && view ? { room, view } : null;
  }
  private actAutomatically() {
    const context = this.autoContext();
    if (
      this.state.autoWin &&
      (!context ||
        !autoWinEligible(context.room, context.view, this.state.login?.user ?? '') ||
        this.autoScope !== `${context.view.session_id}/${context.view.observation.public?.hand_id}`)
    ) {
      this.cancelAutoAction();
      this.autoScope = '';
      this.update({ autoWin: false });
    }
    if (this.state.connection !== 'ready' || this.state.pending || !context) {
      this.cancelAutoAction();
      return;
    }
    const { room, view } = context;
    if (
      view.status !== 'running' ||
      !['riichi/v1.0.0', 'leping/v1.0.0'].includes(view.observation.version)
    )
      return;
    const passType = view.observation.version === 'leping/v1.0.0' ? 'leping.pass' : 'riichi.pass';
    const actions = view.observation.actions ?? [];
    const window = `${view.session_id}/${view.observation.public?.decision_id}`;
    if (
      ['response', 'kan_choice'].includes(view.observation.public?.phase ?? '') &&
      actions.length === 1 &&
      actions[0].action_type === passType
    ) {
      this.cancelAutoAction();
      if (this.autoPassWindow === window) return;
      this.autoPassWindow = window;
      void this.send(actionCommand(room, view, actions[0]));
      return;
    }
    const action = this.state.autoWin ? autoWinAction(view) : undefined;
    if (
      !action ||
      !view.observation.public?.decision_id ||
      this.autoAttemptWindow === window ||
      (this.acceptedAction?.session_id === view.session_id &&
        this.acceptedAction.decision_id === view.observation.public.decision_id)
    ) {
      this.cancelAutoAction();
      return;
    }
    const scheduled = `${window}/${action.action_id}`;
    if (this.autoScheduled === scheduled) return;
    this.cancelAutoAction();
    this.autoScheduled = scheduled;
    // Leave time for cancellation; only the current authoritative option may execute.
    this.autoTimer = setTimeout(() => {
      this.autoTimer = undefined;
      this.autoScheduled = '';
      const current = this.autoContext();
      if (
        !this.state.autoWin ||
        this.state.connection !== 'ready' ||
        this.state.pending ||
        !current ||
        this.autoScope !==
          `${current.view.session_id}/${current.view.observation.public?.hand_id}` ||
        `${current.view.session_id}/${current.view.observation.public?.decision_id}` !== window ||
        !autoWinEligible(current.room, current.view, this.state.login?.user ?? '')
      )
        return;
      const latest = autoWinAction(current.view);
      if (!latest || latest.action_id !== action.action_id) return;
      this.autoAttemptWindow = window;
      void this.send(actionCommand(current.room, current.view, latest));
    }, 400);
  }
  private message(error: unknown) {
    return error instanceof Error ? error.message : '网络请求失败';
  }
}
