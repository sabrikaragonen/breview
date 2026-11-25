import { useEffect, useRef, type ReactNode } from "react";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** the always visible control; receives the props to wire to its button */
  trigger: (p: { onClick: () => void; "aria-expanded": boolean; "aria-haspopup": "dialog" }) => ReactNode;
  label: string;
  children: ReactNode;
  align?: "left" | "right";
}

/** A small anchored popover: closes on Esc (without reaching the global Esc handler) and on a click outside. */
export function Popover({ open, onOpenChange, trigger, label, children, align = "right" }: Props) {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      onOpenChange(false);
    };
    const onDown = (e: MouseEvent) => {
      if (root.current && !root.current.contains(e.target as Node)) onOpenChange(false);
    };
    window.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open, onOpenChange]);
  return (
    <div className="pop-anchor" ref={root}>
      {trigger({ onClick: () => onOpenChange(!open), "aria-expanded": open, "aria-haspopup": "dialog" })}
      {open && (
        <div className={`pop pop-${align}`} role="dialog" aria-label={label}>
          {children}
        </div>
      )}
    </div>
  );
}
