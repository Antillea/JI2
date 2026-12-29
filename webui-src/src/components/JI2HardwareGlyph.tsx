/** Selected original HomeLab OS device illustrations (MIT); all other hardware removed. */
import { tr } from "../i18n/index.ts";
export type GlyphKind = "macbook" | "ipad" | "iphone" | "phone" | "tv" | "laptop" | "pc-tower";
const SCALE_MAP = { xs: "scale-[0.60]", sm: "scale-[0.76]", md: "scale-100", lg: "scale-[1.45]" } as const;
export function HardwareGlyph({kind,size="md"}:{kind:GlyphKind;size?:"xs"|"sm"|"md"|"lg"}){
const wrapClass=size==="xs"?"flex h-7 w-7 items-center justify-center":size==="sm"?"flex h-9 w-9 items-center justify-center":size==="lg"?"flex h-20 w-24 items-center justify-center":"flex h-12 w-14 items-center justify-center";
const inner=(()=>{switch(kind){
      case "macbook":
        return (
          <svg viewBox="0 0 56 44" className="h-10 w-12 drop-shadow-[0_3px_5px_rgba(15,23,42,0.15)]">
            <defs>
              <linearGradient id="hgMbScreen" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stopColor="#1d4ed8" />
                <stop offset="50%" stopColor="#6366f1" />
                <stop offset="100%" stopColor="#38bdf8" />
              </linearGradient>
            </defs>
            <rect x="10" y="6" width="36" height="24" rx="2.5" fill="#1e293b" stroke="#475569" strokeWidth="0.7" />
            <rect x="12" y="8" width="32" height="20" rx="1.2" fill="url(#hgMbScreen)" />
            <rect x="24.5" y="8" width="7" height="2" rx="0.8" fill="#0f172a" />
            <path d="M5 31.5 H51 L48.5 35 H7.5 Z" fill="#cbd5e1" stroke="#94a3b8" strokeWidth="0.6" />
            <rect x="23" y="31.5" width="10" height="1.2" rx="0.6" fill="#64748b" />
          </svg>
        );

      case "ipad":
        return (
          <svg viewBox="0 0 52 44" className="h-10 w-12 drop-shadow-[0_3px_5px_rgba(15,23,42,0.16)]">
            <defs>
              <linearGradient id="hgIpadScr" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0%" stopColor="#0ea5e9" />
                <stop offset="55%" stopColor="#6366f1" />
                <stop offset="100%" stopColor="#a855f7" />
              </linearGradient>
            </defs>
            <rect x="7" y="7" width="38" height="30" rx="4" fill="#1e293b" stroke="#64748b" strokeWidth="0.9" />
            <rect x="9.5" y="9.5" width="33" height="25" rx="2.2" fill="url(#hgIpadScr)" />
            <circle cx="26" cy="8.3" r="0.7" fill="#94a3b8" />
          </svg>
        );

      case "iphone":
        // iPhone Pro: titanium frame + Dynamic Island + deep blue-violet OLED
        return (
          <svg viewBox="0 0 36 48" className="h-10 w-8 drop-shadow-[0_3px_5px_rgba(15,23,42,0.18)]">
            <defs>
              <linearGradient id="hgIphoneScr" x1="0" y1="0" x2="0.6" y2="1">
                <stop offset="0%" stopColor="#0f172a" />
                <stop offset="48%" stopColor="#1e3a8a" />
                <stop offset="100%" stopColor="#38bdf8" />
              </linearGradient>
            </defs>
            <rect x="6.5" y="4.5" width="23" height="39" rx="5" fill="#1e293b" stroke="#94a3b8" strokeWidth="1" />
            <rect x="8.5" y="6.8" width="19" height="34.4" rx="3.4" fill="url(#hgIphoneScr)" />
            <rect x="14" y="8.4" width="8" height="2.2" rx="1.1" fill="#020617" />
            <rect x="14.5" y="38.5" width="7" height="1" rx="0.5" fill="#ffffff" opacity="0.55" />
          </svg>
        );

      case "phone":
        return (
          <svg viewBox="0 0 36 48" className="h-10 w-8 drop-shadow-[0_3px_5px_rgba(15,23,42,0.16)]">
            <rect x="6.5" y="4.5" width="23" height="39" rx="4.5" fill="#1e293b" stroke="#64748b" strokeWidth="0.9" />
            <rect x="8.5" y="6.8" width="19" height="34.4" rx="3" fill="#334155" />
            <circle cx="18" cy="9.2" r="1.1" fill="#0f172a" />
          </svg>
        );

      /* ==================== COMPUTERS & CONSOLES ==================== */
      case "tv":
        return (
          <svg viewBox="0 0 56 44" className="h-10 w-12 drop-shadow-sm" aria-label={tr("电视")}>
            <path d="m12 33-5 6m37-6 5 6" stroke="#475569" strokeWidth="2.4" strokeLinecap="round" />
            <rect x="3" y="5" width="50" height="30" rx="2" fill="#16212f" stroke="#475569" />
            <path d="M5 7h46v25H5z" fill="#4c86cb" />
            <path d="M5 25 18 15 32 26 45 12 51 17V32H5Z" fill="#aacff2" />
            <path d="M5 30 25 21 36 27 51 22V32H5Z" fill="#225085" />
            <circle cx="32" cy="14" r="3.5" fill="#fff0be" />
          </svg>
        );

      case "laptop":
        return (
          <svg viewBox="0 0 56 44" className="h-10 w-12 drop-shadow-sm" aria-label={tr("笔记本电脑")}>
            <rect x="8" y="5" width="40" height="27" rx="2" fill="#293544" stroke="#64748b" />
            <path d="M11 8h34v21H11z" fill="#1778c3" />
            <path d="M11 27 45 9v20H11Z" fill="#1459af" />
            <path d="M22 12h5v5h-5zm7 0h5v5h-5zm-7 7h5v5h-5zm7 0h5v5h-5z" fill="#e0f2fe" />
            <path d="M8 32h40l5 4-2 2H5l-2-2Z" fill="#91a2b7" stroke="#475569" />
            <path d="M22 35h12" stroke="#dce6ef" strokeWidth="2" />
          </svg>
        );

      case "pc-tower":
        return (
          <svg viewBox="0 0 48 48" className="h-10 w-11 drop-shadow-[0_3px_5px_rgba(15,23,42,0.16)]">
            <rect x="12" y="6" width="24" height="35" rx="3" fill="#1e293b" stroke="#475569" strokeWidth="1" />
            <rect x="15" y="10" width="18" height="18" rx="1.5" fill="#0f172a" />
            <circle cx="24" cy="19" r="5" fill="none" stroke="#38bdf8" strokeWidth="1.4" opacity="0.85" />
            <rect x="16" y="32" width="16" height="2" rx="1" fill="#3b82f6" />
            <circle cx="31" cy="37" r="1.3" fill="#22c55e" />
          </svg>
        );

}})();
return <div data-device-kind={kind} className={`shrink-0 ${wrapClass}`}><div className={SCALE_MAP[size]}>{inner}</div></div>
}
