from pathlib import Path
import os
from playwright.sync_api import sync_playwright
from urllib.parse import urlparse,parse_qs
import json,mimetypes,time
base=Path(__file__).resolve().parents[1]   # webui-src
web=base.parent/'webui'                    # repo webui (production assets)
csrf='test-csrf-token';secret='FIXTURE-DEMO-DO-NOT-DISPLAY'
state={'auth':False,'expired':False,'rx':10000000,'tx':3000000,'rates':0};calls=[];bad=[];errors=[];violations=[];brand={'title':'JI2'}
net={'hostname':'router','lan_ip':'192.0.2.1','lan_netmask':'255.255.255.0','dhcp_start':100,'dhcp_limit':100,'dns_servers':['192.0.2.53'],'lan_device':'br-lan','wan':{'up':True,'ipv4':['203.0.113.15'],'gateway':'203.0.113.1','dns':['192.0.2.53'],'proto':'dhcp'},'wan6':{'up':False,'ipv6':[]}}
radio={'supported':True,'radios':[{'device':'radio0','band':'2g','enabled':True,'ssid':'Auth-test-fixture','key':secret,'channel':'6','htmode':'HT20','txpower':'auto','encryption':'psk2+ccmp'}]}
tunnel={'server':'198.51.100.44:4000','key':secret,'tun':'mtun0','addr':'10.8.0.2/30','mtu':1380,'mark':'0x66','lan':'br-lan','configured':True,'running':True}
def tun():
 return {'configured':True,'running':True,'iface_up':True,'pid':12,'server':tunnel['server'],'tun':'mtun0','addr':'10.8.0.2/30','mtu':1380,'mark':'0x66','lan':'br-lan','key_set':True,'rx_bytes':state['rx'],'tx_bytes':state['tx'],'rx_packets':100,'tx_packets':40,'rx_dropped':2,'tx_dropped':0,'rx_errors':0,'tx_errors':0,'rss_kb':2100,'proc_cpu_pct':1.4,'policy_ok':True,'rule_ok':True,'underlay_ok':True,'proc':{'present':False},'udp':{'in_datagrams':500,'out_datagrams':400,'softnet_dropped':2}}
