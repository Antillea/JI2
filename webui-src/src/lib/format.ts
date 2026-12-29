const DASH="—";
function isValidNum(v:number|undefined|null):v is number{return typeof v==="number"&&Number.isFinite(v)}
export function fmtMbps(v: number | undefined | null): string {
  if (!isValidNum(v) || v < 0) return DASH;
  if (v === 0) return "0 Kbps";
  if (v >= 1000) return `${(v / 1000).toFixed(2)} Gbps`;
  if (v >= 100) return `${v.toFixed(0)} Mbps`;
  if (v >= 10) return `${v.toFixed(1)} Mbps`;
  if (v >= 1) return `${v.toFixed(2)} Mbps`;
  const kbps = v * 1000;
  if (kbps >= 10) return `${kbps.toFixed(0)} Kbps`;
  return `${kbps.toFixed(1)} Kbps`;
}

