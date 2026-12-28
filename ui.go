package main

const indexHTML = `<!doctype html><html lang="fa" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>zero — پنل تونل</title>
<style>
:root{--bg:#0d0a1a;--card:#171231;--line:#2b2160;--tx:#efeaff;--mut:#a79fd0;--acc:#8b5cf6;--ok:#34d399;--bad:#f87171}
*{box-sizing:border-box}body{margin:0;font-family:Tahoma,system-ui,sans-serif;background:radial-gradient(900px 500px at 80% -10%,#2a1a5e,var(--bg));color:var(--tx)}
header{display:flex;justify-content:space-between;align-items:center;padding:16px 22px;border-bottom:1px solid var(--line)}
h1{margin:0;font-size:26px}h1 span{color:var(--acc)} .sub{color:var(--mut);font-size:12px}
main{max-width:1150px;margin:0 auto;padding:18px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:12px}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:16px;margin-bottom:14px}
.big{font-size:26px;font-weight:700}.lbl{color:var(--mut);font-size:12px}
table{width:100%;border-collapse:collapse;font-size:13px}td,th{padding:8px;border-bottom:1px solid var(--line);text-align:right}
input,select,textarea{background:#0f0b26;color:var(--tx);border:1px solid var(--line);border-radius:8px;padding:9px;width:100%;margin:4px 0}
button{background:var(--acc);color:#fff;border:0;border-radius:9px;padding:9px 16px;cursor:pointer;font-family:inherit}
button.ghost{background:transparent;border:1px solid var(--line);color:var(--tx)}button.danger{background:#7f1d2d}
.row{display:flex;gap:10px;flex-wrap:wrap}.row>*{flex:1;min-width:140px}
.badge{padding:2px 9px;border-radius:99px;font-size:11px}.run{background:#064e3b;color:var(--ok)}.stop{background:#3f3f46;color:#d4d4d8}.err{background:#7f1d2d;color:var(--bad)}
#login{max-width:380px;margin:9vh auto}pre{white-space:pre-wrap;direction:ltr;text-align:left;font-size:12px;color:var(--mut)}
.tabs{display:flex;gap:8px;margin-bottom:14px;flex-wrap:wrap}.tabs button.active{background:var(--acc)}
</style></head><body>
<div id="login" class="card"><h1>zero<span>.</span></h1><p class="sub">پنل مدیریت تونل — همه قابلیت‌ها باز، بدون لایسنس</p>
<input id="u" placeholder="نام کاربری" value="admin"><input id="p" type="password" placeholder="رمز عبور">
<button onclick="login()" style="width:100%">ورود</button><p id="le" style="color:var(--bad)"></p></div>
<div id="app" style="display:none">
<header><div><h1>zero<span>.</span></h1><div class="sub" id="host"></div></div>
<div><button class="ghost" onclick="load()">بازخوانی</button> <button class="ghost" onclick="logout()">خروج</button></div></header>
<main>
<div class="grid" id="metrics"></div>
<div class="tabs">
<button class="ghost active" onclick="tab('tunnels',this)">تونل‌ها</button>
<button class="ghost" onclick="tab('nodes',this)">نودها</button>
<button class="ghost" onclick="tab('customers',this)">مشتری‌ها</button>
<button class="ghost" onclick="tab('tools',this)">ابزارها</button>
<button class="ghost" onclick="tab('dd',this)">دانلود مستقیم</button>
<button class="ghost" onclick="tab('settings',this)">تنظیمات</button></div>

<section id="tab-tunnels"><div class="card"><h3>تونل جدید</h3>
<div class="row"><input id="tname" placeholder="نام">
<select id="tengine"><option value="tcp">TCP مستقیم</option><option value="reverse">معکوس (ایجنت سرور خارج)</option>
<option value="cluster">کلاستر / فیل‌اور</option><option value="udp">UDP</option><option value="gre">GRE + فوروارد</option>
<option value="frp">FRP</option><option value="backhaul">Backhaul</option><option value="xray">Xray VLESS Reality</option>
<option value="ssh">SSH Pool</option><option value="wireguard">WireGuard</option></select>
<input id="tport" type="number" placeholder="پورت عمومی"></div>
<div class="row"><input id="thost" placeholder="هاست مقصد / بک‌اندها با کاما">
<input id="ttport" type="number" placeholder="پورت مقصد">
<input id="tremote" placeholder="سرور ریموت (GRE/FRP/Xray/SSH)">
<select id="tmode"><option value="">حالت پیش‌فرض</option><option value="failover">failover</option>
<option value="balance">balance</option><option value="server">server</option><option value="client">client</option></select></div>
<div class="row"><input id="trate" type="number" placeholder="محدودیت سرعت KB/s (۰=آزاد)">
<input id="tmax" type="number" placeholder="حداکثر اتصال همزمان"></div>
<button onclick="addTunnel()">ساخت تونل</button></div>
<div class="card"><table><thead><tr><th>نام</th><th>موتور</th><th>پورت</th><th>مقصد</th><th>وضعیت</th><th>ترافیک</th><th></th></tr></thead>
<tbody id="tlist"></tbody></table></div></section>

<section id="tab-nodes" style="display:none"><div class="card"><h3>نود جدید</h3>
<div class="row"><input id="nname" placeholder="نام سرور"><button onclick="addNode()">افزودن نود</button></div>
<p class="sub">نود با توکنش به /api/node/heartbeat وضعیت می‌فرستد. ایجنت معکوس: zero agent --hub HOST:CONTROL --tunnel ID --token TOKEN --target 127.0.0.1:PORT</p></div>
<div class="card"><table><thead><tr><th>نام</th><th>IP</th><th>آخرین دیده‌شدن</th><th>CPU</th><th>RAM</th><th></th></tr></thead><tbody id="nlist"></tbody></table></div></section>

<section id="tab-customers" style="display:none"><div class="card"><h3>مشتری / پلن جدید</h3>
<div class="row"><input id="cname" placeholder="نام"><input id="cplan" placeholder="پلن">
<input id="cdays" type="number" placeholder="مدت (روز)"><input id="cvol" type="number" placeholder="حجم GB"></div>
<button onclick="addCustomer()">افزودن مشتری</button></div>
<div class="card"><table><thead><tr><th>نام</th><th>پلن</th><th>انقضا</th><th>حجم</th><th>فعال</th><th></th></tr></thead><tbody id="clist"></tbody></table></div></section>

<section id="tab-tools" style="display:none">
<div class="card"><h3>تست مسیر (Path Test)</h3><textarea id="pt" rows="3" placeholder="host:port هر خط یکی"></textarea>
<button onclick="pathtest()">تست</button><pre id="ptout"></pre></div>
<div class="card"><h3>تشخیص (Diagnostics)</h3><div class="row"><input id="dhost" placeholder="host"><button onclick="diag()">اجرا</button></div><pre id="dout"></pre></div>
<div class="card"><h3>بنچمارک سرعت دانلود</h3><div class="row"><input id="burl" placeholder="URL (خالی = پیش‌فرض)"><button onclick="bench()">اجرا</button></div><pre id="bout"></pre></div>
<div class="card"><h3>بکاپ رمزنگاری‌شده</h3><div class="row"><input id="bkpass" type="password" placeholder="رمز بکاپ">
<button onclick="backup()">گرفتن بکاپ</button></div><textarea id="bkdata" rows="3" placeholder="خروجی بکاپ / برای ریستور اینجا پیست کن"></textarea>
<button class="ghost" onclick="restore()">ریستور</button></div></section>

<section id="tab-dd" style="display:none"><div class="card"><h3>دانلود مستقیم</h3>
<p class="sub">آپلود کاربر از سرور ایران و تونل رد می‌شود، ولی دانلود مستقیم از سرور خارج به کاربر می‌رسد؛ ترافیک سرور ایران تقریباً فقط آپلود می‌شود و دانلود سریع‌تر است. لینک VLESS با ترنسپورت XHTTP بده (یا متن سابسکریپشن با چند لینک) تا دو لینک ساخته شود: یکی دانلود مستقیم، یکی پشتیبان (همه‌چیز از ایران).</p>
<textarea id="ddlinks" rows="4" placeholder="vless://...?type=xhttp&security=reality&..."></textarea>
<div class="row"><input id="ddiran" placeholder="آدرس سرور ایران (IP/دامنه)">
<input id="ddforeign" placeholder="آدرس سرور خارج (IP/دامنه)">
<input id="ddport" type="number" placeholder="پورت تونل (هر دو طرف یکی)"></div>
<button onclick="dd()">ساخت لینک‌ها</button>
<p class="sub" style="color:var(--bad)">⚠️ هشدار: ترافیک سرور ایران تقریباً فقط آپلود می‌شود و آپلود بالا ممکن است دیتاسنتر را به تعلیق سرور بکشاند. کاربر IP سرور خارج را می‌بیند؛ اگر آن IP فیلتر شود فقط لینک پشتیبان کار می‌کند، پس همیشه هر دو لینک را بده. پورت روی سرور خارج باید باز باشد و اینباند روی همه آدرس‌ها گوش بدهد (بدون PROXY protocol و بدون stream-one). کلاینت کاربر باید Xray جدید داشته باشد.</p>
<div id="ddout"></div></div>
<div class="card"><h3>راهنمای دستی در 3x-ui</h3>
<p class="sub">۱) روی سرور خارج یک اینباند VLESS + XHTTP بساز (Reality یا TLS)، پورت را همان پورت تونل بگذار و Listen را خالی/همه آدرس‌ها بگذار؛ PROXY protocol را روشن نکن و mode را stream-one نگذار.<br>
۲) در تنظیمات XHTTP همان اینباند، گزینه دانلود جدا (Separate Download / downloadSettings) را فعال کن و آدرس سرور خارج و همان پورت را بده.<br>
۳) در بخش Hosts برای این اینباند دو هاست تعریف کن: یکی با آدرس سرور ایران (برای آپلود/پشتیبان) و دانلود مستقیم با آدرس سرور خارج؛ یا ساده‌تر: لینک ساب را اینجا به ابزار بده تا لینک آماده ساخته شود.<br>
۴) روی سرور ایران فقط پورت تونل را به همان پورت سرور خارج فوروارد کن (تونل TCP در همین پنل).</p></div></section>

<section id="tab-settings" style="display:none"><div class="card"><h3>تنظیمات</h3>
<input id="spass" type="password" placeholder="رمز عبور جدید (خالی = بدون تغییر)">
<input id="stg" placeholder="توکن ربات تلگرام"><input id="stgchat" placeholder="چت‌آیدی تلگرام">
<input id="sweb" placeholder="Webhook URL"><input id="supd" placeholder="Update URL">
<button onclick="settings()">ذخیره</button><p class="sub" id="smsg"></p></div>
<div class="card"><h3>لاگ رویدادها</h3><pre id="audit"></pre></div></section>
</main></div>
<script>
let D=null;
const $=id=>document.getElementById(id);
const fmt=b=>b>1e9?(b/1e9).toFixed(2)+' GB':b>1e6?(b/1e6).toFixed(1)+' MB':b>1e3?(b/1e3).toFixed(1)+' KB':b+' B';
async function api(p,m,b){const r=await fetch(p,{method:m||'GET',headers:{'Content-Type':'application/json'},body:b?JSON.stringify(b):undefined});return r.json()}
async function login(){const r=await api('/api/login','POST',{User:$('u').value,Pass:$('p').value});
 if(r.ok){$('login').style.display='none';$('app').style.display='block';load()}else $('le').textContent='رمز اشتباه است'}
async function logout(){await api('/api/logout','POST',{});location.reload()}
function tab(n,btn){document.querySelectorAll('section').forEach(s=>s.style.display='none');$('tab-'+n).style.display='block';
 document.querySelectorAll('.tabs button').forEach(b=>b.classList.remove('active'));btn.classList.add('active')}
async function load(){D=await api('/api/overview');if(!D.metrics)return;
 $('login').style.display='none';$('app').style.display='block';
 const m=D.metrics;$('host').textContent=m.hostname+' · zero v'+m.version+' · پورت کنترل ایجنت: '+D.control_port;
 $('metrics').innerHTML=[['CPU',m.cpu_pct.toFixed(0)+'%'],['RAM',m.mem_pct.toFixed(0)+'% ('+m.mem_used_mb+'/'+m.mem_total_mb+' MB)'],
 ['دیسک',m.disk_pct.toFixed(0)+'% · آزاد '+m.disk_free_gb.toFixed(1)+' GB'],['Load',m.load1],
 ['تونل فعال',D.tunnels.filter(t=>t.status==='running').length+' / '+D.tunnels.length],['نود',D.nodes.length]]
 .map(x=>'<div class="card"><div class="lbl">'+x[0]+'</div><div class="big">'+x[1]+'</div></div>').join('');
 $('tlist').innerHTML=D.tunnels.map(t=>'<tr><td>'+t.name+'<div class="sub">'+t.id+(t.token?' · token: '+t.token:'')+'</div></td><td>'+t.engine+'</td><td dir="ltr">:'+t.listen_port+'</td><td dir="ltr">'+
 (t.backends?t.backends.join(', '):(t.target_host||'')+':'+(t.target_port||''))+(t.active_backend?'<div class="sub">'+t.active_backend+'</div>':'')+'</td><td><span class="badge '+
 (t.status==='running'?'run':t.status==='error'?'err':'stop')+'">'+t.status+'</span>'+(t.last_err?'<div class="sub">'+t.last_err+'</div>':'')+'</td><td>'+fmt(t.bytes_in+t.bytes_out)+' · '+t.conns+' اتصال</td>'+
 '<td><button class="ghost" onclick="toggleTunnel(\''+t.id+'\')">'+(t.enabled?'خاموش':'روشن')+'</button> <button class="danger" onclick="delTunnel(\''+t.id+'\')">حذف</button></td></tr>').join('');
 $('nlist').innerHTML=D.nodes.map(n=>'<tr><td>'+n.name+'<div class="sub">token: '+n.token+'</div></td><td>'+(n.ip||'-')+'</td><td>'+(n.last_seen||'هرگز')+'</td><td>'+(n.cpu||0).toFixed(0)+'%</td><td>'+(n.mem_pct||0).toFixed(0)+'%</td><td><button class="danger" onclick="delNode(\''+n.id+'\')">حذف</button></td></tr>').join('');
 $('clist').innerHTML=D.customers.map(c=>'<tr><td>'+c.name+'</td><td>'+(c.plan||'')+'</td><td>'+(c.expires_at||'بدون انقضا')+'</td><td>'+(c.volume_gb||'نامحدود')+'</td><td>'+(c.enabled?'بله':'نه')+'</td><td><button class="danger" onclick="delCustomer(\''+c.id+'\')">حذف</button></td></tr>').join('');
 $('audit').textContent=(D.audit||[]).map(a=>a.time+'  '+a.what).join('\n');}
async function addTunnel(){const eng=$('tengine').value;const host=$('thost').value.trim();
 const t={name:$('tname').value,engine:eng,enabled:true,listen_port:+$('tport').value,target_port:+$('ttport').value,
 remote_host:$('tremote').value.trim(),mode:$('tmode').value,rate_limit_kb:+$('trate').value,max_conns:+$('tmax').value,extra:{}};
 if(eng==='cluster')t.backends=host.split(',').map(s=>s.trim()).filter(Boolean);else t.target_host=host;
 await api('/api/tunnels','POST',t);load()}
async function toggleTunnel(id){const t=D.tunnels.find(x=>x.id===id);t.enabled=!t.enabled;await api('/api/tunnels/'+id,'PUT',t);load()}
async function delTunnel(id){if(confirm('حذف شود؟')){await api('/api/tunnels/'+id,'DELETE');load()}}
async function addNode(){await api('/api/nodes','POST',{name:$('nname').value});load()}
async function delNode(id){await api('/api/nodes/'+id,'DELETE');load()}
async function addCustomer(){const days=+$('cdays').value;await api('/api/customers','POST',{name:$('cname').value,plan:$('cplan').value,
 volume_gb:+$('cvol').value,enabled:true,expires_at:days?new Date(Date.now()+days*864e5).toISOString():''});load()}
async function delCustomer(id){await api('/api/customers/'+id,'DELETE');load()}
async function pathtest(){$('ptout').textContent='...';const r=await api('/api/tools/pathtest','POST',{Targets:$('pt').value.split('\n')});
 $('ptout').textContent=r.results.map(x=>x.target+'  '+(x.ok?x.ms.toFixed(1)+' ms':'FAIL '+x.error)).join('\n')}
async function diag(){$('dout').textContent='...';$('dout').textContent=JSON.stringify(await api('/api/tools/diagnostics','POST',{Host:$('dhost').value}),null,2)}
async function bench(){$('bout').textContent='...';$('bout').textContent=JSON.stringify(await api('/api/tools/benchmark','POST',{URL:$('burl').value,MB:10}),null,2)}
async function backup(){const r=await api('/api/backup','POST',{Action:'export',Password:$('bkpass').value});$('bkdata').value=r.backup||r.error}
async function restore(){const r=await api('/api/backup','POST',{Action:'import',Password:$('bkpass').value,Data:$('bkdata').value});alert(JSON.stringify(r));load()}
async function settings(){const r=await api('/api/settings','POST',{new_password:$('spass').value,telegram_bot_token:$('stg').value,
 telegram_chat_id:$('stgchat').value,webhook_url:$('sweb').value,update_url:$('supd').value});$('smsg').textContent=JSON.stringify(r)}
async function dd(){const r=await api('/api/tools/direct-download','POST',{links:$('ddlinks').value,iran:$('ddiran').value.trim(),foreign:$('ddforeign').value.trim(),port:+$('ddport').value});
 if(!r.ok){$('ddout').innerHTML='<p style="color:var(--bad)">'+(r.error||'خطا')+'</p>';return}
 $('ddout').innerHTML=r.results.map(x=>'<p class="sub">'+x.name+(x.warning?' — '+x.warning:'')+'</p>'+
 '<label class="lbl">دانلود مستقیم</label><textarea rows="3" readonly onclick="this.select()">'+x.direct+'</textarea>'+
 '<label class="lbl">پشتیبان (همه از ایران)</label><textarea rows="2" readonly onclick="this.select()">'+x.fallback+'</textarea>').join('')+
 ((r.errors&&r.errors.length)?'<p style="color:var(--bad)">'+r.errors.join('<br>')+'</p>':'')}
load();setInterval(()=>{if($('app').style.display!=='none')load()},15000);
</script></body></html>`
