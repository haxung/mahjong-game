import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

type Option = { value: string; label: string; disabled?: boolean };

export function Select({
  id,
  'aria-label': label,
  value,
  disabled = false,
  options,
  onChange,
}: {
  id?: string;
  'aria-label': string;
  value: string;
  disabled?: boolean;
  options: Option[];
  onChange: (value: string) => void;
}) {
  const listId = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [position, setPosition] = useState({ left: 0, top: 0, width: 0, maxHeight: 280 });
  const expanded = open && !disabled;
  const selected = options.findIndex((option) => option.value === value);
  const show = () => {
    setActive(
      selected >= 0 && !options[selected].disabled
        ? selected
        : options.findIndex((o) => !o.disabled),
    );
    setOpen(true);
  };
  const choose = (index: number) => {
    const option = options[index];
    if (!option || option.disabled) return;
    onChange(option.value);
    setOpen(false);
    trigger.current?.focus();
  };
  useLayoutEffect(() => {
    if (!expanded) return;
    const place = () => {
      const rect = trigger.current?.getBoundingClientRect();
      if (!rect) return;
      const viewport = window.visualViewport;
      const height = viewport?.height ?? innerHeight;
      const offset = viewport?.offsetTop ?? 0;
      const below = height + offset - rect.bottom - 12;
      const above = rect.top - offset - 12;
      const upward = below < 200 && above > below;
      const maxHeight = Math.max(44, Math.min(280, upward ? above : below));
      const menuHeight = Math.min(options.length * 44 + 12, maxHeight);
      const width = Math.min(Math.max(rect.width, 160), innerWidth - 24);
      setPosition({
        left: Math.max(12, Math.min(rect.left, innerWidth - width - 12)),
        top: upward ? rect.top - menuHeight - 6 : rect.bottom + 6,
        width,
        maxHeight,
      });
    };
    place();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    window.visualViewport?.addEventListener('resize', place);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
      window.visualViewport?.removeEventListener('resize', place);
    };
  }, [expanded, options.length]);
  useEffect(() => {
    if (!expanded) return;
    const dismiss = (event: PointerEvent) => {
      const node = event.target as Node;
      if (!trigger.current?.contains(node) && !menu.current?.contains(node)) setOpen(false);
    };
    document.addEventListener('pointerdown', dismiss);
    return () => document.removeEventListener('pointerdown', dismiss);
  }, [expanded]);
  useEffect(() => {
    if (disabled) setOpen(false);
  }, [disabled]);
  useEffect(() => {
    if (expanded) menu.current?.children[active]?.scrollIntoView({ block: 'nearest' });
  }, [active, expanded]);
  return (
    <span className="select-field">
      <button
        id={id}
        ref={trigger}
        className="select-trigger"
        type="button"
        role="combobox"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={expanded}
        aria-controls={expanded ? listId : undefined}
        aria-activedescendant={expanded && active >= 0 ? `${listId}-${active}` : undefined}
        disabled={disabled}
        onClick={() => (expanded ? setOpen(false) : show())}
        onBlur={() => setOpen(false)}
        onKeyDown={(event) => {
          if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
            event.preventDefault();
            if (!expanded) {
              show();
              return;
            }
            const available = options.flatMap((option, index) => (option.disabled ? [] : [index]));
            const current = available.indexOf(active);
            const next =
              event.key === 'Home'
                ? 0
                : event.key === 'End'
                  ? available.length - 1
                  : (current + (event.key === 'ArrowDown' ? 1 : -1) + available.length) %
                    available.length;
            setActive(available[next] ?? -1);
          } else if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            if (expanded) choose(active);
            else show();
          } else if (event.key === 'Escape') {
            if (expanded) event.stopPropagation();
            setOpen(false);
          }
        }}
      >
        <span>{options[selected]?.label ?? '请选择'}</span>
        <svg viewBox="0 0 16 16" aria-hidden="true">
          <path d="m4 6 4 4 4-4" />
        </svg>
      </button>
      {expanded &&
        createPortal(
          <div
            ref={menu}
            id={listId}
            role="listbox"
            aria-label={label}
            className="select-menu"
            style={position}
            onPointerDown={(event) => event.preventDefault()}
          >
            {options.map((option, index) => (
              <div
                key={option.value}
                id={`${listId}-${index}`}
                role="option"
                aria-selected={option.value === value}
                aria-disabled={option.disabled || undefined}
                data-value={option.value}
                data-active={index === active}
                onPointerMove={() => !option.disabled && setActive(index)}
                onClick={() => choose(index)}
              >
                <span>{option.label}</span>
                <span className="select-check" aria-hidden="true">
                  {option.value === value ? '✓' : ''}
                </span>
              </div>
            ))}
          </div>,
          document.body,
        )}
    </span>
  );
}
