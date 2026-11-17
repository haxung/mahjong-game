import { useEffect, useRef, useState } from 'react';

type LockableOrientation = ScreenOrientation & {
  lock?: (orientation: 'landscape') => Promise<void>;
};
function dimensions() {
  const viewport = window.visualViewport;
  return {
    width: viewport?.scale === 1 ? viewport.width : window.innerWidth,
    height: viewport?.scale === 1 ? viewport.height : window.innerHeight,
  };
}

export function usePlayViewport(playing: boolean) {
  const [size, setSize] = useState(dimensions);
  const [message, setMessage] = useState('');
  const [isFullscreen, setFullscreen] = useState(!!document.fullscreenElement);
  const active = useRef(playing);
  const locked = useRef(false);
  const ownedFullscreen = useRef(false);
  const entering = useRef(false);
  const interactionAttempted = useRef(false);
  const mobile =
    window.matchMedia('(pointer: coarse)').matches && Math.min(size.width, size.height) <= 900;
  useEffect(() => {
    const update = () => setSize(dimensions());
    const fullscreenChanged = () => {
      setFullscreen(!!document.fullscreenElement);
      update();
    };
    window.addEventListener('resize', update);
    window.visualViewport?.addEventListener('resize', update);
    document.addEventListener('fullscreenchange', fullscreenChanged);
    return () => {
      window.removeEventListener('resize', update);
      window.visualViewport?.removeEventListener('resize', update);
      document.removeEventListener('fullscreenchange', fullscreenChanged);
    };
  }, []);
  const unlock = () => {
    if (locked.current) {
      screen.orientation?.unlock();
      locked.current = false;
    }
  };
  const enter = async () => {
    if (!active.current || entering.current) return;
    entering.current = true;
    try {
      if (!document.fullscreenElement && document.documentElement.requestFullscreen) {
        try {
          await document.documentElement.requestFullscreen();
          ownedFullscreen.current = true;
        } catch {
          if (!mobile) setMessage('浏览器未允许自动全屏，可点击重试。');
        }
      }
      if (!active.current) {
        if (ownedFullscreen.current && document.fullscreenElement) await document.exitFullscreen();
        ownedFullscreen.current = false;
        return;
      }
      if (mobile) {
        const orientation = screen.orientation as LockableOrientation | undefined;
        try {
          if (!orientation?.lock) throw new Error('unsupported');
          await orientation.lock('landscape');
          if (!active.current) {
            orientation.unlock();
            return;
          }
          locked.current = true;
          setMessage('');
        } catch {
          setMessage('可手动旋转设备，牌桌会随屏幕适配。');
        }
      }
    } catch {
      setMessage('当前浏览器不支持全屏，可继续直接游玩。');
    } finally {
      entering.current = false;
    }
  };
  useEffect(() => {
    active.current = playing;
    interactionAttempted.current = false;
    if (playing) void enter();
    const gesture = (event: MouseEvent) => {
      if (
        !playing ||
        entering.current ||
        interactionAttempted.current ||
        document.fullscreenElement ||
        !(event.target instanceof Element) ||
        !event.target.closest('.game-layout')
      )
        return;
      interactionAttempted.current = true;
      void enter();
    };
    document.addEventListener('click', gesture);
    return () => {
      active.current = false;
      document.removeEventListener('click', gesture);
      unlock();
      if (ownedFullscreen.current && document.fullscreenElement)
        void document.exitFullscreen().catch(() => {});
      ownedFullscreen.current = false;
    };
    // Rotation reflows the table without reacquiring fullscreen or an orientation lock.
  }, [playing, mobile]);
  const toggleFullscreen = async () => {
    interactionAttempted.current = true;
    setMessage('');
    if (document.fullscreenElement) {
      unlock();
      ownedFullscreen.current = false;
      try {
        await document.exitFullscreen();
      } catch {
        setMessage('可使用浏览器退出全屏。');
      }
    } else await enter();
  };
  return {
    ...size,
    mobile,
    isFullscreen,
    toggleFullscreen,
    layout: size.width / size.height >= 1.2 && size.height <= 600 ? 'wide' : 'stacked',
    hint: message,
  };
}
