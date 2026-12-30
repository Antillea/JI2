/** JI2 trimmed candidate: HomeLab original shell, chart, controls, token and glyph geometry, wired only to JI2 API. */
import {useState,useEffect,useRef,useCallback,type ReactNode} from "react";
import {JI2Shell,type V5Module} from "./components/v5/JI2Shell";
import {HardwareGlyph,type GlyphKind} from "./components/JI2HardwareGlyph";
import {CapsuleSeg,ConfirmDialog,CenteredModal,ModalHeader,MobileGlassHeader,UniFiSelect,UniFiCheckbox,DualAreaChart,fmtMbps} from "./components/v5/UniFiPrimitives";
import {IconHome,IconNetwork,IconLaptop,IconRoute,IconSettings,IconTimeMachine,IconSearch,IconChevronRight,IconGlobe,IconCircleCheck,IconCircleAlert,IconEye,IconEyeOff} from "./components/v5/KubaiIcons";
import {useCompactLayout} from "./hooks/useCompactLayout";
import type {Api,StatusPayload,NetworkPayload,WirelessPayload,Radio,RadioForm,NetworkForm,TunnelPayload,TunnelStatus,Client,LogsPayload,RatePoint,RatesPayload,WriteReply,TunnelAction,SystemAction} from "./wire";
import "./index.css";import "./ji2-preview.css";

