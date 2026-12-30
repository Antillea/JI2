/** Offline preview only. This module is imported by preview-entry and never by production-entry. */
import type {Api,StatusPayload,NetworkForm,NetworkPayload,WirelessPayload,RadioForm,TunnelForm,TunnelPayload,TunnelStatus,Client,LogsPayload,RatePoint,RatesPayload,WriteReply,TunnelAction,SystemAction} from "./wire";
const fakeClients:Client[]=[
{hostname:"MacBook-Pro",ip:"192.168.77.106",mac:"02:11:22:33:44:01",online:true,expires:Date.now()/1000+42120,iface:"br-lan"},
{hostname:"工作电脑",ip:"192.168.77.110",mac:"02:11:22:33:44:02",online:true,expires:Date.now()/1000+40260,iface:"br-lan"},
{hostname:"iPhone",ip:"192.168.77.112",mac:"02:11:22:33:44:03",online:true,expires:Date.now()/1000+30000,iface:"br-lan"},
{hostname:"客厅电视",ip:"192.168.77.108",mac:"02:11:22:33:44:04",online:true,expires:Date.now()/1000+33300,iface:"br-lan"},
{hostname:"家庭 NAS",ip:"192.168.77.105",mac:"02:11:22:33:44:05",online:true,expires:Date.now()/1000+37920,iface:"br-lan"},
{hostname:"Android 手机",ip:"192.168.77.118",mac:"02:11:22:33:44:06",online:true,expires:Date.now()/1000+22320,iface:"br-lan"},
{hostname:"访客平板",ip:"192.168.77.121",mac:"02:11:22:33:44:07",online:false,expires:Date.now()/1000+8520,iface:"br-lan"},
{hostname:"旧笔记本",ip:"192.168.77.122",mac:"02:11:22:33:44:08",online:false,expires:Date.now()/1000+4080,iface:"br-lan"}];
const fakeLogs=[
"12-29 15:42:20 daemon.info mtun: Tunnel interface mtun0 is running",
"12-29 15:40:03 daemon.info dnsmasq-dhcp: DHCPACK(br-lan) 192.168.77.106 MacBook-Pro",
"12-29 15:39:42 daemon.notice netifd: Network device br-lan link is up",
"12-29 15:38:01 daemon.info dnsmasq-dhcp: DHCPACK(br-lan) 192.168.77.112 iPhone",
"12-29 15:34:25 daemon.notice mtun: Interface mtun0 activated",
"12-29 15:34:19 kern.info kernel: mt7620 wireless interface ready",
"12-29 15:34:13 daemon.warn netifd: IPv6 route is not configured",
"12-29 15:33:58 daemon.info dnsmasq-dhcp: DHCP service started",
"12-29 15:33:55 daemon.notice netifd: Interface wan is setting up now",
"12-29 15:33:12 daemon.info system: Synthetic demo timeline"];
// Original HomeLab MIT demo noise formula, independently seeded for JI2; included only in preview.
function mix(h:number){h^=h>>>16;h=Math.imul(h,2246822507);h^=h>>>13;h=Math.imul(h,3266489909);return(h^(h>>>16))>>>0}
const rnd=(seed:number,i=0)=>mix(seed^Math.imul(i+1,0x9e3779b1))/4294967296;
function noise(seed:number,x:number){const i=Math.floor(x),f=x-i,u=f*f*(3-2*f);return rnd(seed,i)*(1-u)+rnd(seed,i+1)*u}
const base=Date.now();
const rateBase=base-899000;
function rateAt(at:number):RatePoint{const i=Math.max(0,Math.round((at-rateBase)/1000));let burst=0;for(const [c,a,w] of [[40,0.9,15],[115,.8,20],[250,1.3,25],[325,.6,20],[480,1.4,30],[580,.6,15],[680,1,25],[805,.7,15],[870,.5,15]])burst+=a*Math.exp(-(((i-c)/w)**2));return {at,down:Math.round((1+10*noise(12,i/35)+22*burst+5*rnd(27,Math.floor(i/5))+4*noise(17,i/10))*10)/10,up:Math.round((.7+2.4*noise(18,i/20)+1.4*rnd(19,Math.floor(i/5))+burst)*10)/10}}
export const previewRates:RatePoint[]=Array.from({length:900},(_,i)=>rateAt(rateBase+i*1000));
const ok=(message:string):WriteReply=>({ok:true,message:"模拟："+message});
export class MockApi implements Api{
 logged=true;running=true;last=Date.now();rx=1331437568;tx=715128832;brandName="JI2";
 n:NetworkForm={hostname:"JI2",lan_ip:"192.168.77.1",lan_netmask:"255.255.255.0",dhcp_start:100,dhcp_limit:100,dns_servers:["1.1.1.1","9.9.9.9"]};
 radios:RadioForm[]=[{device:"radio0",enabled:true,ssid:"JI2-Home",key:"",channel:"6",htmode:"HT20",txpower:"auto"}];
 t:TunnelForm={server:"198.51.100.9:4000",key:"",tun:"mtun0",addr:"10.8.0.2/30",mtu:1380,mark:"0x66",lan:"br-lan"};
 async auth(){return{authed:this.logged}}
 async brand(){return{title:this.brandName}}
 async login(password:string){if(!password)throw Error("离线预览需要任意非空输入；请勿输入真实密码。");this.logged=true;return{ok:true}}
 async logout(){this.logged=false;return ok("已退出")}
 private tunStatus():TunnelStatus{return {configured:true,running:this.running,pid:this.running?712:0,iface_up:this.running,server:this.t.server,tun:this.t.tun,addr:this.t.addr,mtu:this.t.mtu,mark:this.t.mark,lan:this.t.lan,key_set:true,rx_bytes:this.rx,tx_bytes:this.tx,rx_packets:904321,tx_packets:487228,rx_dropped:3,tx_dropped:1,rx_errors:0,tx_errors:0,proc_cpu_pct:2.3,rss_kb:2420,proc:{present:this.running,role:"client",pid:712,uptime_sec:22500,tx_packets:487228,tx_errors:0,keepalive_tx:156,rx_packets:904321,rx_replay:1,rx_auth_fail:0,rx_no_session:0,rx_bad:2,tun_write_err:0,handshake_ok:1,handshake_timeout:0,updated:Date.now()/1000},udp:{in_datagrams:920030,out_datagrams:496831,in_errors:2,no_ports:1,rcvbuf_errors:0,sndbuf_errors:0,in_csum_errors:0,softnet_dropped:0},policy_ok:this.running,rule_ok:this.running,underlay_ok:this.running,last_log:"15:42 MTUN interface running · 示例"}}
 private net():NetworkPayload{return {...this.n,lan_device:"br-lan",lan_mac:"02:11:22:33:44:99",wan:{proto:"DHCP",device:"wan",up:true,ipv4:["203.0.113.18"],ipv6:[],gateway:"203.0.113.1",dns:this.n.dns_servers},wan6:{up:false,ipv6:[]},default_v4:"default via 203.0.113.1",default_v6:""}}
 async rates(since=0):Promise<RatesPayload>{const now=Math.floor(Date.now()/1000)*1000;const first=Math.max(0,Math.floor((now-900000-rateBase)/1000));const last=Math.floor((now-rateBase)/1000);const start=since>0?Math.max(first,Math.ceil((since+1-rateBase)/1000)):first;const points:RatePoint[]=[];for(let i=start;i<=last;i++)points.push(rateAt(rateBase+i*1000));return {points,now,step_ms:1000}}
 async status():Promise<StatusPayload>{const now=Date.now(),secs=Math.max(0,(now-this.last)/1000);if(this.running){this.rx+=Math.round((6+3*noise(3,now/7000))*1e6*secs/8);this.tx+=Math.round((1.2+noise(7,now/4000))*1e6*secs/8)}this.last=now;return{system:{title:this.brandName,hostname:this.n.hostname,model:"HiWiFi HC5761 · MT7620A",release:"OpenWrt · JI2",kernel:"6.6 (示例)",arch:"MIPS",uptime_sec:195480,time:new Date().toISOString(),cpu_pct:18.4,cpu_user_pct:8.2,cpu_sys_pct:7.4,cpu_softirq_pct:2.8,cpu_irq_pct:0,cpu_iowait_pct:0,cpu_cores:1,load1:.18,load5:.22,load15:.16,mem_total_kb:131072,mem_used_kb:39936,mem_avail_kb:91136,flash_total_kb:7066,flash_used_kb:5530,flash_avail_kb:1536},network:this.net(),tunnel:this.tunStatus()}}
 async clients(){return{clients:fakeClients.map(x=>({...x}))}}
 async network(){return this.net()}
 async wireless():Promise<WirelessPayload>{return{supported:true,radios:this.radios.map(r=>({...r,key:"",band:"2g",encryption:"psk2+ccmp"}))}}
 async tunnel():Promise<TunnelPayload>{return{...this.t,key:"",configured:true,running:this.running,status:this.tunStatus(),interfaces:["br-lan","eth0","eth0.2","mtun0","wlan0","wlan1"]}}
 async logs(lines:number,q:string):Promise<LogsPayload>{const filtered=fakeLogs.filter(x=>x.toLowerCase().includes(q.toLowerCase()));return{lines:filtered.slice(0,lines),total:filtered.length,shown:Math.min(lines,filtered.length)}}
 async saveNetwork(body:NetworkForm){const changed=body.lan_ip!==this.n.lan_ip;this.n={...body};return{...ok("网络设置已保存"),lan_changed:changed}}
 async saveWireless(radios:RadioForm[]){for(const r of radios){const i=this.radios.findIndex(x=>x.device===r.device);if(i>=0)this.radios[i]={...r,key:""}}return{...ok("无线设置已保存"),reloaded:true}}
 async saveTunnel(body:TunnelForm){this.t={...body,key:""};return{...ok("隧道配置已保存"),restarted:true}}
 async tunnelAction(a:TunnelAction):Promise<WriteReply>{if(a==="genkey")return{...ok("已生成示例密钥"),key:btoa(".".repeat(32))};if(a==="test")return{...ok("连接检查完成"),server_ip:"198.51.100.9",route:"via mtun0 (示例)",policy_ok:true,egress_ip:"192.0.2.8",egress_direct:false};if(a==="start"||a==="restart")this.running=true;if(a==="stop")this.running=false;return ok("服务请求已处理")}
 async systemAction(_a:SystemAction){return ok("系统请求已触发；没有操作任何真实设备")}
 async changePassword(_old:string,_new:string){return ok("表单校验成功；未保存密码")}
 async saveBrand(title:string){const t=title.trim().replace(/\s+/g," ");if([...t].length>16)throw Error("控制台名称最多 16 个字符");this.brandName=t||"JI2";return{...ok("控制台名称已保存"),title:this.brandName}}
}

