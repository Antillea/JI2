/** JI2 public wire types used by the view. Adapter and mock live outside the component tree. */
export type SystemStatus={title?:string;hostname?:string;model?:string;release?:string;kernel?:string;arch?:string;uptime_sec?:number;time?:string;cpu_pct?:number;cpu_user_pct?:number;cpu_sys_pct?:number;cpu_softirq_pct?:number;cpu_irq_pct?:number;cpu_iowait_pct?:number;cpu_cores?:number;load1?:number;load5?:number;load15?:number;mem_total_kb?:number;mem_used_kb?:number;mem_avail_kb?:number;flash_total_kb?:number;flash_used_kb?:number;flash_avail_kb?:number};
export type Wan={proto?:string;device?:string;up?:boolean;ipv4?:string[];ipv6?:string[];gateway?:string;gateway6?:string;dns?:string[]};
export type NetworkStatus={lan_ip?:string;lan_netmask?:string;lan_device?:string;lan_mac?:string;wan?:Wan;wan6?:Wan;default_v4?:string;default_v6?:string};
export type Proc={present?:boolean;role?:string;pid?:number;uptime_sec?:number;tx_packets?:number;tx_errors?:number;keepalive_tx?:number;rx_packets?:number;rx_replay?:number;rx_auth_fail?:number;rx_no_session?:number;rx_bad?:number;tun_write_err?:number;handshake_ok?:number;handshake_timeout?:number;updated?:number|string};
export type UDP={in_datagrams?:number;out_datagrams?:number;in_errors?:number;no_ports?:number;rcvbuf_errors?:number;sndbuf_errors?:number;in_csum_errors?:number;softnet_dropped?:number};
export type TunnelStatus={configured?:boolean;running?:boolean;pid?:number;rss_kb?:number;server?:string;tun?:string;addr?:string;mtu?:number|string;mark?:string;lan?:string;key_set?:boolean;iface_up?:boolean;rx_bytes?:number;tx_bytes?:number;rx_packets?:number;tx_packets?:number;rx_dropped?:number;tx_dropped?:number;rx_errors?:number;tx_errors?:number;proc_cpu_pct?:number;proc?:Proc;udp?:UDP;policy_ok?:boolean;rule_ok?:boolean;underlay_ok?:boolean;last_log?:string};
export type StatusPayload={system?:SystemStatus;network?:NetworkStatus;tunnel?:TunnelStatus};
export type NetworkForm={hostname:string;lan_ip:string;lan_netmask:string;dhcp_start:number;dhcp_limit:number;dns_servers:string[]};
export type NetworkPayload=NetworkStatus&Partial<NetworkForm>;
export type RadioForm={device:string;enabled:boolean;ssid:string;key:string;channel:string;htmode:string;txpower:string};
export type Radio=Partial<RadioForm>&{device:string;band?:string;encryption?:string};
export type WirelessPayload={supported?:boolean;radios?:Radio[]};
export type TunnelForm={server:string;key:string;tun:string;addr:string;mtu:number;mark:string;lan:string};
export type TunnelPayload=Partial<TunnelForm>&{configured?:boolean;running?:boolean;status?:TunnelStatus;interfaces?:string[]};
export type Client={hostname?:string;ip?:string;mac?:string;online?:boolean;expires?:number;iface?:string};
export type LogsPayload={lines?:string[];total?:number;shown?:number};
export type WriteReply={ok?:boolean;message?:string;title?:string;output?:string;lan_changed?:boolean;restarted?:boolean;reloaded?:boolean;key?:string;error?:string;server_ip?:string;route?:string;policy_ok?:boolean;egress_ip?:string;egress_direct?:boolean};
export type TunnelAction="genkey"|"test"|"start"|"restart"|"stop"|"netup";
export type SystemAction="reboot"|"restart_wan"|"reload_firewall"|"restart_dnsmasq"|"reload_network"|"restart_mtun";
export type RatePoint={at:number;up:number;down:number};
export type RatesPayload={points?:RatePoint[];now?:number;step_ms?:number};
export interface Api {
 auth(signal?:AbortSignal):Promise<{authed:boolean;csrf?:string}>;
 login(password:string):Promise<{ok?:boolean;csrf?:string}>;
 logout():Promise<WriteReply|void>;
 brand(signal?:AbortSignal):Promise<{title?:string}>;
 status(signal?:AbortSignal):Promise<StatusPayload>;
 rates(since:number,signal?:AbortSignal):Promise<RatesPayload>;
 clients(signal?:AbortSignal):Promise<{clients?:Client[]}>;
 network(signal?:AbortSignal):Promise<NetworkPayload>;
 wireless(signal?:AbortSignal):Promise<WirelessPayload>;
 tunnel(signal?:AbortSignal):Promise<TunnelPayload>;
 logs(lines:number,q:string,signal?:AbortSignal):Promise<LogsPayload>;
 saveNetwork(payload:NetworkForm):Promise<WriteReply>;
 saveWireless(payload:RadioForm[]):Promise<WriteReply>;
 saveTunnel(payload:TunnelForm):Promise<WriteReply>;
 tunnelAction(action:TunnelAction):Promise<WriteReply>;
 systemAction(action:SystemAction):Promise<WriteReply>;
 changePassword(old:string,password:string):Promise<WriteReply>;
 saveBrand(title:string):Promise<WriteReply>;
}