policy="default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
def handler(route):
 req=route.request; u=urlparse(req.url)
 if u.hostname!='router.invalid':
  bad.append('Unexpected external request '+req.url);route.abort();return
 if not u.path.startswith('/api/'):
  f=web/('index.html' if u.path=='/' else u.path.strip('/'))
  if f.parent!=web or not f.exists():bad.append("unexpected asset "+u.path);route.fulfill(status=404,body='not found');return
  route.fulfill(status=200,headers={'Content-Type':mimetypes.guess_type(f.name)[0] or 'text/plain','Content-Security-Policy':policy},body=f.read_bytes());return
 body=req.post_data_json if req.method=='POST' else None
 calls.append((req.method,u.path,body,req.headers.get('x-csrf-token')))
 def send(x,status=200,h=None):route.fulfill(status=status,content_type='application/json',headers=h or {},body=json.dumps(x))
 if u.path=='/api/brand':send({'title':brand['title']});return
 if u.path=='/api/auth':send({'authed':state['auth'],'csrf':csrf} if state['auth'] else {'authed':False});return
 if u.path=='/api/login':
  assert req.method=='POST'
  if body!={'password':'preview-test-only'}:send({'error':'密码错误'},401);return
  state['auth']=True;send({'ok':True,'csrf':csrf},h={'Set-Cookie':'mtunweb=fake; Path=/; HttpOnly; SameSite=Strict'});return
 if not state['auth'] or state['expired']:send({'error':'未登录或会话已过期'},401);return
 if req.method=='POST':
  if req.headers.get('x-csrf-token')!=csrf:bad.append('missing CSRF '+u.path);send({'error':'CSRF'},403);return
  if not req.headers.get('content-type','').startswith('application/json'):bad.append('bad content type');send({'error':'content type'},400);return
  if u.path=='/api/network':net.update(body);send({'ok':True,'lan_changed':False,'message':'配置已保存'});return
  if u.path=='/api/wireless':
   assert body['radios'][0]['device']=='radio0' and body['radios'][0]['key']==''
   radio['radios'][0].update(body['radios'][0]);radio['radios'][0]['key']=secret;send({'ok':True,'reloaded':True,'message':'配置已保存'});return
  if u.path=='/api/tunnel':
   assert body['server']=='[2001:db8::44]:4000' and body['tun']=='mtun0' and body['addr']=='10.8.0.2/30' and body['mtu']==1400 and body['mark']=='0x66' and body['lan']=='br-lan' and body['key']==''
   tunnel.update(body);tunnel['key']=secret;send({'ok':True,'restarted':False,'message':'配置已保存但未启动'});return
  if u.path=='/api/tunnel/action':
   if body['action']=='test':send({'server_ip':'198.51.100.44','route':'via br-lan','egress_ip':'192.0.2.55','egress_direct':True,'policy_ok':False});return
   send({'ok':True,'message':'操作已触发'});return
  if u.path=='/api/system/brand':
   assert body['title']=='Home Gateway' and len(body['title'])<=16
   brand['title']=body['title'];send({'ok':True,'title':brand['title'],'message':'控制台名称已保存'});return
  if u.path=='/api/system/password':send({'ok':True,'message':'密码已更新'});return
  if u.path=='/api/system/action':send({'ok':True,'message':'操作已触发'});return
  if u.path=='/api/logout':state['auth']=False;send({'ok':True});return
 if u.path=='/api/rates':
  state['rates']+=1;now=int(time.time()*1000)
  pts=[] if state['rates']==1 else [{'at':now-1000,'up':2.0,'down':8.0}]
  send({'points':pts,'now':now,'step_ms':1000});return
 if u.path=='/api/status':
  state['rx']+=2500000;state['tx']+=500000
  send({'system':{'title':brand['title'],'hostname':'router','model':'TUN test fixture','arch':'mips','release':'JI2','cpu_pct':8.1,'mem_used_kb':24576,'mem_total_kb':131072,'uptime_sec':1234,'flash_total_kb':7000,'flash_used_kb':4000,'cpu_cores':1},'network':net,'tunnel':tun()});return
 if u.path=='/api/clients':send({'clients':[{'hostname':'fixture-device','ip':'192.0.2.2','mac':'02:00:00:00:00:01','online':True,'iface':'br-lan','expires':int(time.time())+200}]});return
 if u.path=='/api/network':send(net);return
 if u.path=='/api/wireless':send(radio);return
 if u.path=='/api/tunnel':send({**tunnel,'interfaces':['br-lan','eth0','eth0.2','mtun0','wlan0'],'status':tun()});return
 if u.path=='/api/logs':send({'lines':['12-29 12:00:00 daemon.info mtun: mocked log'],'shown':1,'total':1});return
 bad.append('Unexpected API '+u.path);send({'error':'unknown'},404)
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=os.getenv('CHROMIUM_EXECUTABLE'),headless=True,args=['--no-sandbox','--disable-dev-shm-usage','--disable-background-networking'])
 ctx=b.new_context(viewport={'width':1440,'height':990},locale='zh-CN');ctx.route('**/*',handler)
 page=ctx.new_page();page.on('pageerror',lambda e:errors.append(str(e)));page.on('console',lambda x:violations.append(x.text) if 'Content Security Policy' in x.text else None)
 page.goto('http://router.invalid/');page.get_by_text('root 管理密码').wait_for()
 assert page.locator('.ji2-login-brand').inner_text()=='JI2' and page.locator('.ji2-login-mark').inner_text()=='J' and page.title()=='JI2 · 网关管理'
 assert page.locator('link[rel="icon"]').get_attribute('href').startswith('data:image/svg+xml,')
 page.get_by_label('root 管理密码').fill('wrong-password');page.get_by_role('button',name='显示密码').click();assert page.get_by_label('root 管理密码').get_attribute('type')=='text'
 page.get_by_role('button',name='隐藏密码').click();assert page.get_by_label('root 管理密码').get_attribute('type')=='password'
 page.get_by_role('button',name='登录',exact=True).click();page.get_by_text('密码错误',exact=True).wait_for();page.wait_for_timeout(200)
 assert page.get_by_text('密码错误',exact=True).evaluate("e=>getComputedStyle(e.closest('.ji2-login-error')).backgroundColor")!='rgba(0, 0, 0, 0)'
 page.get_by_label('root 管理密码').fill('preview-test-only');assert page.get_by_text('密码错误',exact=True).count()==0
 page.get_by_role('button',name='登录',exact=True).click()
 page.get_by_text('TUN test fixture',exact=True).wait_for();page.get_by_text('MTUN 实时吞吐',exact=True).wait_for();assert page.get_by_text('暂无采样',exact=True).is_visible();page.wait_for_timeout(5500)
 assert '暂无采样' not in page.locator('.u5-main-scroll').inner_text()
 assert not page.get_by_text('合成示例',exact=False).is_visible()
 page.get_by_role('button',name='网络与无线',exact=True).click();page.get_by_text('局域网 IPv4 地址与网关主机名').wait_for();page.get_by_label('起始偏移').fill('101');page.get_by_role('button',name='保存设置').click();page.get_by_role('button',name='确认',exact=True).click();page.get_by_text('配置已保存',exact=True).wait_for()
 page.get_by_role('tab',name='无线配置').click();page.get_by_text('无线加密固定 WPA2-PSK / CCMP；留空密码表示保留现有密钥').wait_for()
 assert page.get_by_label('新无线密码').input_value()=='' and secret not in page.content()
 page.get_by_role('button',name='保存设置').click();page.get_by_role('button',name='确认',exact=True).click();page.get_by_text('配置已保存',exact=True).wait_for()
 page.get_by_role('button',name='MTUN 隧道',exact=True).click();page.get_by_label('LAN 接口名').wait_for();assert 'br-lan' in page.get_by_label('LAN 接口名').inner_text() and page.get_by_label('新共享密钥').input_value()=='' and page.get_by_label('MTU',exact=True).evaluate('e=>e.tagName')=='BUTTON'
 page.get_by_label('服务器地址').fill('2001:db8::44:4000');page.get_by_label('MTU',exact=True).click();page.get_by_role('option',name='1400（上限）').click()
 page.get_by_role('button',name='保存配置').click();page.get_by_role('button',name='确认',exact=True).click();page.get_by_text('配置已保存，但 MTUN 未确认重启；请核实服务状态。',exact=True).wait_for()
 page.get_by_role('button',name='检查连接').click();page.get_by_role('button',name='确认',exact=True).click();page.get_by_text('警告：出口为直连，未通过隧道。',exact=True).wait_for()
 assert secret not in page.content()
 page.get_by_role('button',name='网关设置',exact=True).click();page.get_by_text('当前 root 用户；不会持久保存输入内容').wait_for()
 assert page.locator('.u5-topbar').inner_text().split('\n')[0]=='JI2'
 assert page.get_by_label('控制台名称').input_value()=='JI2'
 page.get_by_label('控制台名称').fill('  Home   Gateway ');page.get_by_role('button',name='保存名称').click();page.get_by_text('控制台名称已保存',exact=True).wait_for()
 assert page.locator('.u5-topbar').inner_text().split('\n')[0]=='Home Gateway'
 assert ('POST','/api/system/brand') in [(a,b) for a,b,_,_ in calls]
 # Session expiration on the next guarded lookup.
 state['expired']=True;page.get_by_role('button',name='网络终端',exact=True).click();page.get_by_text('登录已过期，请重新登录。',exact=True).wait_for()
 assert page.locator('.ji2-login-brand').inner_text()=='Home Gateway' and page.locator('.ji2-login-mark').inner_text()=='H' and page.title()=='Home Gateway · 网关管理'
 assert page.locator('link[rel="icon"]').get_attribute('href').startswith('data:image/svg+xml,')
 print('production calls',[(a,b) for a,b,_,_ in calls],flush=True)
 assert ('GET','/api/rates') in [(a,b) for a,b,_,_ in calls]
 print('production errors',errors,'bad',bad,'CSP',violations,flush=True)
 assert not errors and not bad and not violations
 assert all(x[3]==csrf for x in calls if x[0]=='POST' and x[1]!='/api/login')
 assert all(x[1].startswith('/api/') for x in calls)
 b.close()
 print("PASS production adapter login, CSRF, same-origin, actual two-sample TUN delta, write payloads, blank retained secrets, partial failures, direct egress warning, expired sessions under real JI2 CSP",flush=True)

