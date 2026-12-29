import { tr } from "../../../i18n/index.ts";
import React,{useLayoutEffect,useMemo,useRef,useState} from "react";
function fmtChartPeak(val: number, unit: string): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return `0 ${unit}`;
  if (unit === "Mbps") {
    if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
    if (val >= 100) return `${val.toFixed(0)} Mbps`;
    if (val >= 1) return `${val.toFixed(1)} Mbps`;
    return `${Math.round(val * 1000)} Kbps`;
  }
  if (val >= 100) return `${val.toFixed(0)} ${unit}`;
  if (val >= 10) return `${val.toFixed(1)} ${unit}`;
  return `${val.toFixed(val < 1 ? 2 : 1)} ${unit}`;
}

export function rateSpanLabel(samples: { at: number }[]) {
  if (samples.length < 2) return "";
  const seconds = Math.round((samples[samples.length - 1].at - samples[0].at) / 1000);
  if (!Number.isFinite(seconds) || seconds <= 0) return "";
  return seconds < 60 ? tr("近 {0} 秒", seconds) : tr("近 {0} 分钟", Math.round(seconds / 60));
}

interface DualChartBar {
  x: number;
  down: number;
  up: number;
  measured: boolean;
}

function buildDualChartBars(safeDown: number[], safeUp: number[], measuredW: number, stretch: boolean) {
  const seriesLen = Math.max(safeDown.length, safeUp.length);
  const pitch = stretch && seriesLen > 0 ? measuredW / seriesLen : 3;
  const barW = stretch && seriesLen > 0 ? Math.max(2, Math.min(10, Math.floor(pitch * 0.68))) : 2;
  const slotCount = stretch && seriesLen > 0 ? seriesLen : Math.max(12, Math.floor((measuredW + 1) / pitch));
  const bars: DualChartBar[] = Array.from({ length: slotCount }, (_, i) => {
    const start = seriesLen < slotCount ? i - (slotCount - seriesLen) : Math.floor((i * seriesLen) / slotCount);
    const end = seriesLen < slotCount ? start + 1 : Math.floor(((i + 1) * seriesLen) / slotCount);
    let down = -1;
    let up = -1;
    for (let k = Math.max(0, start); k < end; k++) {
      down = Math.max(down, safeDown[k] ?? -1);
      up = Math.max(up, safeUp[k] ?? -1);
    }
    return { x: stretch ? Math.round((i + 0.5) * pitch * 10) / 10 : i * pitch + 1, down, up, measured: down >= 0 || up >= 0 };
  });
  return { pitch, barW, slotCount, bars };
}

