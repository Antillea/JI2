/** Same-origin JI2 API at 1f3f90e; no auth data persists outside this instance. */
import type {Api,Client,StatusPayload,NetworkPayload,NetworkForm,WirelessPayload,RadioForm,TunnelPayload,TunnelForm,LogsPayload,WriteReply,TunnelAction,SystemAction,RatesPayload} from "./wire";
export class ApiError extends Error{constructor(message:string,readonly status:number){super(message);this.name="ApiError"}}
export class JI2Api implements Api{
 #csrf="";
 private async request<T>(path:string,{body,signal,auth=true,timeout=15000}:{body?:unknown;signal?:AbortSignal;auth?:boolean;timeout?:number}={}):Promise<T>{
  if(!/^\/api\/[A-Za-z0-9\/_-]+(?:\?.*)?$/.test(path))throw new ApiError("不允许的本地 API 路径",0);
  const target=new URL(path,location.origin);
  if(!["http:","https:"].includes(target.protocol)||target.origin!==location.origin)throw new ApiError("必须通过路由器本地管理地址访问",0);
  const post=body!==undefined,headers:Record<string,string>={Accept:"application/json"};
  if(post){headers["Content-Type"]="application/json";if(auth){if(!this.#csrf)throw new ApiError("管理会话已失效",401);headers["X-CSRF-Token"]=this.#csrf}}
  const ctl=new AbortController();if(signal?.aborted)ctl.abort();const cancel=()=>ctl.abort();signal?.addEventListener("abort",cancel,{once:true});
  const timer=setTimeout(()=>ctl.abort(),timeout);
  try{
   const resp=await fetch(target.pathname+target.search,{method:post?"POST":"GET",credentials:"same-origin",cache:"no-store",redirect:"error",headers,body:post?JSON.stringify(body):undefined,signal:ctl.signal});
   let payload:unknown;try{payload=await resp.json()}catch{throw new ApiError("设备响应格式无效",resp.status)}
   if(!resp.ok){if(resp.status===401)this.#csrf="";const error=payload&&typeof payload==="object"&&"error" in payload?String(payload.error):"设备返回 HTTP "+resp.status;throw new ApiError(error,resp.status)}
   if(!payload||typeof payload!=="object")throw new ApiError("设备响应格式无效",resp.status);
   return payload as T;
  }catch(e){if(ctl.signal.aborted&&!signal?.aborted)throw new ApiError("请求超时，设备可能仍在处理",0);throw e}
  finally{clearTimeout(timer);signal?.removeEventListener("abort",cancel)}
 }
 async auth(signal?:AbortSignal){const r=await this.request<{authed:boolean;csrf?:string}>("/api/auth",{signal,auth:false});this.#csrf=r.authed&&typeof r.csrf==="string"?r.csrf:"";if(r.authed&&!this.#csrf)throw new ApiError("设备未返回会话验证凭据",401);return {authed:!!r.authed}}
 async login(password:string){const r=await this.request<{ok?:boolean;csrf?:string}>("/api/login",{body:{password},auth:false});if(!r.ok||typeof r.csrf!=="string"||!r.csrf)throw new ApiError("登录未确认",401);this.#csrf=r.csrf;return {ok:true}}
 async logout(){const r=await this.request<WriteReply>("/api/logout",{body:{}});if(r.ok!==false)this.#csrf="";return r}
 brand(signal?:AbortSignal){return this.request<{title?:string}>("/api/brand",{signal,auth:false})}
 status(signal?:AbortSignal){return this.request<StatusPayload>("/api/status",{signal})}
 rates(since:number,signal?:AbortSignal){const q=Number.isFinite(since)&&since>0?"?since="+Math.floor(since):"";return this.request<RatesPayload>("/api/rates"+q,{signal})}
 clients(signal?:AbortSignal){return this.request<{clients?:Client[]}>("/api/clients",{signal})}
 network(signal?:AbortSignal){return this.request<NetworkPayload>("/api/network",{signal})}
 async wireless(signal?:AbortSignal){const r=await this.request<WirelessPayload>("/api/wireless",{signal});return {...r,radios:r.radios?.map(({key:_key,...item})=>item)}}
 async tunnel(signal?:AbortSignal){const r=await this.request<TunnelPayload>("/api/tunnel",{signal});const {key:_key,...rest}=r;return rest}
 logs(lines:number,q:string,signal?:AbortSignal){const count=Math.max(20,Math.min(500,Math.floor(lines)||200));let search=q;while(new TextEncoder().encode(search).length>64)search=search.slice(0,-1);return this.request<LogsPayload>("/api/logs?"+new URLSearchParams({lines:String(count),q:search}),{signal})}
 saveNetwork(body:NetworkForm){return this.request<WriteReply>("/api/network",{body,timeout:40000})}
 saveWireless(radios:RadioForm[]){return this.request<WriteReply>("/api/wireless",{body:{radios},timeout:40000})}
 saveTunnel(body:TunnelForm){return this.request<WriteReply>("/api/tunnel",{body,timeout:40000})}
 tunnelAction(action:TunnelAction){return this.request<WriteReply>("/api/tunnel/action",{body:{action},timeout:action==="test"?35000:30000})}
 systemAction(action:SystemAction){return this.request<WriteReply>("/api/system/action",{body:{action},timeout:40000})}
 changePassword(old:string,password:string){return this.request<WriteReply>("/api/system/password",{body:{old,new:password},timeout:30000})}
 saveBrand(title:string){return this.request<WriteReply>("/api/system/brand",{body:{title},timeout:30000})}
}