type Page=V5Module;
type Device={name:string;ip:string;mac:string;online:boolean|undefined;kind:GlyphKind;lease:string;iface:string};
const labels:Record<Page,string>={overview:"网络概览",clients:"网络终端",hardware:"网络与无线",proxy:"MTUN 隧道",timeline:"系统日志",settings:"系统设置"};
const icons={overview:IconHome,clients:IconLaptop,hardware:IconNetwork,proxy:IconRoute,timeline:IconTimeMachine,settings:IconSettings};
const keys=Object.keys(labels) as Page[];
const muted="text-[var(--u5-ink-2)]",tertiary="text-[var(--u5-ink-3)]",title="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]",sub="text-[length:var(--u5-fs-sm)]";
const dn="text-[var(--rate-down)]",up="text-[var(--rate-up)]",dash="—";
const txt=(v:unknown)=>typeof v==="string"&&v.trim()?v:typeof v==="number"&&Number.isFinite(v)?String(v):dash;
const valid=(v:unknown):v is number=>typeof v==="number"&&Number.isFinite(v)&&v>=0;
const num=(v:unknown)=>valid(v)?v.toLocaleString("zh-CN"):dash;
const pct=(v:unknown)=>valid(v)?v.toFixed(1)+"%":dash;
const mb=(v:unknown)=>valid(v)?(v/1024).toFixed(v<10240?1:0)+" MB":dash;
function bytes(v:unknown){if(!valid(v))return dash;const units=["B","KB","MB","GB","TB"];let x=v,i=0;while(x>=1024&&i<4){x/=1024;i++}return (i===0?Math.round(x):x.toFixed(x<10?2:1))+" "+units[i]}
function uptime(n?:number){if(!valid(n))return dash;let d=Math.floor(n/86400),h=Math.floor(n/3600)%24,m=Math.floor(n/60)%60;return (d?d+"天 ":"")+(h?h+"小时 ":"")+m+"分"}
function kindOf(name:string):GlyphKind{const n=name.toLowerCase();return n.includes("macbook")?"macbook":n.includes("iphone")?"iphone":n.includes("ipad")||n.includes("平板")?"ipad":n.includes("tv")||n.includes("电视")?"tv":n.includes("mobile")||n.includes("phone")||n.includes("android")||n.includes("手机")?"phone":n.includes("laptop")||n.includes("笔记本")?"laptop":"pc-tower"}
function deviceOf(d:Client):Device{const name=d.hostname&&d.hostname!=="*"?d.hostname:d.ip||"未命名设备";const lease=valid(d.expires)&&d.expires>0?uptime(Math.max(0,d.expires-Date.now()/1000)):dash;return{name,ip:txt(d.ip),mac:txt(d.mac),online:d.online,kind:kindOf(name),lease,iface:txt(d.iface)}}
function lineParts(line:string){const m=line.match(/^(\w{3}\s+\w{3}\s+\d{1,2}\s+\d\d:\d\d:\d\d\s+\d{4}|\d{2}-\d{2}\s+\d\d:\d\d:\d\d|\d\d:\d\d:\d\d)\s+(?:\S+\.)?(info|notice|warn|warning|err|error|debug|crit|alert|emerg)\s+([^: ]+):?\s*(.*)$/i);return m?[m[1],m[2],m[3],m[4]]:["",dash,"",line]}
function Row({label,children}:{label:string;children:ReactNode}){return <div className="flex items-center justify-between gap-3 py-[3px] text-[length:var(--u5-fs-sm)]"><span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{label}</span><span className="u5-mono min-w-0 break-words text-right font-medium text-[var(--u5-ink)]">{children}</span></div>}
function Status({on,label}:{on?:boolean;label?:string}){return <span className={on===true?"text-[var(--u5-ok)] font-medium":"text-[var(--u5-ink-3)]"}>{label??(on===undefined?dash:on?"在线":"离线")}</span>}
function Link({children,onClick}:{children:ReactNode;onClick:()=>void}){return <button type="button" onClick={onClick} className="shrink-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-blue)] hover:underline">{children}</button>}
function B({children,onClick,primary=false,danger=false,disabled=false,className=""}:{children:ReactNode;onClick?:()=>void;primary?:boolean;danger?:boolean;disabled?:boolean;className?:string}){return <button type="button" onClick={onClick} disabled={disabled} className={"u5-btn "+(primary?"u5-btn-primary":danger?"u5-btn-danger":"u5-btn-secondary")+(className?" "+className:"")}>{children}</button>}
function RouterSchematic(){return <svg viewBox="0 0 238 112" width="216" height="108" role="img" aria-label="通用路由器示意，不代表实际产品外观"><defs><linearGradient id="bodytop" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="#545b65"/><stop offset="1" stopColor="#1c2027"/></linearGradient><linearGradient id="bodyfront" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="#232934"/><stop offset="1" stopColor="#0c1017"/></linearGradient><radialGradient id="routershadow"><stop stopColor="#000" stopOpacity=".23"/><stop offset="1" stopColor="#000" stopOpacity="0"/></radialGradient></defs><ellipse cx="119" cy="100" rx="104" ry="10" fill="url(#routershadow)"/><path d="M38 48 28 13q0-5 5-5h2q4 1 4 5l13 40M191 48l10-35q0-5-5-5h-2q-4 1-4 5l-13 40" fill="#1f252e" stroke="#4c5360"/><path d="M26 58 49 37Q52 35 59 35H179Q186 36 189 39L212 60V85Q212 91 204 93H34Q26 92 26 85Z" fill="#242a32" stroke="#454b55"/><path d="M28 59 53 39Q56 37 62 37H176Q181 37 185 40L210 60 28 60Z" fill="url(#bodytop)" stroke="#5b626a" strokeWidth=".5"/><path d="M28 61H210V84Q209 90 202 90H36Q28 89 28 84Z" fill="url(#bodyfront)"/>{Array.from({length:14},(_,i)=><path key={i} d={"M"+(61+i*8)+" 44l-12 11"} stroke="#0a0e14" strokeWidth="1.2" opacity=".65"/>)}<text x="119" y="75" fill="#b2bac7" opacity=".9" textAnchor="middle" fontWeight="600" fontSize="8" fontFamily="sans-serif">JI2</text><circle cx="97" cy="82" r="1.4" fill="#16a34a"/><circle cx="104" cy="82" r="1.2" fill="#6d91b6"/><circle cx="111" cy="82" r="1.2" fill="#65717d"/></svg>}
type Confirm=(heading:string,desc:string,fn:()=>Promise<void>,danger?:boolean)=>void;
type Props={page:Page;api:Api;preview:boolean;data:StatusPayload;network?:NetworkPayload;wireless?:WirelessPayload;tunnel?:TunnelPayload;deviceList:Device[]|undefined;history:RatePoint[];rateNow:number;logData?:LogsPayload;go:(p:Page)=>void;openDevice:(d:Device)=>void;search:()=>void;dark:boolean;theme:()=>void;refresh:()=>void;busy:boolean;perform:(fn:()=>Promise<WriteReply|void>,success?:()=>void)=>Promise<void>;ask:Confirm;notice:(s:string)=>void;loggedOut:()=>void;setLogQuery:(q:string)=>void;logQuery:string;logLines:number;setLogLines:(n:number)=>void;brand:string;setBrand:(s:string)=>void};
function metrics(p:Props){return p.data.tunnel??p.tunnel?.status??{}}
function wanIP(p:Props){return p.data.network?.wan?.ipv4?.[0]??p.network?.wan?.ipv4?.[0]}
function lanIP(p:Props){return p.network?.lan_ip??p.data.network?.lan_ip}
function radio(p:Props){return p.wireless?.radios?.[0]}
function GateSummary(p:Props){
 const [tab,T]=useState<"wan"|"tun">("wan");const sys=p.data.system??{},net=p.data.network??{},wan=net.wan??{},tun=metrics(p),online=p.deviceList?.filter(d=>d.online).length;
 return <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-5 py-4">
 <section className="flex flex-col gap-2.5"><button type="button" onClick={()=>p.go("settings")} className="group flex flex-col items-center gap-1 pt-0.5 text-center" title="通用硬件示意"><div className="flex h-[122px] w-full items-center justify-center"><RouterSchematic/></div><span className="u5-mono font-medium text-[length:var(--u5-fs-sm)]">{txt(sys.model)}</span><span className={"u5-mono text-[length:var(--u5-fs-xs)] "+tertiary}>运行 {uptime(sys.uptime_sec)}</span></button>
 <div className="u5-mono grid grid-cols-3 gap-1 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2 py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"><button onClick={()=>p.go("hardware")}><strong className="text-[var(--u5-ink)]">{wan.up===undefined?dash:wan.up?1:0}</strong> WAN</button><button onClick={()=>p.go("clients")}><strong className="text-[var(--u5-ink)]">{num(online)}</strong> 终端</button><button onClick={()=>p.go("proxy")}><strong className="text-[var(--u5-ok)]">{tun.running===undefined?dash:tun.running?1:0}</strong> 隧道</button></div><CapsuleSeg className="w-full [&>button]:flex-1" value={tab} onChange={T} options={[{id:"wan",label:"WAN"},{id:"tun",label:"MTUN"}]}/>
 {tab==="wan"?<div><Row label="WAN IPv4">{txt(wanIP(p))}</Row><Row label="WAN IPv6">{txt( (net.wan6?.ipv6??wan.ipv6)?.join("、"))}</Row><Row label="CPU / 内存">{pct(sys.cpu_pct)}　{mb(sys.mem_used_kb)} / {mb(sys.mem_total_kb)}</Row><Row label="LAN 网关">{txt(lanIP(p))}</Row><Row label="MTUN 隧道"><Link onClick={()=>p.go("proxy")}>{tun.running===undefined?dash:tun.running?"已运行":"已停止"}</Link></Row></div>:<div><Row label="隧道状态"><Status on={tun.running} label={tun.running===undefined?dash:tun.running?"运行中":"已停止"}/></Row><Row label="隧道接口">{txt(tun.tun)}</Row><Row label="远端地址">{txt(tun.server)}</Row><Row label="隧道地址">{txt(tun.addr)}</Row><Row label="MTU">{txt(tun.mtu)}</Row></div>}
 </section><section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5"><div className="flex items-center justify-between"><div className="flex items-center gap-1.5"><IconGlobe size={17} className="text-[var(--u5-blue)]"/><span className={title}>互联网接入</span></div><Link onClick={()=>p.go("hardware")}>详情</Link></div><Row label="线路状态"><Status on={wan.up} label={wan.up===undefined?dash:wan.up?"已连接":"已断开"}/></Row><Row label="接入协议">{txt(wan.proto)}</Row><Row label="默认网关">{txt(wan.gateway)}</Row><Row label="DNS 服务器">{txt(wan.dns?.join(" · "))}</Row></section>
 <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5"><div className="flex items-center justify-between"><span className={title}>MTUN 服务</span><Link onClick={()=>p.go("proxy")}>管理隧道</Link></div><Row label="运行状态"><Status on={tun.running} label={tun.running===undefined?dash:tun.running?"运行中":"已停止"}/></Row><Row label="累计流量"><span className={up}>↑ {bytes(tun.tx_bytes)}</span>{" "}<span className={dn}>↓ {bytes(tun.rx_bytes)}</span></Row><div className="grid grid-cols-3 gap-2 pt-1.5 text-center">{([{n:"底层链路",v:tun.underlay_ok},{n:"策略路由",v:tun.policy_ok},{n:"策略规则",v:tun.rule_ok}]).map(x=><div key={x.n} className="flex flex-col items-center gap-1 text-[length:var(--u5-fs-xs)]">{x.v===true?<IconCircleCheck size={19} variant="line-duo" className="text-[var(--u5-ok)]"/>:<IconCircleAlert size={19} className={x.v===false?"text-[var(--u5-warn)]":tertiary}/>}<span className={muted}>{x.n}</span></div>)}</div></section>
 <section className="flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-3.5"><div className="flex items-center justify-between"><span className={title}>系统资源</span><Link onClick={()=>p.go("settings")}>设备设置</Link></div><Row label="架构 / CPU 核数">{txt(sys.arch)} / {txt(sys.cpu_cores)}</Row><Row label="内存使用">{mb(sys.mem_used_kb)} / {mb(sys.mem_total_kb)}</Row><Row label="Overlay 占用">{mb(sys.flash_used_kb)} / {mb(sys.flash_total_kb)}</Row><Row label="系统版本">{txt(sys.release)}</Row></section>
 <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5"><div className="flex items-center justify-between"><span className={title}>近期动态</span><Link onClick={()=>p.go("timeline")}>全部日志</Link></div><span className={"break-words text-[length:var(--u5-fs-xs)] "+tertiary}>{txt(tun.last_log)}</span></section></aside>
}
function rateSeries(history:RatePoint[],running?:boolean,refNow?:number){
 const points=running===true?history:[];const now=refNow??Date.now();const recent=points.at(-1);const last=recent&&now-recent.at<=20000?recent:undefined;
 // 1-second slots in a 15 minute ring. Missing slots are unavailable (-1), never zeros or invented interpolation.
 const slots=Array.from({length:900},()=>({up:-1,down:-1,at:0}));
 for(const x of points){const i=899-Math.round((now-x.at)/1000);if(i>=0&&i<900)slots[i]=x}
 const fmt=(n:number)=>new Date(n).toLocaleTimeString("zh-CN",{hour:"2-digit",minute:"2-digit",hour12:false});
 const axis=[900000,720000,540000,360000,180000,0].map((delta,i)=>i===5?"现在":fmt(now-delta));
 return {last,slots,axis};
}
function Throughput({history,preview,compact=false,running,now}:{history:RatePoint[];preview:boolean;compact?:boolean;running?:boolean;now?:number}){
 const {last,slots,axis}=rateSeries(history,running,now);
 const rates=<span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium"><span className={up}>↑ {fmtMbps(last?.up)}</span><span className={dn}>↓ {fmtMbps(last?.down)}</span></span>;
 return <section className={compact?"u5-m-card flex flex-col gap-3 p-4":"flex flex-col gap-2"}><div className="flex flex-wrap items-center justify-between gap-3"><div className="flex flex-wrap items-center gap-3"><span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">MTUN 实时吞吐</span>{!compact&&rates}</div><span className={"u5-mono text-[length:var(--u5-fs-xs)] "+tertiary}>{preview?"合成示例 · ":""}TUN 字节差 · 近 15 分钟</span></div>{compact&&<div className="flex items-baseline justify-between gap-2">{rates}</div>}<div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden"><DualAreaChart downSeries={slots.map(x=>x.down)} upSeries={slots.map(x=>x.up)} xLabels={axis} height={compact?158:244} stretch={!compact}/></div></section>
}
function ActiveStrip({deviceList,openDevice,go}:Props){const online=deviceList?.filter(d=>d.online)??[];return <section className="flex flex-col gap-2"><div className="flex items-center justify-between"><span className={"text-[length:var(--u5-fs-xs)] font-medium "+tertiary}>最近活动终端</span><Link onClick={()=>go("clients")}>全部 {num(deviceList?.length)} 台</Link></div>{!online.length?<span className={tertiary}>暂无活动终端记录</span>:<div className="u5-active-strip">{online.slice(0,8).map((d,i)=><button key={d.ip+d.mac+i} type="button" onClick={()=>openDevice(d)} className="group flex min-w-0 flex-col items-center gap-1 text-center" title={d.name+" "+d.ip}><div className="flex h-10 w-10 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] p-1.5 transition-transform group-hover:scale-105"><HardwareGlyph kind={d.kind} size="sm"/></div><span className="max-w-full truncate text-[length:var(--u5-fs-sm)]">{d.name}</span><span className={"u5-mono max-w-full truncate text-[length:var(--u5-fs-xs)] "+tertiary}>{d.ip}</span></button>)}</div>}</section>}
function Resources({data}:Props){const s=data.system??{},ratio=(n?:number,d?:number)=>valid(n)&&valid(d)&&d>0?n*100/d:undefined;const values=[["CPU 使用率",s.cpu_pct,pct(s.cpu_pct)],["内存",ratio(s.mem_used_kb,s.mem_total_kb),mb(s.mem_used_kb)+" / "+mb(s.mem_total_kb)],["Overlay",ratio(s.flash_used_kb,s.flash_total_kb),mb(s.flash_used_kb)+" / "+mb(s.flash_total_kb)]] as const;return <section className="flex flex-col gap-3"><div className={title}>系统资源</div><div className="grid grid-cols-1 gap-4 sm:grid-cols-3">{values.map(([label,percent,v])=><div key={label} className="flex flex-col gap-2"><div className="flex items-baseline justify-between gap-2"><span className={sub+" "+tertiary}>{label}</span><span className="u5-mono font-semibold">{v}</span></div><svg width="100%" height="5" role="img" aria-label={valid(percent)?label+" "+pct(percent):label+" 未采样"}><rect width="100%" height="5" rx="2.5" fill="var(--u5-subtle)"/>{valid(percent)&&<rect width={Math.min(percent,100)+"%"} height="5" rx="2.5" fill={percent>75?"var(--u5-warn)":"var(--u5-ok)"}/>}</svg></div>)}</div></section>}
function Health(p:Props&{compact?:boolean}){const r=radio(p),t=metrics(p),band=r?.band==="2g"?"2.4 GHz":r?.band==="5g"?"5 GHz":r?.band??"";return <section className={p.compact?"flex flex-col gap-4":"grid grid-cols-1 items-stretch gap-x-6 gap-y-5 border-t border-[var(--u5-hairline)] pt-4 lg:grid-cols-2"}><div className={p.compact?"u5-m-card flex flex-col gap-2.5 p-4":"flex flex-col justify-between gap-2.5"}><div className="flex min-h-7 items-center justify-between gap-2"><div className="flex items-center gap-2.5"><span className={title}>无线与 LAN</span><span className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2.5 py-1 text-[length:var(--u5-fs-xs)]">{txt(band)}</span></div><Link onClick={()=>p.go("hardware")}>查看无线</Link></div><div className="grid grid-cols-3 gap-3"><div><div className={sub+" "+tertiary}>无线名称</div><div className="u5-mono mt-1 truncate font-semibold">{txt(r?.ssid)}</div></div><div><div className={sub+" "+tertiary}>信道 / 频宽</div><div className="u5-mono mt-1 font-semibold">{txt(r?.channel)} / {txt(r?.htmode)}</div></div><div><div className={sub+" "+tertiary}>无线状态</div><div className="mt-1"><Status on={r?.enabled} label={r?.enabled===undefined?dash:r.enabled?"已启用":"已关闭"}/></div></div></div><div className={"u5-mono flex justify-between "+sub+" "+tertiary}><span>LAN　{txt(lanIP(p))}</span><span>{txt(r?.encryption)}</span></div></div>
 <div className={p.compact?"u5-m-card flex flex-col gap-2.5 p-4":"flex flex-col justify-between gap-2.5"}><div className="flex min-h-7 items-center justify-between gap-2"><span className={title}>MTUN 与路由状态</span><Link onClick={()=>p.go("proxy")}>查看隧道</Link></div><div className="grid grid-cols-3 gap-3">{([{n:"底层链路",v:t.underlay_ok},{n:"策略路由",v:t.policy_ok},{n:"策略规则",v:t.rule_ok}]).map(x=><div key={x.n}><div className={sub+" "+tertiary}>{x.n}</div><div className="mt-1"><Status on={x.v} label={x.v===undefined?dash:x.v?"正常":"异常"}/></div></div>)}</div><div className={"u5-mono flex justify-between "+sub+" "+tertiary}><span>{txt(t.tun)} / MTU {txt(t.mtu)}</span><span>策略标记 {txt(t.mark)}</span></div></div></section>}