// Omit upSeries for scalar sensors. An empty rate series is still directional.
export function DualAreaChart({
  downSeries,
  upSeries,
  xLabels = [],
  yMax: forcedYMax,
  unit = "Mbps",
  height = 200,
  stretch = false,
  timeLabels,
}: {
  downSeries: number[];
  upSeries?: number[];
  xLabels?: string[];
  yMax?: number;
  unit?: string;
  height?: number;
  stretch?: boolean;
  /** One time per sample, shown beside the rates of the bar under the pointer */
  timeLabels?: string[];
}) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const [measuredW, setMeasuredW] = useState(720);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  useLayoutEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const sync = () => {
      const w = Math.round(el.getBoundingClientRect().width);
      if (w > 40) setMeasuredW(w);
    };
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const svgH = Math.max(56, height - 20);
  const hasUp = upSeries !== undefined;

  const { peakDown, peakUp, pitch, barW, slotCount, bars, midY, downPath, upPath } =
    useMemo(() => {
      const sanitize = (arr: number[]) => arr.map((v) => (Number.isFinite(v) && v >= 0 ? v : -1));
      const safeDown = sanitize(downSeries);
      const safeUp = sanitize(upSeries ?? []);
      let maxDown = -1;
      for (let i = 0; i < safeDown.length; i++) if (safeDown[i] > maxDown) maxDown = safeDown[i];
      let maxUp = -1;
      for (let i = 0; i < safeUp.length; i++) if (safeUp[i] > maxUp) maxUp = safeUp[i];
      const maxAll = Math.max(0.01, forcedYMax ?? Math.max(maxDown, maxUp));

      const built = buildDualChartBars(safeDown, safeUp, measuredW, stretch);
      const center = Math.round(svgH / 2);
      const halfH = Math.max(8, center - 6);
      const fullH = Math.max(12, svgH - 8);
      const hasUpSeries = upSeries !== undefined;
      const barH = (val: number, maxH: number) =>
        val <= 0 ? 0 : Math.max(2, Math.sqrt(Math.min(1, val / maxAll)) * maxH);

      const dPath = built.bars
        .map((b) => {
          if (!b.measured) return "";
          const h = barH(b.down, hasUpSeries ? halfH : fullH);
          return h > 0
            ? hasUpSeries
              ? `M${b.x} ${center + 2}v${h.toFixed(1)}`
              : `M${b.x} ${svgH - 2}v${(-h).toFixed(1)}`
            : "";
        })
        .join("");

      const uPath = hasUpSeries
        ? built.bars
            .map((b) => {
              if (!b.measured) return "";
              const h = barH(b.up, halfH);
              return h > 0 ? `M${b.x} ${center - 2}v${(-h).toFixed(1)}` : "";
            })
            .join("")
        : "";

      return {
        peakDown: maxDown,
        peakUp: maxUp,
        pitch: built.pitch,
        barW: built.barW,
        slotCount: built.slotCount,
        bars: built.bars,
        midY: center,
        downPath: dPath,
        upPath: uPath,
      };
    }, [downSeries, upSeries, measuredW, svgH, stretch, forcedYMax]);

  const activeBar = hoverIdx !== null && bars[hoverIdx]?.measured ? bars[hoverIdx] : null;
  const activeTime =
    activeBar && hoverIdx !== null && timeLabels?.length
      ? timeLabels[Math.min(timeLabels.length - 1, Math.floor(((hoverIdx + 0.5) / slotCount) * timeLabels.length))]
      : undefined;

  const handlePointer = (e: React.PointerEvent<SVGSVGElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / Math.max(1, rect.width)));
    setHoverIdx(Math.max(0, Math.min(slotCount - 1, Math.floor((ratio * measuredW) / pitch))));
  };

  const peakSummary = hasUp
    ? tr("峰值 ↑ {0} / ↓ {1}", fmtChartPeak(peakUp, unit), fmtChartPeak(peakDown, unit))
    : peakDown > 0.001
      ? tr("峰值 {0}", fmtChartPeak(peakDown, unit))
      : "";

  return (
    <div className="relative flex w-full select-none flex-col">
      <div ref={wrapRef} className="relative w-full" style={{ height: svgH }}>
        {hasUp && peakDown < 0 && peakUp < 0 && (
          <span className="pointer-events-none absolute inset-0 flex items-center justify-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            <span className="bg-[var(--u5-canvas)] px-2">{tr("暂无采样")}</span>
          </span>
        )}
        <svg
          role={hasUp ? "img" : undefined}
          aria-label={hasUp ? tr("网速，上方上传，下方下载，{0}", peakSummary) : undefined}
          viewBox={`0 0 ${measuredW} ${svgH}`}
          width="100%"
          height={svgH}
          preserveAspectRatio="none"
          fill="none"
          className="block w-full cursor-crosshair touch-pan-y"
          onPointerMove={handlePointer}
          onPointerDown={handlePointer}
          onPointerLeave={() => setHoverIdx(null)}
          onPointerCancel={() => setHoverIdx(null)}
          onPointerUp={(e) => {
            if (e.pointerType !== "mouse") setHoverIdx(null);
          }}
        >
          {hasUp ? (
            <>
              <line x1={0} y1={Math.round(midY * 0.5)} x2={measuredW} y2={Math.round(midY * 0.5)} stroke="var(--u5-hairline)" strokeWidth={1} strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />
              <line x1={0} y1={midY} x2={measuredW} y2={midY} stroke="var(--u5-border)" strokeWidth={1} vectorEffect="non-scaling-stroke" />
              <line x1={0} y1={Math.round(svgH - midY * 0.5)} x2={measuredW} y2={Math.round(svgH - midY * 0.5)} stroke="var(--u5-hairline)" strokeWidth={1} strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />
            </>
          ) : (
            <>
              <line x1={0} y1={Math.round(svgH * 0.5)} x2={measuredW} y2={Math.round(svgH * 0.5)} stroke="var(--u5-hairline)" strokeWidth={1} strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />
              <line x1={0} y1={svgH - 1} x2={measuredW} y2={svgH - 1} stroke="var(--u5-border)" strokeWidth={1} vectorEffect="non-scaling-stroke" />
            </>
          )}
          {downPath && <path d={downPath} stroke={hasUp ? "var(--rate-down)" : "var(--u5-ok)"} strokeWidth={barW} strokeLinecap="butt" shapeRendering="crispEdges" vectorEffect="non-scaling-stroke" />}
          {upPath && <path d={upPath} stroke="var(--rate-up)" strokeWidth={barW} strokeLinecap="butt" shapeRendering="crispEdges" vectorEffect="non-scaling-stroke" />}
          {activeBar && (
            <line x1={activeBar.x} y1={2} x2={activeBar.x} y2={svgH - 2} stroke="var(--u5-ink-3)" strokeWidth={1} strokeDasharray="2 3" vectorEffect="non-scaling-stroke" />
          )}
        </svg>

        {activeBar ? (
          <div className={`u5-mono pointer-events-none absolute top-1.5 z-10 inline-flex items-center gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-border)] bg-[var(--u5-surface)]/95 px-2.5 py-1 text-[length:var(--u5-fs-xs)] shadow-sm backdrop-blur-xs ${activeBar.x > measuredW * 0.62 ? "left-1.5" : "right-1.5"}`}>
            {activeTime && <span className="text-[var(--u5-ink-2)]">{activeTime}</span>}
            {hasUp && <span className="font-medium text-[var(--rate-up)]">↑ {fmtChartPeak(activeBar.up, unit)}</span>}
            <span className={hasUp ? "font-medium text-[var(--rate-down)]" : "font-medium text-[var(--u5-ok)]"}>
              {hasUp && "↓ "}{fmtChartPeak(activeBar.down, unit)}
            </span>
          </div>
        ) : null}
      </div>

      {(xLabels.length > 0 || peakSummary) && (
        <div className="u5-mono mt-1 flex items-center justify-between gap-1 text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">
          {xLabels.length > 0 ? (
            xLabels.map((lbl, i) => (
              <span key={i} className={i === xLabels.length - 1 && peakSummary ? "relative inline-flex items-center gap-4" : undefined}>
                {i === xLabels.length - 1 && peakSummary && measuredW > 460 && (
                  <span className={`hidden whitespace-nowrap sm:inline ${measuredW > (xLabels.length - 1) * 235 ? "absolute right-full mr-4" : ""}`}>
                    {peakSummary}
                  </span>
                )}
                <span>{lbl}</span>
              </span>
            ))
          ) : (
            <span className="ml-auto">{peakSummary}</span>
          )}
        </div>
      )}
    </div>
  );
}

