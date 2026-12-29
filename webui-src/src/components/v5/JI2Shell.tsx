import { tr } from "../../i18n/index.ts";

import React, { useEffect, useRef, useState } from "react";
import {
  IconSearch,
  IconNetwork,
  IconRoute,
  IconHome,
  IconGrid,
  IconLaptop,
  IconPause,
  IconPlay,
  IconSettings,
  IconTimeMachine,
  type UIIconProps,
} from "./KubaiIcons";
type SnapshotFreshness="connecting"|"live"|"paused"|"stale";
import { useCompactLayout } from "../../hooks/useCompactLayout";




export type V5Module = "overview" | "clients" | "hardware" | "proxy" | "timeline" | "settings";

export interface TopTabItem {
  id: string;
  label: string;
}

interface UniFiShellProps {
  preview?: boolean;
  summary?: string;
  activeModule: V5Module;
  onSelectModule: (mod: V5Module) => void;
  tabs: TopTabItem[];
  activeTab: string;
  onSelectTab: (tabId: string) => void;
  live?: boolean;
  liveOffline?: boolean;
  freshness?: SnapshotFreshness;
  pausedForSpeed?: boolean;
  onToggleLive?: () => void;
  dark?: boolean;
  onToggleTheme?: () => void;
  onSearchGo: () => void;
  unreadAlarms?: number;
  mobileWhiteBg?: boolean;
  statusBar?: React.ReactNode;
  children: React.ReactNode;
}

const RAIL_PRIMARY: Array<{ id: V5Module; label: string; icon: React.ComponentType<UIIconProps> }> = [
  { id: "overview", label: "网络概览", icon: IconHome },
  { id: "clients", label: "网络终端", icon: IconLaptop },
  { id: "hardware", label: "网络与无线", icon: IconNetwork },
  { id: "proxy", label: "MTUN 隧道", icon: IconRoute },
];
const RAIL_SERVICES: Array<{ id: V5Module; label: string; icon: React.ComponentType<UIIconProps> }> = [
  { id: "timeline", label: "系统日志", icon: IconTimeMachine },
];
const MOBILE_DOCK_TABS: Array<{ id: V5Module; label: string; icon: React.ComponentType<UIIconProps> }> = [
  { id: "overview", label: "概览", icon: IconHome },
  { id: "hardware", label: "网络与无线", icon: IconNetwork },
  { id: "clients", label: "网络终端", icon: IconLaptop },
  { id: "proxy", label: "MTUN 隧道", icon: IconRoute },
  { id: "settings", label: "系统设置", icon: IconGrid },
];

function HalfMoonIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none">
      <circle cx="10" cy="10" r="7.5" stroke="currentColor" strokeWidth="1.6" />
      <path d="M10 2.5A7.5 7.5 0 0 1 10 17.5Z" fill="currentColor" />
    </svg>
  );
}

