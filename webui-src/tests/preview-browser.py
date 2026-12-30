from pathlib import Path
import os
from playwright.sync_api import sync_playwright
base=Path(__file__).resolve().parents[1]   # webui-src
base=base/'dist-demo'                        # offline preview + screenshots (git-ignored)
base.mkdir(exist_ok=True)
uri=(base/'JI2-精简正式版-离线UI预览.html').as_uri()
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=os.getenv('CHROMIUM_EXECUTABLE'),headless=True,args=['--no-sandbox','--disable-dev-shm-usage','--disable-background-networking','--hide-scrollbars'])
 print("Browser",b.version,flush=True)
 ctx=b.new_context(viewport={'width':1440,'height':990},locale='zh-CN',device_scale_factor=1)
 errors=[];external=[];violations=[]
 def audit(pg):
  pg.on('pageerror',lambda e:errors.append(str(e)))
  pg.on('console',lambda x:violations.append(x.text) if "Content Security Policy" in x.text else None)
  pg.on('request',lambda r:external.append(r.url) if r.url.startswith(('http:','https:','ws:','wss:')) else None)
 def shot(pg,name):
  pg.mouse.move(720,20);pg.wait_for_timeout(250);pg.screenshot(path=str(base/name))
 ctx.route('http://**/*',lambda r:r.abort());ctx.route('https://**/*',lambda r:r.abort())
 d=ctx.new_page();audit(d);d.goto(uri);d.locator('.u5-topbar').wait_for(timeout=12000);d.get_by_text('MTUN 实时吞吐',exact=True).wait_for();d.get_by_text('HiWiFi HC5761 · MT7620A',exact=True).wait_for()
 assert d.locator(".u5-topbar").bounding_box()["height"]==44
 assert d.locator(".u5-rail").bounding_box()["width"]==50
 assert d.locator(".u5-sticky-rail").bounding_box()["width"]==328
 print("Original shell geometry 44/50/328",flush=True)
 shot(d,"JI2-正式精简版-浅色总览.png")
 d.get_by_role('button',name='切换明暗主题').click();shot(d,"JI2-正式精简版-深色总览.png");assert d.locator('html').get_attribute('class')=='dark';d.get_by_role('button',name='切换明暗主题').click()
 d.get_by_role('button',name='网络终端',exact=True).click();d.get_by_text('DHCP / ARP 记录；近期活动不代表即时探活，图标按设备名称推断。').wait_for();shot(d,"JI2-正式精简版-网络终端.png")
 d.get_by_role('tab',name='未活动 2').click();d.get_by_placeholder('搜索设备、IP 或 MAC').fill('旧');assert d.locator('tbody tr').count()==1;d.get_by_role('button',name='查看 旧笔记本').click();d.get_by_role('dialog',name='终端详情').wait_for()
 # the Escape handler is attached in an effect after paint, so give it a frame and
 # then require the dialog to really close (stronger than the original bare press)
 d.wait_for_timeout(250);d.keyboard.press('Escape');d.get_by_role('dialog',name='终端详情').wait_for(state='detached')
 d.get_by_role('button',name='网络与无线',exact=True).click();d.get_by_text('局域网 IPv4 地址与网关主机名').wait_for();shot(d,"JI2-正式精简版-网络配置.png")
 d.get_by_role('tab',name='无线配置').click();d.get_by_text('无线加密固定 WPA2-PSK / CCMP；留空密码表示保留现有密钥').wait_for();shot(d,"JI2-正式精简版-无线配置.png")
 d.get_by_role('button',name='MTUN 隧道',exact=True).click();d.get_by_text('接口、地址、MTU、标记与 LAN 接口由设备自动识别或下拉选择，避免手填出错；服务器地址与密钥按服务端提供填写').wait_for();shot(d,"JI2-正式精简版-隧道配置.png")
 d.get_by_text('认证失败',exact=True).wait_for();d.get_by_text('认证失败',exact=True).scroll_into_view_if_needed();d.wait_for_timeout(250);d.screenshot(path=str(base/"JI2-正式精简版-隧道诊断.png"))
 d.get_by_role('button',name='检查连接').click();d.get_by_role('button',name='确认（模拟）').click();d.get_by_text('192.0.2.8',exact=True).wait_for()
 d.get_by_role('button',name='停止服务').click();d.get_by_role('button',name='确认（模拟）').click();d.get_by_role('button',name='启动服务').wait_for()
 d.get_by_role('button',name='系统日志',exact=True).click();d.get_by_text('本地 logread · 搜索在现有接口执行').wait_for();d.locator('.ji2-log-row').first.wait_for();shot(d,"JI2-正式精简版-系统日志.png")
 d.get_by_placeholder('搜索日志').fill('dnsmasq');d.wait_for_timeout(400);assert d.locator('.ji2-log-row').count()==3
 d.get_by_role('button',name='网关设置',exact=True).click();d.get_by_text('当前 root 用户；不会持久保存输入内容').wait_for();shot(d,"JI2-正式精简版-系统设置.png")
 d.get_by_label('控制台名称').fill('客厅网关');d.get_by_role('button',name='保存名称').click();d.get_by_text('模拟：控制台名称已保存',exact=True).wait_for();assert d.locator('.u5-topbar').inner_text().split('\n')[0]=='客厅网关'
 d.get_by_role('button',name='退出',exact=True).click();d.get_by_role('button',name='确认（模拟）').click();d.get_by_text('root 管理密码').wait_for()
 assert d.locator('.ji2-login-brand').inner_text()=='客厅网关' and d.locator('.ji2-login-mark').inner_text()=='客' and d.title()=='客厅网关 · 离线预览'
 assert d.locator('link[rel="icon"]').get_attribute('href').startswith('data:image/svg+xml,')
 shot(d,"JI2-正式精简版-登录页.png")
 d.get_by_label('root 管理密码').fill('offline');assert d.get_by_role('button',name='登录',exact=True).is_enabled();d.get_by_role('button',name='显示密码').click();assert d.get_by_label('root 管理密码').get_attribute('type')=='text'
 m=b.new_context(viewport={'width':412,'height':892},device_scale_factor=1,is_mobile=True,has_touch=True,locale='zh-CN')
 m.route('http://**/*',lambda r:r.abort());m.route('https://**/*',lambda r:r.abort());pg=m.new_page();audit(pg);pg.goto(uri);pg.get_by_text('MTUN 实时吞吐',exact=True).wait_for();pg.locator('.u5-m-dock-pill').wait_for();pg.wait_for_timeout(250);pg.screenshot(path=str(base/"JI2-正式精简版-移动总览.png"));assert pg.evaluate('document.documentElement.scrollWidth===innerWidth')
 pg.get_by_role('tab',name='网络终端').click();pg.get_by_placeholder('搜索设备、IP 或 MAC').wait_for();assert pg.evaluate('document.documentElement.scrollWidth===innerWidth')
 pg.get_by_role('tab',name='MTUN 隧道').click();pg.get_by_text('MTUN 隧道',exact=True).first.wait_for();assert pg.evaluate('document.documentElement.scrollWidth===innerWidth')
 print("Preview browser checks",errors,external,violations,flush=True)
 assert not errors and not external and not violations
 # Verify narrower mobile navigation, not only 412px.
 n=b.new_context(viewport={'width':320,'height':700},is_mobile=True,has_touch=True,locale='zh-CN');np=n.new_page();audit(np);np.goto(uri);np.get_by_text('MTUN 实时吞吐',exact=True).wait_for();assert np.evaluate('document.documentElement.scrollWidth===innerWidth');np.get_by_role('tab',name='网关设备').count();print("Narrow overview no horizontal overflow",flush=True)
 b.close()
 print("PASS six-page preview, real Chromium desktop light/dark/mobile/narrow, activities & confirmations, zero network",flush=True)

