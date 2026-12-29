import type React from "react";
import {tr} from "../../i18n/index.ts";
import {IconX} from "../v5/KubaiIcons";
export function CloseButton({ label, className = "", ...props }: Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, "children"> & { label?: string }) {
  return (
    <button type="button" {...props} aria-label={label ?? tr("关闭")} className={`u5-close ${className}`}>
      <IconX size={15} />
    </button>
  );
}

