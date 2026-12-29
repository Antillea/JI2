import { tr } from "../../../i18n/index.ts";
import React,{useEffect,useRef,useState} from "react";
import {IconCheck as Check,IconChevronDown as ChevronDown,IconChevronLeft as ChevronLeft} from "../KubaiIcons";
export function UniFiCheckbox({ checked, onChange, disabled = false, ariaLabel }: { checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean; ariaLabel?: string }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={(e) => { e.stopPropagation(); if (!disabled) onChange(!checked); }}
      className={`inline-flex h-[16px] w-[16px] shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] border transition ${
        checked ? "border-[var(--u5-blue)] bg-[var(--u5-blue)] text-white" : "border-[var(--u5-border)] bg-[var(--u5-surface)] text-transparent hover:border-[var(--u5-blue)]/70"
      } ${disabled ? "cursor-not-allowed opacity-50" : "cursor-pointer"}`}
    >
      <Check size={11} strokeWidth={3} />
    </button>
  );
}

/** Custom UniFi Dropdown Select */
export function UniFiSelect<T extends string>({
  value,
  onChange,
  options,
  disabled = false,
  ariaLabel,
  className = "",
  pill = false,
}: {
  value: T;
  onChange: (next: T) => void;
  options: Array<{ value: T; label: string; icon?: React.ReactNode }>;
  disabled?: boolean;
  ariaLabel?: string;
  className?: string;
  pill?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => { if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => { document.removeEventListener("pointerdown", onDown); document.removeEventListener("keydown", onKey); };
  }, [open]);

  const current = options.find((o) => o.value === value) ?? options[0];

  return (
    <div ref={rootRef} className={`relative inline-block ${className}`}>
      <button
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => !disabled && setOpen((v) => !v)}
        className={`inline-flex w-full items-center justify-between gap-2 h-[36px] min-h-[36px] md:h-[28px] md:min-h-[28px] rounded-[var(--u5-r-ctrl)] border border-[var(--u5-border)] bg-[var(--u5-surface)] text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)] transition hover:border-[var(--u5-blue)]/60 disabled:opacity-50 ${pill ? "px-3 md:px-2.5" : "px-2.5"}`}
      >
        <span className="flex min-w-0 items-center gap-1.5">{current?.icon}<span className="truncate">{current?.label ?? value}</span></span>
        <ChevronDown size={13} className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${open ? "rotate-180" : ""}`} />
      </button>

      {open && (
        <div role="listbox" className="absolute left-0 top-full z-40 mt-1.5 max-h-[260px] min-w-full overflow-y-auto rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] p-1 shadow-[0_10px_28px_rgba(15,23,42,0.12)]">
          {options.map((opt) => {
            const active = opt.value === value;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={active}
                onClick={() => { onChange(opt.value); setOpen(false); }}
                className={`flex w-full items-center justify-between gap-3 whitespace-nowrap rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[length:var(--u5-fs-sm)] transition ${active ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]" : "text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"}`}
              >
                <span className="flex min-w-0 items-center gap-1.5">{opt.icon}<span className="truncate">{opt.label}</span></span>
                {active && <Check size={12.5} className="shrink-0 text-[var(--u5-blue)]" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

/** Mobile Floating Top Header (Circular Back / Centered Title / Right Action) */
export function MobileGlassHeader({
  title,
  leadingIcon,
  onBack,
  backLabel = tr("返回"),
  left,
  right,
  className = "",
}: {
  title?: React.ReactNode;
  leadingIcon?: React.ReactNode;
  onBack?: () => void;
  backLabel?: string;
  left?: React.ReactNode;
  right?: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={`relative flex min-h-[44px] items-center justify-between gap-2 md:hidden ${className}`}>
      <div className="z-10 flex min-w-[38px] items-center">
        {onBack ? (
          <button type="button" onClick={onBack} aria-label={backLabel} className="u5-glass-btn">
            <ChevronLeft size={19} strokeWidth={2.1} />
          </button>
        ) : left}
      </div>
      {title != null && (
        <div className="pointer-events-none absolute inset-x-14 flex items-center justify-center gap-1.5">
          {leadingIcon && <span className="shrink-0">{leadingIcon}</span>}
          <span className="truncate text-[length:var(--u5-fs-lg)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">{title}</span>
        </div>
      )}
      <div className="z-10 flex min-w-[38px] items-center justify-end">{right}</div>
    </div>
  );
}

