"use client";

import { useEffect, useRef, useState } from "react";
import { Stamp } from "lucide-react";

const HOLD_MS = 900;

/**
 * A button that acts only after being held, so a ticket is not approved by a
 * stray click. Works with mouse, touch, Space and Enter.
 */
export default function HoldButton({ disabled, onConfirm, children }: {
  disabled?: boolean;
  onConfirm: () => void;
  children: React.ReactNode;
}) {
  const [holding, setHolding] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  function start() {
    if (disabled || timer.current) return;
    setHolding(true);
    timer.current = setTimeout(() => {
      cancel();
      onConfirm();
    }, HOLD_MS);
  }

  function cancel() {
    clearTimeout(timer.current);
    timer.current = undefined;
    setHolding(false);
  }

  useEffect(() => () => clearTimeout(timer.current), []);

  return (
    <button type="button" disabled={disabled}
      onPointerDown={(e) => e.button === 0 && start()}
      onPointerUp={cancel} onPointerLeave={cancel} onPointerCancel={cancel} onBlur={cancel}
      onKeyDown={(e) => {
        if (e.key !== " " && e.key !== "Enter") return;
        e.preventDefault();
        if (!e.repeat) start();
      }}
      onKeyUp={cancel}
      // Screen readers send a bare click with no pointer or key events.
      onClick={(e) => e.detail === 0 && !disabled && onConfirm()}
      className="relative touch-none overflow-hidden rounded-full bg-leaf px-6 py-3 text-sm font-semibold text-white select-none disabled:opacity-50">
      <span aria-hidden className="absolute inset-y-0 left-0 bg-ink/35"
        style={{ width: holding ? "100%" : "0%", transition: holding ? `width ${HOLD_MS}ms linear` : "width 150ms" }} />
      <span className="relative flex items-center gap-2">
        <Stamp className="size-4" aria-hidden /> {children}
      </span>
    </button>
  );
}
