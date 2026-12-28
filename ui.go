package main

const indexHTML = `<!doctype html><html lang="fa" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>zero — دانلود مستقیم</title>
<style>
:root{--bg:#0d0a1a;--card:#171231;--line:#2b2160;--tx:#efeaff;--mut:#a79fd0;--acc:#8b5cf6;--bad:#f87171}
*{box-sizing:border-box}body{margin:0;font-family:Tahoma,system-ui,sans-serif;background:radial-gradient(900px 500px at 80% -10%,#2a1a5e,var(--bg));color:var(--tx)}
header{display:flex;justify-content:space-between;align-items:center;padding:16px 22px;border-bottom:1px solid var(--line)}
h1{margin:0;font-size:26px}h1 span{color:var(--acc)}.sub{color:var(--mut);font-size:12px;line-height:1.9}
main{max-width:900px;margin:0 auto;padding:18px}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:16px;margin-bottom:14px}
.lbl{color:var(--mut);font-size:12px}
input,textarea{background:#0f0b26;color:var(--tx);border:1px solid var(--line);border-radius:8px;padding:9px;width:100%;margin:4px 0;font-family:inherit}
button{background:var(--acc);color:#fff;border:0;border-radius:9px;padding:9px 16px;cursor:pointer;font-family:inherit}
button.ghost{background:transparent;border:1px solid var(--line);color:var(--tx)}
.row{display:flex;gap:10px;flex-wrap:wrap}.row>*{flex:1;min-width:140px}
#login{max-width:380px;margin:9vh auto}
</style></head><body>
<div id="login" class="card"><h1>zero<span>.</span></h1><p class="sub">دانلود مستقیم — آپلود رایگان ایران</p>
<input id="u" placeholder="نام کاربری" value="admin"><input id="p" type="password" placeholder="رمز عبور">
<button onclick="login()" style="width:100%">ورود</button><p id="le" style="color:var(--bad)"></p></div>
<div id="app" style="display:none">
<header><div><h1>zero<span>.</span></h1><div class="sub">دانلود مستقیم — آپلود رایگان ایران</div></div>
<button class="ghost" onclick="logout()">خروج</button></header>
<main>
<div class="card"><h3>دانلود مستقیم</h3>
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
۴) روی سرور ایران فقط پورت تونل را به همان پورت سرور خارج فوروارد کن.</p></div>
</main></div>
<script>
const $=id=>document.getElementById(id);
async function api(p,m,b){const r=await fetch(p,{method:m||'GET',headers:{'Content-Type':'application/json'},body:b?JSON.stringify(b):undefined});return r.json()}
async function login(){const r=await api('/api/login','POST',{User:$('u').value,Pass:$('p').value});
 if(r.ok){$('login').style.display='none';$('app').style.display='block'}else $('le').textContent='رمز اشتباه است'}
async function logout(){await api('/api/logout','POST',{});location.reload()}
async function dd(){const r=await api('/api/tools/direct-download','POST',{links:$('ddlinks').value,iran:$('ddiran').value.trim(),foreign:$('ddforeign').value.trim(),port:+$('ddport').value});
 if(!r.ok){$('ddout').innerHTML='<p style="color:var(--bad)">'+(r.error||'خطا')+'</p>';return}
 $('ddout').innerHTML=r.results.map(x=>'<p class="sub">'+x.name+(x.warning?' — '+x.warning:'')+'</p>'+
 '<label class="lbl">دانلود مستقیم</label><textarea rows="3" readonly onclick="this.select()">'+x.direct+'</textarea>'+
 '<label class="lbl">پشتیبان (همه از ایران)</label><textarea rows="2" readonly onclick="this.select()">'+x.fallback+'</textarea>').join('')+
 ((r.errors&&r.errors.length)?'<p style="color:var(--bad)">'+r.errors.join('<br>')+'</p>':'')}
</script></body></html>`