function DeviceTable({list,openDevice}:{list:Device[];openDevice:(d:Device)=>void}){return <div className="overflow-x-auto"><table className="u5-table"><thead><tr><th>设备</th><th>接入与 IP</th><th>MAC 地址</th><th>状态</th><th>租约剩余</th><th></th></tr></thead><tbody>{list.map((d,i)=><tr key={d.ip+d.mac+i} className="cursor-pointer" onClick={()=>openDevice(d)}><td><div className="flex min-w-0 items-center gap-2"><div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]"><HardwareGlyph kind={d.kind} size="xs"/></div><span className="font-medium">{d.name}</span></div></td><td><span className="u5-mono">{d.ip}</span><span className={"ml-2 text-[length:var(--u5-fs-xs)] "+tertiary}>{d.iface}</span></td><td className={"u5-mono "+tertiary}>{d.mac}</td><td><Status on={d.online} label={d.online===undefined?dash:d.online?"近期活动":"未活动"}/></td><td className={muted}>{d.lease}</td><td><button aria-label={"查看 "+d.name} onClick={e=>{e.stopPropagation();openDevice(d)}} className="text-[var(--u5-ink-3)]"><IconChevronRight size={16}/></button></td></tr>)}</tbody></table>{!list.length&&<p className={"py-10 text-center "+tertiary}>没有符合条件的终端</p>}</div>}
function MobileDeviceList({list,openDevice}:{list:Device[];openDevice:(d:Device)=>void}){return <div className="u5-m-card overflow-hidden px-3">{list.map((d,i)=><button key={d.ip+d.mac+i} type="button" onClick={()=>openDevice(d)} className={"flex w-full items-center gap-3 py-3 text-left "+(i>0?"border-t border-[var(--u5-hairline)]":"")}><span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]"><HardwareGlyph kind={d.kind} size="xs"/></span><span className="min-w-0 flex-1"><span className="block truncate font-semibold">{d.name}</span><span className={"u5-mono block text-[length:var(--u5-fs-xs)] "+tertiary}>{d.ip} · {d.iface}</span></span><Status on={d.online} label={d.online===undefined?dash:d.online?"近期活动":"未活动"}/><IconChevronRight size={15} className={tertiary}/></button>)}{!list.length&&<p className={"py-10 text-center "+tertiary}>没有符合条件的终端</p>}</div>}
function Overview(p:Props){const mobile=useCompactLayout(),t=metrics(p),n=p.data.network??{},online=p.deviceList?.filter(x=>x.online)??[];return mobile?<div className="flex flex-col gap-4 bg-[var(--u5-m-bg)] px-4 pt-2 pb-6"><MobileGlassHeader left={<button className="u5-glass-pill !px-3.5 !gap-2" type="button" onClick={p.refresh}><span className={"h-2.5 w-2.5 rounded-full "+(n.wan?.up?"bg-[var(--u5-ok)] shadow-[0_0_0_3px_var(--u5-ok-soft)]":"bg-[var(--u5-ink-3)]")}/><span className="max-w-[9.5rem] truncate text-[length:var(--u5-fs-md)] font-semibold">{p.brand}</span></button>} right={<div className="u5-glass-pill"><button onClick={p.search} aria-label="搜索页面"><IconSearch size={17}/></button><button aria-label="系统日志" onClick={()=>p.go("timeline")}><IconTimeMachine size={17}/></button></div>}/><div className="flex items-center justify-between gap-2 px-1"><span className={"u5-mono font-medium "+muted}>{txt(lanIP(p))}</span><div className={"u5-mono flex gap-3 items-center text-[length:var(--u5-fs-xs)] "+muted}>{p.preview&&<span>离线示例</span>}<span className="flex items-center gap-1"><IconLaptop size={14}/>{num(p.deviceList?online.length:undefined)}</span><span className="flex items-center gap-1"><IconRoute size={14}/>{t.running===undefined?dash:t.running?1:0}</span></div></div><Throughput history={p.history} preview={p.preview} compact running={t.running} now={p.rateNow}/><section className="u5-m-card flex flex-col gap-2.5 p-4"><div className="flex items-center justify-between"><span className={title}>互联网接入</span><span className={"u5-mono "+tertiary}>{txt(wanIP(p))}</span></div><Row label="WAN 状态"><Status on={n.wan?.up}/></Row><Row label="局域网">{txt(lanIP(p))}</Row><Row label="MTUN 隧道"><Status on={t.running} label={t.running===undefined?dash:t.running?"运行中":"已停止"}/></Row><div className="flex justify-between"><Link onClick={()=>p.go("hardware")}>网络设置</Link><Link onClick={()=>p.go("proxy")}>隧道设置</Link></div></section><Health {...p} compact/><div className="u5-m-card p-4"><Resources {...p}/></div><div className="grid grid-cols-3 gap-2">{([{label:"系统日志",id:"timeline",icon:IconTimeMachine},{label:"网络终端",id:"clients",icon:IconLaptop},{label:"系统设置",id:"settings",icon:IconSettings}] as const).map(x=><button key={x.id} onClick={()=>p.go(x.id)} className="u5-m-card flex items-center justify-center gap-1.5 px-1 py-3 text-[length:var(--u5-fs-sm)] font-medium"><x.icon size={15}/>{x.label}</button>)}</div><div className="flex items-center justify-between"><span className={title}>最近活动终端</span><Link onClick={()=>p.go("clients")}>全部 {num(p.deviceList?.length)} 台</Link></div><MobileDeviceList list={online} openDevice={p.openDevice}/></div>:<div className="grid min-h-0 flex-1 overflow-hidden grid-cols-[308px_minmax(0,1fr)] xl:grid-cols-[328px_minmax(0,1fr)] bg-[var(--u5-canvas)]"><GateSummary {...p}/><div className="u5-pane-scroll flex min-h-0 min-w-0 flex-col justify-start gap-7 bg-[var(--u5-canvas)] px-7 py-5"><Throughput history={p.history} preview={p.preview} running={t.running} now={p.rateNow}/><ActiveStrip {...p}/><Health {...p}/><div className="border-t border-[var(--u5-hairline)] pt-4"><Resources {...p}/></div><section className="border-t border-[var(--u5-hairline)] pt-4"><div className="mb-2 flex items-center justify-between"><span className={title}>最近活动终端</span><Link onClick={()=>p.go("clients")}>查看全部</Link></div><DeviceTable list={online.slice(0,4)} openDevice={p.openDevice}/></section></div></div>}
function PageWrap({p,children}:{p:Props;children:ReactNode}){return <div className="u5-pane-scroll min-h-0 flex-1 bg-[var(--u5-m-bg)] md:bg-[var(--u5-canvas)] px-4 pt-2 pb-6 md:px-7 md:py-5"><MobileGlassHeader title={labels[p.page]} left={<button onClick={()=>p.go("overview")} aria-label="返回概览" className="u5-glass-btn"><IconHome size={19}/></button>} right={<div className="u5-glass-pill"><button onClick={p.search} aria-label="搜索页面"><IconSearch size={17}/></button><button aria-label="切换主题" onClick={p.theme}>{p.dark?"☼":"◐"}</button></div>}/>{p.preview&&<div className="md:hidden text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] pb-3">离线预览 · 示例数据</div>}{children}</div>}
function Heading({name,desc,right}:{name:string;desc:string;right?:ReactNode}){return <div className="flex items-center justify-between gap-2 pb-4 border-b border-[var(--u5-hairline)] mb-4"><div><div className="text-[length:var(--u5-fs-lg)] font-semibold">{name}</div><p className={"mt-1 text-[length:var(--u5-fs-sm)] "+tertiary}>{desc}</p></div>{right}</div>}
function Search({value,set,placeholder}:{value:string;set:(v:string)=>void;placeholder:string}){return <label className="u5-search min-w-[120px] max-w-[300px] w-full"><IconSearch size={15}/><input value={value} onChange={e=>set(e.target.value)} placeholder={placeholder} aria-label={placeholder}/></label>}
function Clients(p:Props){const [q,S]=useState(""),[fl,F]=useState<"all"|"online"|"offline">("all"),mobile=useCompactLayout(),all=p.deviceList??[],on=all.filter(x=>x.online).length;const list=all.filter(d=>(fl==="all"||(fl==="online")===d.online)&&[d.name,d.ip,d.mac].join(" ").toLowerCase().includes(q.toLowerCase()));return <PageWrap p={p}><Heading name="网络终端" desc="DHCP / ARP 记录；近期活动不代表即时探活，图标按设备名称推断。" right={<B onClick={p.refresh}>刷新</B>}/><div className="flex flex-wrap items-center justify-between gap-3 py-1 pb-4"><div className="flex flex-wrap items-center gap-3"><CapsuleSeg value={fl} onChange={F} options={[{id:"all",label:"全部 "+all.length},{id:"online",label:"近期活动 "+on},{id:"offline",label:"未活动 "+all.filter(x=>x.online===false).length}]}/><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{list.length} 台</span></div><Search value={q} set={S} placeholder="搜索设备、IP 或 MAC"/></div>{mobile?<MobileDeviceList list={list} openDevice={p.openDevice}/>:<DeviceTable list={list} openDevice={p.openDevice}/>}</PageWrap>}
function Group({name,desc,children}:{name:string;desc?:string;children:ReactNode}){return <section className="ji2-form-group"><div className="flex min-w-0 flex-col gap-1"><h2 className={title}>{name}</h2>{desc&&<div className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{desc}</div>}</div><div className="ji2-form-body flex min-w-0 flex-col gap-3">{children}</div></section>}
function Field({label,value,onChange,type="text",help}:{label:string;value:string;onChange:(n:string)=>void;type?:string;help?:string}){return <label className="ji2-field flex flex-col gap-1.5"><span className="text-[length:var(--u5-fs-sm)] font-medium">{label}</span><input className="u5-input" type={type} autoComplete="off" value={value} onChange={e=>onChange(e.target.value)}/>{help&&<span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{help}</span>}</label>}
function SelectField({label,value,onChange,options,help,full}:{label:string;value:string;onChange:(v:string)=>void;options:{value:string;label:string}[];help?:string;full?:boolean}){return <div className="ji2-field flex flex-col gap-1.5"><span className="text-[length:var(--u5-fs-sm)] font-medium">{label}</span><UniFiSelect value={value} onChange={onChange} options={options} ariaLabel={label} className={full?"w-full":""}/>{help&&<span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{help}</span>}</div>}
function Save({onSave,onCancel,busy,label="保存设置"}:{onSave:()=>void;onCancel:()=>void;busy:boolean;label?:string}){return <div className="flex items-center justify-end gap-2 pt-1"><B onClick={onCancel} disabled={busy}>取消</B><B primary onClick={onSave} disabled={busy}>{busy?"处理中…":label}</B></div>}
function isIP(s:string){const x=s.split(".");return x.length===4&&x.every(y=>/^\d{1,3}$/.test(y)&&+y<=255)}
function validCIDR(s:string){const [ip,prefix,...rest]=s.split("/");return rest.length===0&&isIP(ip)&&/^\d+$/.test(prefix??"")&&+prefix>=1&&+prefix<=30}
function validIface(s:string){return /^[A-Za-z0-9][A-Za-z0-9_.-]{0,14}$/.test(s)}
function validMark(s:string){return /^(?:0x[0-9a-f]+|\d+)$/i.test(s)&&Number.isSafeInteger(Number(s))&&Number(s)>0&&Number(s)<=0xffffffff}
function validMask(s:string){if(!isIP(s))return false;const bin=s.split(".").map(x=>(+x).toString(2).padStart(8,"0")).join("");return /^1{8,30}0{2,24}$/.test(bin)}
function NetForm({p,value}:{p:Props;value:NetworkPayload}){const initial=()=>({hostname:value.hostname??"",lan_ip:value.lan_ip??"",lan_netmask:value.lan_netmask??"",dhcp_start:String(value.dhcp_start??""),dhcp_limit:String(value.dhcp_limit??""),dns_servers:(value.dns_servers??[]).join(", ")});const [v,S]=useState(initial);const set=(k:keyof typeof v,x:string)=>S(old=>({...old,[k]:x}));const save=()=>{const a=+v.dhcp_start,b=+v.dhcp_limit,dns=v.dns_servers.split(/[\s,，]+/).filter(Boolean);if(!/^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/.test(v.hostname)||!isIP(v.lan_ip)||!validMask(v.lan_netmask)||!Number.isInteger(a)||!Number.isInteger(b)||a<1||a>250||b<1||b>200||a+b-1>254||dns.length<1||dns.length>4||dns.some(x=>!isIP(x))){p.notice("请检查主机名、IPv4、连续掩码、DHCP 范围及 DNS 地址。");return}const payload:NetworkForm={...v,dhcp_start:a,dhcp_limit:b,dns_servers:dns};p.ask("保存 LAN 配置",v.lan_ip!==value.lan_ip?"更改管理 IP 将使当前连接中断，新地址："+v.lan_ip+"。确认后才写入配置。":"保存可能重载网络并短暂断开当前连接。",()=>p.perform(()=>p.api.saveNetwork(payload),p.refresh))};return <><Group name="LAN 配置" desc="局域网 IPv4 地址与网关主机名"><div className="ji2-form-grid"><Field label="主机名" value={v.hostname} onChange={x=>set("hostname",x)}/><Field label="LAN IP 地址" value={v.lan_ip} onChange={x=>set("lan_ip",x)}/><Field label="子网掩码" value={v.lan_netmask} onChange={x=>set("lan_netmask",x)}/></div></Group><Group name="DHCP 与 DNS" desc="地址池及 DNS 服务地址"><div className="ji2-form-grid"><Field label="起始偏移" value={v.dhcp_start} type="number" onChange={x=>set("dhcp_start",x)}/><Field label="租约数量" value={v.dhcp_limit} type="number" onChange={x=>set("dhcp_limit",x)}/><Field label="DNS 服务器" value={v.dns_servers} help="多个地址用逗号分隔" onChange={x=>set("dns_servers",x)}/></div><Save onSave={save} onCancel={()=>S(initial())} busy={p.busy}/></Group></>}
function RadioFormView({p,r}:{p:Props;r:Radio}){const initial=()=>({device:r.device,enabled:!!r.enabled,ssid:r.ssid??"",key:"",channel:r.channel||"auto",htmode:r.htmode??"",txpower:r.txpower||"auto"});const [v,S]=useState(initial),[show,SS]=useState(false);const set=(k:keyof RadioForm,x:string|boolean)=>S(old=>({...old,[k]:x}));const five=(r.band??"").includes("5")&&!(r.band??"").includes("2.4"),channels=five?["auto","36","40","44","48","52","56","60","64","100","104","108","112","116","120","124","128","132","136","140","144","149","153","157","161","165"]:["auto",...Array.from({length:13},(_,i)=>String(i+1))];const modes=five?["HT20","HT40","VHT20","VHT40","VHT80"]:["HT20","HT40"];if(!channels.includes(v.channel))channels.unshift(v.channel);if(v.htmode&&!modes.includes(v.htmode))modes.unshift(v.htmode);const save=()=>{const bytes=new TextEncoder().encode(v.ssid).length,power=Number(v.txpower);if(bytes<1||bytes>32||v.ssid!==v.ssid.trim()||/[\u0000-\u001f\u007f]/.test(v.ssid)||v.key&&(!/^[\x20-\x7e]{8,63}$/.test(v.key))||v.txpower!=="auto"&&(!Number.isInteger(power)||power<1||power>30)){p.notice("请检查无线名称、密码和发射功率。");return}p.ask("保存无线配置","此操作将重启无线接口，可能暂时断开当前连接。",()=>p.perform(()=>p.api.saveWireless([v]),()=>{S(old=>({...old,key:""}));SS(false);p.refresh()}))};return <Group name={(r.band==="2g"?"2.4 GHz":r.band==="5g"?"5 GHz":r.band??"无线")+" · "+r.device} desc="无线加密固定 WPA2-PSK / CCMP；留空密码表示保留现有密钥"><div className="flex items-center gap-2"><UniFiCheckbox checked={v.enabled} onChange={x=>set("enabled",x)} ariaLabel="启用无线"/><span>启用无线</span></div><div className="ji2-form-grid"><Field label="SSID" value={v.ssid} onChange={x=>set("ssid",x)}/><Field label="新无线密码" type={show?"text":"password"} value={v.key} onChange={x=>set("key",x)} help="为空不修改"/><SelectField label="信道" value={v.channel} onChange={x=>set("channel",x)} options={channels.map(x=>({value:x,label:x==="auto"?"自动":x}))}/><SelectField label="频宽" value={v.htmode} onChange={x=>set("htmode",x)} options={modes.map(x=>({value:x,label:x}))}/><Field label="发射功率" value={v.txpower} onChange={x=>set("txpower",x)} help="auto 或 1–30 dBm"/></div><button className={"text-left text-[length:var(--u5-fs-sm)] "+tertiary} onClick={()=>SS(x=>!x)}>{show?"隐藏新密码":"显示新密码"}</button><Save onSave={save} onCancel={()=>{S(initial());SS(false)}} busy={p.busy}/></Group>}
function Network(p:Props){const [tab,T]=useState<"lan"|"wifi">("lan"),wan=p.network?.wan??p.data.network?.wan,r=radio(p);return <PageWrap p={p}><Heading name="网络与无线" desc="本地网关配置 · OpenWrt LAN / WAN / Wi-Fi" right={<B onClick={p.refresh}>刷新</B>}/><div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3 pb-4"><div className="u5-m-card md:bg-transparent md:!border-0 p-3 md:p-0"><Row label="WAN IPv4">{txt(wan?.ipv4?.[0])}</Row><Row label="WAN 状态"><Status on={wan?.up}/></Row></div><div className="u5-m-card md:bg-transparent md:!border-0 p-3 md:p-0"><Row label="LAN 地址">{txt(lanIP(p))}</Row><Row label="DHCP 租约数量">{txt(p.network?.dhcp_limit)}</Row></div><div className="u5-m-card md:bg-transparent md:!border-0 p-3 md:p-0"><Row label="无线名称">{txt(r?.ssid)}</Row><Row label="无线状态"><Status on={r?.enabled}/></Row></div></div><CapsuleSeg value={tab} onChange={T} options={[{id:"lan",label:"有线网络"},{id:"wifi",label:"无线配置"}]}/>{tab==="lan"?(p.network?<NetForm key={JSON.stringify([p.network.hostname,p.network.lan_ip,p.network.lan_netmask,p.network.dhcp_start,p.network.dhcp_limit,p.network.dns_servers])} p={p} value={p.network}/>:<p className="py-6 text-[var(--u5-ink-3)]">等待读取网络参数…</p>):p.wireless?.supported===false?<p className="py-6 text-[var(--u5-ink-3)]">当前固件不支持无线配置。</p>:p.wireless?.radios?.length?p.wireless.radios.map(r=><RadioFormView key={JSON.stringify([r.device,r.enabled,r.ssid,r.channel,r.htmode,r.txpower])} p={p} r={r}/>):<p className="py-6 text-[var(--u5-ink-3)]">等待读取无线参数…</p>}</PageWrap>}
function Fact({label,value,wide=false,className=""}:{label:string;value:ReactNode;wide?:boolean;className?:string}){return <div className={"min-w-0 "+className}><div className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{label}</div><div className={"u5-mono mt-0.5 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)] "+(wide?"break-all":"truncate")}>{value}</div></div>}
function StatTile({label,value,tone="default"}:{label:string;value:ReactNode;tone?:"default"|"muted"|"ok"|"warn"|"bad"}){
 const color=tone==="warn"?"text-[var(--u5-warn)]":tone==="bad"?"text-[var(--u5-bad)]":tone==="ok"?"text-[var(--u5-ok)]":tone==="muted"?"text-[var(--u5-ink-3)]":"text-[var(--u5-ink)]";
 return <div className="flex min-w-0 flex-col rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] px-3 py-2"><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{label}</span><span className={"u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold "+color}>{value}</span></div>
}
function countTone(v:unknown):"muted"|"warn"{return valid(v)&&v>0?"warn":"muted"}
function FormBlock({name,desc,children}:{name:string;desc:string;children:ReactNode}){return <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-4 first:border-t-0 first:pt-0"><div className="flex flex-wrap items-baseline gap-x-2"><h3 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{name}</h3><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{desc}</span></div>{children}</div>}
function TunnelStats({t}:{t:TunnelStatus}){
 const present=t.proc?.present===true,p=t.proc??{};
 const iface:[string,unknown,unknown][]=[["数据包",t.rx_packets,t.tx_packets],["错误",t.rx_errors,t.tx_errors],["丢弃",t.rx_dropped,t.tx_dropped]];
 const cell=(v:unknown,errorRow:boolean)=>"u5-mono text-right font-semibold "+(errorRow&&valid(v)&&v>0?"text-[var(--u5-warn)]":errorRow?"text-[var(--u5-ink-3)]":"text-[var(--u5-ink)]");
 return <section className="u5-m-card flex flex-col gap-4 p-4 md:p-5">
  <div><h2 className={title}>运行计数</h2><p className={"mt-1 text-[length:var(--u5-fs-xs)] "+tertiary}>接口、进程与系统 UDP 的累计计数；均为历史累计值，不是实时速率</p></div>
  <div className="flex flex-col gap-4">
   <div className="flex flex-col gap-2">
    <div className="flex flex-wrap items-baseline gap-x-2"><h3 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">接口统计</h3><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>内核 TUN 接口累计值；并非瞬时丢包率</span></div>
    <div className="overflow-hidden rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)]">
     <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] items-center gap-2 bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] font-medium"><span className={tertiary}>项目</span><span className={"text-right "+dn}>↓ 接收</span><span className={"text-right "+up}>↑ 发送</span></div>
     {iface.map(([name,rx,tx],i)=><div key={name} className={"grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] items-center gap-2 px-3 py-2 text-[length:var(--u5-fs-sm)] "+(i>0?"border-t border-[var(--u5-hairline)]":"")}><span className={muted}>{name}</span><span className={cell(rx,i>0)}>{num(rx)}</span><span className={cell(tx,i>0)}>{num(tx)}</span></div>)}
    </div>
   </div>
   <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
    <div className="flex flex-wrap items-baseline gap-x-2"><h3 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">隧道进程</h3><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>{present?"MTUN 进程累计计数":"当前进程指标未采样或已失效"}</span></div>
    <div className="grid grid-cols-3 gap-2">
     <StatTile label="握手成功" value={num(present?p.handshake_ok:undefined)} tone={present&&valid(p.handshake_ok)&&p.handshake_ok>0?"ok":"muted"}/>
     <StatTile label="握手超时" value={num(present?p.handshake_timeout:undefined)} tone={countTone(present?p.handshake_timeout:undefined)}/>
     <StatTile label="认证失败" value={num(present?p.rx_auth_fail:undefined)} tone={countTone(present?p.rx_auth_fail:undefined)}/>
     <StatTile label="重放拒绝" value={num(present?p.rx_replay:undefined)} tone={countTone(present?p.rx_replay:undefined)}/>
     <StatTile label="无会话" value={num(present?p.rx_no_session:undefined)} tone={countTone(present?p.rx_no_session:undefined)}/>
     <StatTile label="无效包" value={num(present?p.rx_bad:undefined)} tone={countTone(present?p.rx_bad:undefined)}/>
     <StatTile label="TUN 写入错误" value={num(present?p.tun_write_err:undefined)} tone={countTone(present?p.tun_write_err:undefined)}/>
     <StatTile label="进程 CPU" value={pct(t.proc_cpu_pct)}/>
     <StatTile label="内存 RSS" value={mb(t.rss_kb)}/>
    </div>
   </div>
   <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
    <div className="flex flex-wrap items-baseline gap-x-2"><h3 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">系统 UDP 统计</h3><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>系统全局累计计数，不是单一 MTUN 隧道指标</span></div>
    <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
     <StatTile label="输入报文" value={num(t.udp?.in_datagrams)}/>
     <StatTile label="输出报文" value={num(t.udp?.out_datagrams)}/>
     <StatTile label="输入错误" value={num(t.udp?.in_errors)} tone={countTone(t.udp?.in_errors)}/>
     <StatTile label="接收缓冲错误" value={num(t.udp?.rcvbuf_errors)} tone={countTone(t.udp?.rcvbuf_errors)}/>
     <StatTile label="发送缓冲错误" value={num(t.udp?.sndbuf_errors)} tone={countTone(t.udp?.sndbuf_errors)}/>
     <StatTile label="Softnet 丢弃" value={num(t.udp?.softnet_dropped)} tone={countTone(t.udp?.softnet_dropped)}/>
    </div>
   </div>
  </div>
 </section>
}
function normServer(raw:string){const s=raw.trim().replace(/：/g,":").replace(/［/g,"[").replace(/］/g,"]");if(/^(?:\[[^\]]+\]|[A-Za-z0-9.-]+):\d+$/.test(s))return s;const i=s.lastIndexOf(":");if(i>0&&/^\d+$/.test(s.slice(i+1))&&s.slice(0,i).includes(":"))return "["+s.slice(0,i)+"]"+s.slice(i);return s}
function TunForm({p,value}:{p:Props;value:TunnelPayload}){
 const initial=()=>({server:value.server??"",key:"",tun:value.tun??"mtun0",addr:value.addr??"",mtu:String(value.mtu??""),mark:value.mark??"",lan:value.lan??""});
 const [v,S]=useState(initial),[show,SS]=useState(false);
 const set=(k:keyof typeof v,x:string)=>S(old=>({...old,[k]:x}));
 const uniq=(xs:string[])=>Array.from(new Set(xs.filter(Boolean)));
 const mtuOpts=uniq(["1360","1280","1380","1400",v.mtu]).map(x=>({value:x,label:x==="1360"?"1360（推荐）":x==="1280"?"1280（最保守）":x==="1400"?"1400（上限）":x}));
 const addrOpts=uniq(["10.8.0.1/24",v.addr]).map(x=>({value:x,label:x==="10.8.0.1/24"?"10.8.0.1/24（默认）":x+"（当前配置）"}));
 const markOpts=uniq(["0x66",v.mark]).map(x=>({value:x,label:x==="0x66"?"0x66（默认）":x+"（当前配置）"}));
 const lanOpts=uniq([...(value.interfaces??[]).filter(x=>x!==v.tun),"br-lan",v.lan]).map(x=>({value:x,label:x===value.lan?x+"（当前）":x}));
 const gen=()=>p.perform(async()=>{const a=await p.api.tunnelAction("genkey");if(a.key){S(old=>({...old,key:a.key??""}));SS(true);return {ok:true,message:"已生成新密钥；保存配置前不会应用。"}}return a});
 const save=()=>{let keyOK=!v.key;try{if(v.key)keyOK=atob(v.key).length===32}catch{}const server=normServer(v.server);const m=server.match(/^(?:\[[0-9A-Fa-f:]+\]|[A-Za-z0-9.-]+):(\d{1,5})$/);if(!m||+m[1]<1||+m[1]>65535||!keyOK||!validIface(v.tun)||!validIface(v.lan)||!validCIDR(v.addr)||!validMark(v.mark)||!Number.isInteger(+v.mtu)||+v.mtu<576||+v.mtu>1400){p.notice("请检查服务器地址（host:端口 或 [IPv6]:端口）与新共享密钥。");return}if(server!==v.server)S(old=>({...old,server}));p.ask("保存 MTUN 配置","保存将应用配置并重启隧道，可能中断当前转发。",()=>p.perform(()=>p.api.saveTunnel({...v,server,mtu:+v.mtu}),()=>{S(old=>({...old,key:""}));SS(false);p.refresh()}))};
 return <section className="u5-m-card flex flex-col gap-4 p-4 md:p-5">
  <div><h2 className={title}>隧道参数</h2><p className={"mt-1 text-[length:var(--u5-fs-xs)] "+tertiary}>接口、地址、MTU、标记与 LAN 接口由设备自动识别或下拉选择，避免手填出错；服务器地址与密钥按服务端提供填写</p></div>
  <div className="flex flex-col gap-4">
   <FormBlock name="远端连接" desc="服务器地址与预共享密钥（唯一需要手动填写的连接凭据）">
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
     <Field label="服务器地址" value={v.server} onChange={x=>set("server",x)} help="支持 域名:端口 或 [IPv6]:端口；裸 IPv6 会在保存时自动补全方括号"/>
     <Field label="新共享密钥" value={v.key} type={show?"text":"password"} onChange={x=>set("key",x)} help="Base64 编码 32 字节；留空不修改"/>
    </div>
    <div className="flex flex-wrap items-center gap-2">
     <B disabled={p.busy} onClick={gen}>生成新密钥</B>
     <button type="button" className={"inline-flex items-center gap-1 px-2 text-[length:var(--u5-fs-sm)] "+tertiary} onClick={()=>SS(x=>!x)}>{show?<IconEyeOff size={14}/>:<IconEye size={14}/>} {show?"隐藏新密钥":"显示新密钥"}</button>
    </div>
   </FormBlock>
   <FormBlock name="隧道接口" desc="TUN 接口自动识别；地址与 MTU 使用下拉预设">
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
     <div className="ji2-field flex flex-col gap-1.5"><span className="text-[length:var(--u5-fs-sm)] font-medium">TUN 接口</span><div className="u5-mono flex h-[var(--u5-ctrl-h)] items-center rounded-[var(--u5-r-ctrl)] border border-[var(--u5-border)] bg-[var(--u5-subtle)] px-2.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{v.tun}</div><span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>由隧道服务自动创建，无需修改</span></div>
     <SelectField full label="TUN 地址" value={v.addr} onChange={x=>set("addr",x)} options={addrOpts} help="需与 VPS 端 ADDR 同网段，通常保持当前值"/>
     <SelectField full label="MTU" value={v.mtu} onChange={x=>set("mtu",x)} options={mtuOpts} help="1360 适用于绝大多数 IPv6 链路"/>
    </div>
   </FormBlock>
   <FormBlock name="策略路由" desc="路由标记与局域网侧接口，从预设或设备接口中选择">
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
     <SelectField full label="路由标记" value={v.mark} onChange={x=>set("mark",x)} options={markOpts} help="区分隧道自身流量与转发流量，保持默认即可"/>
     <SelectField full label="LAN 接口名" value={v.lan} onChange={x=>set("lan",x)} options={lanOpts} help={value.interfaces?.length?"自动读取设备网络接口（共 "+value.interfaces.length+" 个），默认 br-lan":"未读取到接口列表，保留默认 br-lan"}/>
    </div>
   </FormBlock>
   <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--u5-hairline)] pt-4">
    <span className={"text-[length:var(--u5-fs-xs)] "+tertiary}>保存后将应用配置并重启隧道，可能短暂中断转发</span>
    <Save onSave={save} onCancel={()=>{S(initial());SS(false)}} busy={p.busy} label="保存配置"/>
   </div>
  </div>
 </section>
}
function Tunnel(p:Props){
 const t=metrics(p),[testResult,TR]=useState<WriteReply|null>(null);
 const action=(a:TunnelAction,label:string)=>p.ask(label,a==="stop"?"停止后策略仍可能保持 fail-closed；相关流量会中断，不能认为会自动改走 WAN。":a==="test"?"检查服务器路由、策略与出口 IP；路由器会访问公开出口 IP 查询服务，可能需要约 20 秒。这不是网速测试。":"将操作当前 MTUN 服务或策略，可能短暂中断转发。",()=>p.perform(async()=>{const v=await p.api.tunnelAction(a);if(a==="test")TR(v);return v},()=>{if(a!=="test")p.refresh()}),a==="stop");
 const running=t.running,{last,slots,axis}=rateSeries(p.history,running,p.rateNow);
 const health=[{n:"底层链路",v:t.underlay_ok},{n:"策略路由",v:t.policy_ok},{n:"策略规则",v:t.rule_ok}];
 const subline=running===true?"服务在线"+(valid(t.proc?.uptime_sec)?` · 已运行 ${uptime(t.proc.uptime_sec)}`:"")+(valid(t.pid)?` · PID ${t.pid}`:""):running===false?"服务已停止 · 转发策略可能保持 fail-closed":"等待读取隧道状态…";
 const testOK=!!testResult&&testResult.ok!==false&&!testResult.egress_direct&&testResult.policy_ok!==false&&!testResult.error;
 return <PageWrap p={p}>
  <Heading name="MTUN 隧道" desc="服务状态、实时吞吐、路由健康与隧道配置" right={<B onClick={p.refresh}>刷新</B>}/>
  <div className="flex flex-col gap-4">
   <section className="u5-m-card flex flex-col gap-4 p-4 md:p-5">
    <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
     <div className="flex min-w-0 items-center gap-3">
      <div className={"flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] "+(running?"bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]":"bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]")}><IconRoute size={22}/></div>
      <div className="min-w-0">
       <div className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{running===undefined?dash:running?"隧道运行中":"隧道已停止"}</div>
       <div className={"mt-0.5 text-[length:var(--u5-fs-sm)] "+tertiary}>{subline}</div>
      </div>
     </div>
     <div className="grid w-full grid-cols-3 gap-2 sm:w-auto">
      {health.map(x=>{const on=x.v===true,bad=x.v===false;return <div key={x.n} className={"flex items-center gap-2 rounded-[var(--u5-r-ctrl)] border px-2.5 py-2 "+(bad?"border-[var(--u5-warn)] bg-[var(--u5-warn-soft)]":"border-[var(--u5-hairline)] bg-[var(--u5-subtle)]")}>
       {on?<IconCircleCheck size={17} variant="line-duo" className="shrink-0 text-[var(--u5-ok)]"/>:<IconCircleAlert size={17} className={"shrink-0 "+(bad?"text-[var(--u5-warn)]":tertiary)}/>}
       <div className="min-w-0"><div className={"whitespace-nowrap text-[length:var(--u5-fs-xs)] "+tertiary}>{x.n}</div><div className={"text-[length:var(--u5-fs-sm)] font-semibold "+(on?"text-[var(--u5-ok)]":bad?"text-[var(--u5-warn)]":tertiary)}>{x.v===undefined?dash:x.v?"正常":"异常"}</div></div>
      </div>})}
     </div>
    </div>
    <div className="grid grid-cols-2 gap-x-6 gap-y-3 border-t border-[var(--u5-hairline)] pt-3 md:grid-cols-4">
     <Fact label="远端服务器" value={txt(t.server)} wide className="col-span-2 md:col-span-1"/>
     <Fact label="隧道接口" value={txt(t.tun)}/>
     <Fact label="隧道地址" value={txt(t.addr)}/>
     <Fact label="MTU / 路由标记" value={txt(t.mtu)+" · "+txt(t.mark)}/>
    </div>
    <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
     <div className="flex flex-wrap items-center gap-2">
      {running===true
       ? <><B primary disabled={p.busy} onClick={()=>action("test","检查连接")}>检查连接</B><B disabled={p.busy} onClick={()=>action("restart","重启服务")}>重启服务</B><B disabled={p.busy} onClick={()=>action("netup","重建路由")}>重建路由</B><B danger className="ml-auto" disabled={p.busy} onClick={()=>action("stop","停止服务")}>停止服务</B></>
       : <><B primary disabled={p.busy||running===undefined} onClick={()=>action("start","启动服务")}>启动服务</B><B disabled={p.busy} onClick={()=>action("restart","重启服务")}>重启服务</B><B disabled={p.busy} onClick={()=>action("netup","重建路由")}>重建路由</B><B disabled={p.busy} onClick={()=>action("test","检查连接")}>检查连接</B></>}
     </div>
     <p className={"text-[length:var(--u5-fs-xs)] "+tertiary}>重启、停止或重建路由可能短暂中断转发。</p>
    </div>
   </section>
   {testResult&&<section className="u5-m-card flex flex-col gap-3 p-4 md:p-5">
    <div className="flex items-center gap-2">
     {testOK?<IconCircleCheck size={18} variant="line-duo" className="text-[var(--u5-ok)]"/>:<IconCircleAlert size={18} className="text-[var(--u5-warn)]"/>}
     <h2 className={title}>连接检查结果</h2>
    </div>
    <div className="grid grid-cols-2 gap-x-6 gap-y-3 md:grid-cols-4">
     <Fact label="服务器 IP" value={txt(testResult.server_ip)} wide/>
     <Fact label="出口 IP" value={txt(testResult.egress_ip)} wide/>
     <Fact label="路由" value={txt(testResult.route)} wide/>
     <div className="min-w-0"><div className={"text-[length:var(--u5-fs-xs)] "+tertiary}>策略</div><div className="mt-0.5 text-[length:var(--u5-fs-sm)] font-semibold"><Status on={testResult.policy_ok} label={testResult.policy_ok===undefined?dash:testResult.policy_ok?"正常":"异常"}/></div></div>
    </div>
    {testResult.egress_direct&&<p className="rounded-[var(--u5-r-ctrl)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-bad)]">警告：出口为直连，未通过隧道。</p>}
    {testResult.error&&<p className="rounded-[var(--u5-r-ctrl)] bg-[var(--u5-warn-soft)] px-3 py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">{testResult.error}</p>}
   </section>}
   <section className="u5-m-card flex flex-col gap-3 p-4 md:p-5">
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
     <div className="flex flex-wrap items-center gap-3">
      <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">实时吞吐</h2>
      <span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium"><span className={up}>↑ {fmtMbps(last?.up)}</span><span className={dn}>↓ {fmtMbps(last?.down)}</span></span>
     </div>
     <span className={"u5-mono text-[length:var(--u5-fs-xs)] "+tertiary}>{p.preview?"合成示例 · ":""}TUN 字节差 · 近 15 分钟</span>
    </div>
    <div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden"><DualAreaChart downSeries={slots.map(x=>x.down)} upSeries={slots.map(x=>x.up)} xLabels={axis} height={200} stretch/></div>
    <div className="grid grid-cols-2 gap-4 border-t border-[var(--u5-hairline)] pt-3">
     <div><div className={"flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] "+tertiary}><span className={dn}>↓</span> 接收累计（TUN）</div><div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{bytes(t.rx_bytes)}</div></div>
     <div className="border-l border-[var(--u5-hairline)] pl-4"><div className={"flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] "+tertiary}><span className={up}>↑</span> 发送累计（TUN）</div><div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{bytes(t.tx_bytes)}</div></div>
    </div>
   </section>
   {p.tunnel?<TunForm key={JSON.stringify([p.tunnel.server,p.tunnel.tun,p.tunnel.addr,p.tunnel.mtu,p.tunnel.mark,p.tunnel.lan])} p={p} value={p.tunnel}/>:<p className={"u5-m-card p-4 text-center text-[length:var(--u5-fs-sm)] "+tertiary}>等待读取隧道配置…</p>}
   <TunnelStats t={t}/>
  </div>
 </PageWrap>
}
function Logs(p:Props){const [filter,F]=useState<"all"|"info"|"notice"|"warn">("all");const rows=(p.logData?.lines??[]).map(lineParts).filter(x=>filter==="all"||x[1]===filter||filter==="warn"&&x[1]==="warning");return <PageWrap p={p}><Heading name="系统日志" desc="本地 logread · 搜索在现有接口执行" right={<B onClick={p.refresh}>刷新</B>}/><div className="flex flex-wrap items-center justify-between gap-3 pb-4"><div className="flex gap-2 flex-wrap"><CapsuleSeg value={filter} onChange={F} options={[{id:"all",label:"全部"},{id:"info",label:"Info"},{id:"notice",label:"Notice"},{id:"warn",label:"Warn"}]}/><UniFiSelect value={String(p.logLines)} onChange={x=>p.setLogLines(+x)} options={[100,200,500].map(x=>({value:String(x),label:x+" 行"}))} ariaLabel="日志行数"/></div><Search value={p.logQuery} set={p.setLogQuery} placeholder="搜索日志"/></div><div className={"pb-2 text-[length:var(--u5-fs-xs)] "+tertiary}>当前显示 {rows.length} / {num(p.logData?.total)} 行</div><div className="u5-m-card md:bg-transparent md:!border-0 md:p-0 p-3"><div className="flex flex-col">{rows.map(([time,lv,src,msg],i)=><div key={i} className="ji2-log-row u5-mono border-b border-[var(--u5-hairline)] py-3 text-[length:var(--u5-fs-sm)]"><span className={tertiary}>{time}</span><span className={lv==="warn"||lv==="warning"?"text-[var(--u5-warn)]":lv==="notice"?"text-[var(--u5-blue)]":muted}>{lv}</span><span className="break-words">{src}</span><span className="break-words">{msg}</span></div>)}</div>{!rows.length&&<p className={"py-10 text-center "+tertiary}>没有匹配日志</p>}</div></PageWrap>}
function BrandForm({p}:{p:Props}){const [name,S]=useState(p.brand);useEffect(()=>{S(p.brand)},[p.brand]);const save=()=>{const t=name.trim().replace(/\s+/g," ");if([...t].length>16){p.notice("控制台名称最多 16 个字符。");return}void p.perform(()=>p.api.saveBrand(t).then(r=>{if(typeof r.title==="string"&&r.title){p.setBrand(r.title);S(r.title)}return r}),()=>{p.refresh()})};return <Group name="控制台名称" desc="显示在控制台左上角、移动端顶部与登录页；最多 16 个字符，留空保存恢复默认 JI2"><div className="ji2-form-grid"><Field label="控制台名称" value={name} onChange={S} help="例如 My Gateway；留空保存恢复默认 JI2"/></div><Save onSave={save} onCancel={()=>S(p.brand)} busy={p.busy} label="保存名称"/></Group>}
function System(p:Props){const [old,O]=useState(""),[pass,P]=useState(""),[again,A]=useState(""),s=p.data.system??{};const clear=()=>{O("");P("");A("")};const submit=()=>{const len=new TextEncoder().encode(pass).length;if(!old||len<6||len>64||pass!==again||pass===old){p.notice("请检查旧密码、新密码长度及两次输入是否一致。");return}p.ask("修改管理密码","同时修改 root 的 SSH 与 Web 登录密码。",()=>p.perform(()=>p.api.changePassword(old,pass),clear))};const ops:[SystemAction,string,string][]=[["reboot","重启设备","设备将断开并重新启动"],["restart_wan","重新连接 WAN","触发 WAN 重连，可能暂时断网"],["reload_firewall","重载防火墙","重新应用已有规则"],["restart_dnsmasq","重启 dnsmasq","重新启动本地 DNS / DHCP"],["reload_network","重载网络","短时影响已有连接"],["restart_mtun","重启 MTUN","短时影响隧道转发"]];return <PageWrap p={p}><Heading name="系统设置" desc="设备信息、本地管理与系统维护" right={<B onClick={p.refresh}>刷新</B>}/><BrandForm p={p}/><Group name="设备信息" desc={txt(s.model)}><div className="ji2-form-grid"><div><Row label="架构">{txt(s.arch)}</Row><Row label="CPU 核数">{txt(s.cpu_cores)}</Row><Row label="内存 / Overlay">{mb(s.mem_total_kb)} / {mb(s.flash_total_kb)}</Row></div><div><Row label="固件">{txt(s.release)}</Row><Row label="内核">{txt(s.kernel)}</Row><Row label="运行时间">{uptime(s.uptime_sec)}</Row><Row label="管理地址">{txt(lanIP(p))}</Row></div></div></Group><Group name="管理密码" desc="当前 root 用户；不会持久保存输入内容"><div className="ji2-form-grid"><Field label="当前密码" value={old} type="password" onChange={O}/><Field label="新密码" value={pass} type="password" onChange={P}/><Field label="确认新密码" value={again} type="password" onChange={A}/></div><Save onCancel={clear} onSave={submit} busy={p.busy} label="修改密码"/></Group><Group name="系统维护" desc="操作可能中断现有网络/转发连接"><div className="flex flex-col gap-1">{ops.map(([action,name,desc])=><div key={action} className="flex items-center justify-between gap-3 border-b border-[var(--u5-hairline)] py-2"><div><span className="font-medium">{name}</span><div className={"mt-1 text-[length:var(--u5-fs-xs)] "+tertiary}>{desc}</div></div><B disabled={p.busy} danger={action==="reboot"} onClick={()=>p.ask(name,desc+"。确认后才提交。",()=>p.perform(()=>p.api.systemAction(action),p.refresh),action==="reboot")}>执行</B></div>)}<div className="flex items-center justify-between gap-3 py-2"><span>退出管理会话</span><B disabled={p.busy} onClick={()=>p.ask("退出登录","结束当前管理会话。",()=>p.perform(()=>p.api.logout(),p.loggedOut))}>退出</B></div></div><div className="flex items-center justify-between gap-2 pt-2"><span>主题外观</span><B onClick={p.theme}>{p.dark?"切换浅色":"切换深色"}</B></div><p className={"pt-2 text-[length:var(--u5-fs-xs)] "+tertiary}>界面使用 HomeLab OS 原始 MIT 组件与样式，已针对 JI2 裁剪。</p></Group></PageWrap>}


function errorText(e:unknown){return e instanceof Error?e.message:"操作失败，请检查连接"}
function errorCode(e:unknown){return typeof e==="object"&&e!==null?Number((e as {status?:number;statusCode?:number}).status??(e as {statusCode?:number}).statusCode):0}
function stripRadio(w:WirelessPayload):WirelessPayload{return {...w,radios:w.radios?.map(({key:_key,...r})=>r)}}
function stripTunnel(t:TunnelPayload):TunnelPayload{const{key:_key,...safe}=t;return safe}
function sessionTheme(){try{return localStorage.getItem("ji2-theme")==="dark"}catch{return false}}
function LoginSun({size=15}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M18.7 5.3l-1.4 1.4M6.7 17.3l-1.4 1.4"/></svg>}
function LoginMoon({size=15}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M20.5 14.2A8.5 8.5 0 0 1 9.8 3.5a8.5 8.5 0 1 0 10.7 10.7Z"/></svg>}
function LoginLock({size=12}:{size?:number}){return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><rect x="4.5" y="10.5" width="15" height="10.5" rx="2.5"/><path d="M8 10.5V7.5a4 4 0 0 1 8 0v3"/></svg>}
function LoginScreen({auth,brand,dark,theme,preview,pass,setPass,error,busy,submit}:{auth:"loading"|"yes"|"no";brand:string;dark:boolean;theme:()=>void;preview:boolean;pass:string;setPass:(v:string)=>void;error:string;busy:boolean;submit:()=>Promise<void>}){
 const [show,SS]=useState(false);
 const name=brand.trim()||"JI2";
 const mark=([...name][0]??"J").toUpperCase();
 return <div className="ji2-login">
  <div className="ji2-login-bar">
   <button type="button" onClick={theme} className="ji2-login-theme" aria-label={dark?"切换浅色":"切换深色"}>{dark?<LoginSun/>:<LoginMoon/>}<span>{dark?"切换浅色":"切换深色"}</span></button>
  </div>
  <div className="ji2-login-body">
   <section className="ji2-login-card" aria-labelledby="ji2-login-brand">
    <header className="ji2-login-head">
     <div className="ji2-login-mark" aria-hidden="true">{mark}</div>
     <h1 id="ji2-login-brand" className="ji2-login-brand">{name}</h1>
     <p className="ji2-login-sub">本地网关管理</p>
    </header>
    {auth==="loading"?<div className="ji2-login-loading" role="status"><span className="ji2-login-spinner" aria-hidden="true"/><span>正在检查会话…</span></div>:
    <form className="ji2-login-form" onSubmit={e=>{e.preventDefault();void submit()}} noValidate>
     <label className="ji2-login-label" htmlFor="ji2-login-pass">root 管理密码</label>
     <div className="ji2-login-field">
      <input id="ji2-login-pass" className="ji2-login-input" autoComplete="current-password" autoFocus type={show?"text":"password"} value={pass} onChange={e=>setPass(e.target.value)} placeholder="输入管理密码" aria-invalid={error?true:undefined} aria-describedby={error?"ji2-login-error":undefined}/>
      <button type="button" className="ji2-login-eye" onClick={()=>SS(v=>!v)} aria-label={show?"隐藏密码":"显示密码"} title={show?"隐藏密码":"显示密码"}>{show?<IconEyeOff size={16}/>:<IconEye size={16}/>}</button>
     </div>
     {error&&<p id="ji2-login-error" className="ji2-login-error" role="alert"><IconCircleAlert size={15}/><span>{error}</span></p>}
     <button type="submit" disabled={busy||!pass} className="u5-btn u5-btn-primary ji2-login-submit">{busy?"登录中…":"登录"}</button>
    </form>}
    <footer className="ji2-login-foot">
     <span className="ji2-login-note"><LoginLock/>{preview?"离线预览":"仅局域网访问"}</span>
     <span>凭据仅用于本次登录，不会保存在浏览器</span>
    </footer>
   </section>
  </div>
 </div>
}
export function App({api,preview=false,initialRates=[]}:{api:Api;preview?:boolean;initialRates?:RatePoint[]}){
 const start=location.hash.slice(1) as Page;
 const [page,SP]=useState<Page>(keys.includes(start)?start:"overview"),[auth,SA]=useState<"loading"|"yes"|"no">("loading"),[loginPass,LP]=useState(""),[loginError,LE]=useState(""),[busy,SB]=useState(false);
 const [dark,SD]=useState(sessionTheme),[live,SL]=useState(true),[fresh,SF]=useState<"connecting"|"live"|"paused"|"stale">("connecting"),[netError,NE]=useState("");
 const [data,DS]=useState<StatusPayload>({}),[network,NS]=useState<NetworkPayload>(),[wireless,WS]=useState<WirelessPayload>(),[tunnel,TS]=useState<TunnelPayload>();
 const [deviceList,CL]=useState<Device[]>(),[logData,LD]=useState<LogsPayload>(),[brandTitle,BT]=useState("JI2"),[history,HS]=useState<RatePoint[]>(initialRates),[rateNow,RN]=useState(Date.now()),[revision,RV]=useState(0),[logQuery,LQ]=useState(""),[logLines,LL]=useState(200);
 const [target,ST]=useState<Device|null>(null),[openSearch,SS]=useState(false),[query,SQ]=useState(""),[pending,PD]=useState<{title:string;desc:string;fn:()=>Promise<void>;danger:boolean}|null>(null),[toastText,TT]=useState("");
 const rateSinceRef=useRef(initialRates.at(-1)?.at??0);
 const writeRef=useRef(false);
 const clearSession=useCallback(()=>{SA("no");DS({});NS(undefined);WS(undefined);TS(undefined);CL(undefined);LD(undefined);HS([]);rateSinceRef.current=0;RN(Date.now());SF("connecting");NE("");LP("");ST(null);SS(false);PD(null)},[]);
 const go=(p:Page)=>{SP(p);try{historyAPI(p)}catch{};window.scrollTo(0,0);ST(null);SS(false)};
 function historyAPI(p:Page){window.history.replaceState(null,"","#"+p)}
 const refresh=useCallback(()=>RV(x=>x+1),[]);
 const theme=()=>SD(v=>!v);
 useEffect(()=>{document.documentElement.classList.toggle("dark",dark);try{localStorage.setItem("ji2-theme",dark?"dark":"light")}catch{}},[dark]);
 useEffect(()=>{if(toastText){const t=setTimeout(()=>TT(""),5000);return()=>clearTimeout(t)}},[toastText]);
 useEffect(()=>{
  const name=brandTitle.trim()||"JI2";
  document.title=preview?`${name} · 离线预览`:`${name} · 网关管理`;
  const ch=([...name][0]??"J").toUpperCase();
  const esc=(c:string)=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]??c);
  const svg=`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><rect x="2" y="2" width="44" height="44" rx="11" fill="#006fff"/><text x="24" y="25.5" text-anchor="middle" dominant-baseline="central" font-family="-apple-system,Segoe UI,sans-serif" font-size="25" font-weight="700" fill="#fff">${esc(ch)}</text></svg>`;
  let link=document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if(!link){link=document.createElement("link");link.rel="icon";link.type="image/svg+xml";document.head.appendChild(link)}
  link.href="data:image/svg+xml,"+encodeURIComponent(svg);
 },[brandTitle,preview]);
 useEffect(()=>{const c=new AbortController();api.auth(c.signal).then(r=>{if(!c.signal.aborted)SA(r.authed?"yes":"no")}).catch(e=>{if(!c.signal.aborted){LE(errorText(e));SA("no")}});api.brand(c.signal).then(r=>{if(!c.signal.aborted&&typeof r.title==="string"&&r.title.trim())BT(r.title)}).catch(()=>{});return()=>c.abort()},[api]);
 const unauthorized=useCallback((err:unknown)=>{if(errorCode(err)===401){clearSession();LE("登录已过期，请重新登录。");return true}return false},[clearSession]);
 const onStatus=useCallback((r:StatusPayload)=>{DS(r);if(typeof r.system?.title==="string"&&r.system.title.trim())BT(r.system.title);SF("live");NE("")},[]);
 const applyRates=useCallback((r:RatesPayload)=>{
  const now=typeof r.now==="number"&&Number.isFinite(r.now)?r.now:Date.now();
  RN(now);
  const prev=rateSinceRef.current;
  const fresh=(Array.isArray(r.points)?r.points:[]).filter(p=>p&&Number.isSafeInteger(p.at)&&Number.isFinite(p.up)&&Number.isFinite(p.down)&&p.at>prev).sort((a,b)=>a.at-b.at);
  if(!fresh.length)return;
  rateSinceRef.current=fresh[fresh.length-1].at;
  HS(old=>{
   const cutoff=now-900000;
   return old.concat(fresh).filter(p=>p.at>=cutoff).slice(-900);
  });
 },[]);
 useEffect(()=>{
  if(auth!=="yes"||page==="timeline")return;
  const ctrl=new AbortController();let disposed=false;let timer:ReturnType<typeof setTimeout>|undefined;let running=false,clientAt=0;
  // Every route owns its read requests; no post requests are issued from polling.
  async function safe<T>(promise:Promise<T>,apply:(v:T)=>void,isStatus=false){try{const v=await promise;if(!disposed)apply(v)}catch(e){if(disposed||ctrl.signal.aborted)return;if(unauthorized(e))return;if(isStatus)SF("stale");NE(errorText(e))}}
  async function once(){
    const s=ctrl.signal;
    if(page==="overview"){await Promise.all([safe(api.status(s),onStatus,true),safe(api.clients(s),x=>CL(x.clients?.map(deviceOf)??[])),safe(api.wireless(s),x=>WS(stripRadio(x))),safe(api.rates(rateSinceRef.current,s),applyRates)]);clientAt=Date.now()}
    else if(page==="hardware")await Promise.all([safe(api.network(s),NS),safe(api.wireless(s),x=>WS(stripRadio(x))),safe(api.status(s),onStatus,true)]);
    else if(page==="proxy")await Promise.all([safe(api.tunnel(s),x=>TS(stripTunnel(x))),safe(api.status(s),onStatus,true),safe(api.rates(rateSinceRef.current,s),applyRates)]);
    else if(page==="clients")await safe(api.clients(s),x=>CL(x.clients?.map(deviceOf)??[]));
    else if(page==="settings")await safe(api.status(s),onStatus,true)
  }
  const polled=page==="overview"||page==="proxy";
  async function tick(){if(disposed||running||!polled||!live||document.hidden)return;running=true;try{const jobs=[safe(api.status(ctrl.signal),onStatus,true),safe(api.rates(rateSinceRef.current,ctrl.signal),applyRates)];if(page==="overview"&&Date.now()-clientAt>=15000){clientAt=Date.now();jobs.push(safe(api.clients(ctrl.signal),x=>CL(x.clients?.map(deviceOf)??[])))}await Promise.all(jobs)}finally{running=false;if(!disposed&&!document.hidden&&live)timer=setTimeout(tick,5000)}}
  function visibility(){if(disposed||!polled)return;if(document.hidden){if(timer)clearTimeout(timer)}else if(live&&!running&&!timer)void tick();else if(live&&!running){clearTimeout(timer);timer=undefined;void tick()}}
  NE("");void once().then(()=>{if(!disposed&&polled&&live&&!document.hidden)timer=setTimeout(tick,5000)});
  document.addEventListener("visibilitychange",visibility);
  return()=>{disposed=true;ctrl.abort();if(timer)clearTimeout(timer);document.removeEventListener("visibilitychange",visibility)};
 },[api,auth,page,revision,live,onStatus,applyRates,unauthorized]);
 useEffect(()=>{
  if(auth!=="yes"||page!=="timeline")return;
  const c=new AbortController();
  const bounded=(q:string)=>{let v=q;while(new TextEncoder().encode(v).length>64)v=v.slice(0,-1);return v};
  const delay=setTimeout(()=>{api.logs(logLines,bounded(logQuery),c.signal).then(v=>{if(!c.signal.aborted){LD(v);NE("")}}).catch(e=>{if(!c.signal.aborted&&!unauthorized(e))NE(errorText(e))})},180);
  return()=>{clearTimeout(delay);c.abort()}
 },[api,auth,page,logLines,logQuery,revision,unauthorized]);
 const perform=async(fn:()=>Promise<WriteReply|void>,success?:()=>void)=>{
  if(writeRef.current)return;writeRef.current=true;SB(true);
  try{
   const r=await fn();if(r&&r.ok===false){TT(r.error||r.message||"操作未成功");return}
   if(r?.error&&!r.ok){TT(r.error);return}
   const bad=r?.restarted===false?"配置已保存，但 MTUN 未确认重启；请核实服务状态。":r?.reloaded===false?"无线配置已保存，但未确认重新加载。":"";
   TT(bad||r?.message||"请求已提交，请查看当前状态。");
   if(r?.lan_changed){TT((r.message||"LAN 地址已改变。")+" 请使用新管理地址重新连接。");return}
   success?.();
  }catch(e){if(!unauthorized(e)){TT(errorText(e)+"；未自动重试，请核对设备状态。")}}
  finally{writeRef.current=false;SB(false)}
 };
 const ask:Confirm=(title,desc,fn,danger=false)=>{if(!writeRef.current)PD({title:preview?"模拟"+title:title,desc:desc+(preview?" 本次为离线模拟。":""),fn,danger})};
 const login=async()=>{if(writeRef.current||!loginPass)return;writeRef.current=true;SB(true);LE("");try{await api.login(loginPass);LP("");SA("yes")}catch(e){LP("");LE(errorText(e))}finally{writeRef.current=false;SB(false)}};
 if(auth!=="yes")return <LoginScreen auth={auth} brand={brandTitle} dark={dark} theme={theme} preview={preview} pass={loginPass} setPass={v=>{LP(v);if(loginError)LE("")}} error={loginError} busy={busy} submit={login}/>;
 const p:Props={page,api,preview,data,network,wireless,tunnel,deviceList,history,rateNow,logData,go,openDevice:ST,search:()=>{SQ("");SS(true)},dark,theme,refresh,busy,perform,ask,notice:TT,loggedOut:clearSession,setLogQuery:LQ,logQuery,logLines,setLogLines:LL,brand:brandTitle,setBrand:BT};
 const View=page==="overview"?Overview:page==="clients"?Clients:page==="hardware"?Network:page==="proxy"?Tunnel:page==="timeline"?Logs:System;
 const stale=!live?"paused":fresh;
 return <><JI2Shell preview={preview} brand={brandTitle} activeModule={page} onSelectModule={go} tabs={[{id:page,label:labels[page]}]} activeTab={page} onSelectTab={()=>{}} live={live} freshness={stale} onToggleLive={()=>SL(v=>!v)} dark={dark} onToggleTheme={theme} onSearchGo={p.search} unreadAlarms={0} statusBar={netError?<div role="alert" className="shrink-0 bg-[var(--u5-warn-soft)] px-4 py-1.5 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">{netError}　<button onClick={refresh}>重新读取</button></div>:null}><View key={page} {...p}/></JI2Shell><CenteredModal open={target!==null} maxWidth={440} onClose={()=>ST(null)} ariaLabel="终端详情">{target&&<><ModalHeader title={target.name} subtitle={target.ip} icon={<HardwareGlyph kind={target.kind} size="md"/>} badge={<Status on={target.online} label={target.online===undefined?dash:target.online?"近期活动":"未活动"}/>} onClose={()=>ST(null)}/><div className="px-5 pb-5"><Row label="IP 地址">{target.ip}</Row><Row label="MAC 地址">{target.mac}</Row><Row label="本地接口">{target.iface}</Row><Row label="租约剩余">{target.lease}</Row><p className={"mt-4 text-[length:var(--u5-fs-xs)] "+tertiary}>DHCP / ARP 记录；近期活动不代表即时探活，不包含逐设备流量。</p></div></>}</CenteredModal>
 <CenteredModal open={openSearch} maxWidth={425} onClose={()=>SS(false)} ariaLabel="搜索页面"><ModalHeader title="搜索页面" onClose={()=>SS(false)}/><div className="px-5 pb-5"><Search value={query} set={SQ} placeholder="输入页面名称"/><div className="mt-3 flex flex-col gap-1">{keys.filter(k=>labels[k].toLowerCase().includes(query.toLowerCase())).map(k=>{const IC=icons[k];return <button key={k} className="flex items-center gap-3 rounded-lg px-2 py-3 hover:bg-[var(--u5-hover)]" onClick={()=>go(k)}><IC size={17}/>{labels[k]}<IconChevronRight className="ml-auto text-[var(--u5-ink-3)]" size={14}/></button>})}</div></div></CenteredModal>
 <ConfirmDialog open={!!pending} title={pending?.title} description={pending?.desc} danger={pending?.danger} busy={busy} confirmLabel={preview?"确认（模拟）":"确认"} onCancel={()=>{if(!busy)PD(null)}} onConfirm={()=>{const f=pending?.fn;PD(null);if(f)void f()}}/>
 {toastText&&<div role="status" className="ji2-toast">{toastText}</div>}</>
}