export function JI2Shell({
  preview = false,
  summary,
  activeModule,
  onSelectModule,
  tabs,
  activeTab,
  onSelectTab,
  live = true,
  liveOffline = false,
  freshness,
  pausedForSpeed = false,
  onToggleLive,
  dark = false,
  onToggleTheme,
  onSearchGo,
  unreadAlarms,
  mobileWhiteBg = false,
  statusBar,
  children,
}: UniFiShellProps) {
  // Mobile scroll-to-collapse floating bottom dock (collapses cleanly to compact bottom-center orb)
  const compact = useCompactLayout();

  const [scrollCollapsed, setDockCollapsed] = useState(false);
  const activeDockId: V5Module = MOBILE_DOCK_TABS.some((tab) => tab.id === activeModule)
    ? activeModule
    : "settings";
  const dockCollapsed = scrollCollapsed;
  const lastScrollRef = useRef(0);
  const mainRef = useRef<HTMLElement>(null);

  useEffect(() => {
    setDockCollapsed(false);
    lastScrollRef.current = window.scrollY;
    if (!compact) {
      mainRef.current?.scrollTo({ top: 0 });
    }
  }, [activeModule, activeTab, compact]);

  const handleBrandReload = () => onSelectModule("overview");

  useEffect(() => {
    if (!compact) return;
    const onScroll = () => {
      const y = window.scrollY;
      const delta = y - lastScrollRef.current;
      if (y < 40) {
        setDockCollapsed(false);
      } else if (delta > 18) {
        setDockCollapsed(true);
      } else if (delta < -14) {
        setDockCollapsed(false);
      }
      lastScrollRef.current = y;
    };
    const onRestore = () => {
      lastScrollRef.current = window.scrollY;
      setDockCollapsed(false);
    };
    window.addEventListener("homelab:scroll-restored", onRestore);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      window.removeEventListener("homelab:scroll-restored", onRestore);
      window.removeEventListener("scroll", onScroll);
    };
  }, [compact]);

  const resolvedUnreadAlarms=unreadAlarms??0;
  const resolvedFreshness:SnapshotFreshness=freshness??"live";
  const freshnessBanner =
    !liveOffline && !pausedForSpeed && (!live || resolvedFreshness === "paused" || resolvedFreshness === "stale")
      ? !live || resolvedFreshness === "paused"
        ? { text: tr("实时刷新已暂停，当前显示为历史快照"), canResume: Boolean(onToggleLive) }
        : { text: tr("遥测数据已过期，正在重连…"), canResume: false }
      : null;

  return (
    <div
      className={`${compact ? "min-h-dvh" : "flex h-dvh flex-col overflow-hidden"} w-full ${
        mobileWhiteBg
          ? "bg-[var(--u5-canvas)]"
          : "bg-[var(--u5-m-bg)] md:bg-[var(--u5-canvas)]"
      }`}
    >
      {/* ==================== DESKTOP TOP BAR (44px, Pure UniFi 11 — Desktop ONLY!) ==================== */}
      {!compact && (
      <header className="u5-topbar hidden md:flex">
        <div className="flex min-w-0 items-center">
          <button
            type="button"
            onClick={handleBrandReload}
            className="u5-brand-cell"
            title={tr("点击刷新页面")}
            aria-label={tr("刷新页面")}
          >
            <span className="text-[15px] font-semibold tracking-[-.09em] text-[var(--u5-ink-2)]">JI2</span>
          </button>

          <nav className="flex items-center gap-5 pl-4" aria-label={tr("模块页面")}>
            {tabs.map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => onSelectTab(tab.id)}
                className={`u5-top-tab ${activeTab === tab.id ? "on" : ""}`}
                aria-current={activeTab === tab.id ? "page" : undefined}
              >
                {tab.label}
              </button>
            ))}
          </nav>
        </div>

        <div className="pointer-events-none absolute left-1/2 -translate-x-1/2 text-[length:var(--u5-fs-base)] font-medium tracking-tight text-[var(--u5-ink-3)]">
          {preview?"JI2 · 离线预览":"JI2 · 网关控制台"}
        </div>

        <div className="flex shrink-0 items-center gap-1.5 pr-3">
          <span className="mr-1 hidden text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] sm:inline">{preview?"示例数据":summary}</span>
          <button type="button" onClick={onSearchGo} title="搜索页面" aria-label="搜索页面" className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[var(--u5-ink-2)] transition-colors hover:bg-[var(--u5-hover)]"><IconSearch size={16} /></button>

          <button
            type="button"
            onClick={onToggleLive}
            title={live ? tr("暂停实时刷新") : tr("恢复实时刷新")}
            aria-label={live ? tr("暂停实时刷新") : tr("恢复实时刷新")}
            className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[var(--u5-ink-2)] transition-colors hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
          >
            {live ? <IconPause size={14} variant="outline" /> : <IconPlay size={14} variant="fill" />}
          </button>

          <button
            type="button"
            onClick={onToggleTheme}
            title={dark ? tr("切换浅色模式") : tr("切换深色模式")}
            aria-label={tr("切换明暗主题")}
            className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[var(--u5-ink-2)] transition-colors hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
          >
            <HalfMoonIcon size={15.5} />
          </button>
        </div>
      </header>
      )}

      {/* Offline Banner */}
      {liveOffline && (
        <div className="shrink-0 bg-[var(--u5-warn-soft)] px-4 py-1.5 text-center text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-warn)]">
          {tr("与主路由的实时遥测暂时中断，正在自动重连...")}
        </div>
      )}

      {/* Global Freshness Banner (Paused / Stale) */}
      {freshnessBanner && (
        <div
          role="status"
          className="flex shrink-0 items-center justify-center gap-2.5 border-b border-[var(--u5-hairline)] bg-[var(--u5-warn-soft)] px-4 py-1.5 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-warn)]"
        >
          <span>{freshnessBanner.text}</span>
          {freshnessBanner.canResume && (
            <button
              type="button"
              onClick={onToggleLive}
              className="inline-flex items-center gap-1 rounded-full bg-[var(--u5-surface)] px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)] shadow-[var(--u5-shadow-seg)] transition-colors hover:bg-[var(--u5-hover)]"
            >
              <IconPlay size={10} variant="fill" />
              <span>{tr("恢复")}</span>
            </button>
          )}
        </div>
      )}

      {/* ==================== SHELL BODY (Desktop 50px Left Rail + Fluid Main Workspace) ==================== */}
      <div className={`flex w-full ${compact ? "min-h-dvh" : "min-h-0 flex-1 overflow-hidden"}`}>
        {!compact && (
        <aside className="u5-rail hidden md:flex" aria-label={tr("主导航")}>
          {RAIL_PRIMARY.map((item) => {
            const Icon = item.icon;
            const on = activeModule === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onSelectModule(item.id)}
                title={item.label}
                aria-label={item.label}
                aria-current={on ? "page" : undefined}
                className={`u5-rail-btn ${on ? "on" : ""}`}
              >
                <Icon size={18} strokeWidth={1.75} variant={on ? "fill" : "outline"} />
              </button>
            );
          })}

          <div className="u5-rail-sep" />

          {RAIL_SERVICES.map((item) => {
            const Icon = item.icon;
            const on = activeModule === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onSelectModule(item.id)}
                title={item.label}
                aria-label={item.label}
                aria-current={on ? "page" : undefined}
                className={`u5-rail-btn ${on ? "on" : ""}`}
              >
                <Icon size={18} strokeWidth={1.75} variant={on ? "fill" : "outline"} />
              </button>
            );
          })}

          <div className="flex-1" />

          <button
            type="button"
            onClick={() => onSelectModule("settings")}
            title={tr("网关设置")}
            aria-label={tr("网关设置")}
            aria-current={activeModule === "settings" ? "page" : undefined}
            className={`u5-rail-btn ${activeModule === "settings" ? "on" : ""}`}
          >
            <IconSettings size={18} strokeWidth={1.75} variant={activeModule === "settings" ? "fill" : "outline"} />
          </button>
        </aside>
        )}

        {compact ? (
          <main
            aria-label={tabs.find((tab) => tab.id === activeTab)?.label}
            className="u5-mobile-main min-w-0 flex-1 pt-[env(safe-area-inset-top)] pb-[calc(88px+env(safe-area-inset-bottom))]"
          >

            {statusBar}
            {children}
          </main>
        ) : (
          <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            {statusBar}
            <main ref={mainRef} className="u5-main-scroll flex min-h-0 min-w-0 flex-1 flex-col">
              {children}
            </main>
          </div>
        )}
      </div>

      {/* ==================== MOBILE FLOATING COLLAPSIBLE 5-ICON BOTTOM DOCK ==================== */}
      {compact && (
        <nav className="u5-m-dock-wrap md:hidden" data-collapsed={dockCollapsed ? "true" : "false"}>
          <div
            role="tablist"
            data-glass-host=""
            className="u5-m-dock-pill"
            data-collapsed={dockCollapsed ? "true" : "false"}
            aria-label={tr("底部主导航")}
            onClick={() => {
              if (dockCollapsed) setDockCollapsed(false);
            }}
          >
            {/* Original dock CSS/fallback highlight; WebGL intentionally omitted for JI2. */}
            {MOBILE_DOCK_TABS.map((item) => {
              const Icon = item.icon;
              const on = activeDockId === item.id;
              const showBadge =
                resolvedUnreadAlarms > 0 && (dockCollapsed ? on : item.id === "settings");
              return (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={on}
                  onClick={(e) => {
                    if (dockCollapsed) {
                      e.stopPropagation();
                      setDockCollapsed(false);
                      return;
                    }
                    onSelectModule(item.id);
                  }}
                  className={`u5-m-dock-btn ${on ? "on" : ""}`}
                  aria-label={item.label}
                  title={item.label}
                  aria-current={on ? "page" : undefined}
                  aria-hidden={dockCollapsed && !on ? true : undefined}
                  tabIndex={dockCollapsed && !on ? -1 : 0}
                >
                  {on && <span aria-hidden="true" data-glass-highlight="" className="u5-m-dock-highlight" />}
                  {/* Keyed: the lens keeps a picture of each icon element. */}
                  <Icon key={on ? "on" : "off"} size={21} strokeWidth={1.9} variant={on ? "fill" : "outline"} />
                  {showBadge && <span className="u5-m-dock-badge" />}
                </button>
              );
            })}
          </div>
        </nav>
      )}
    </div>
  );
}
