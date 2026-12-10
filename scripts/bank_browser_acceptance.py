"""Loopback-only acceptance on a fresh DB. Native web auth, department and reader APIs; ONLY published/draft text+chunks are seeded."""
from http.client import HTTPConnection
import argparse, contextlib, datetime, hashlib, json, mimetypes, os, pathlib, secrets
import socket, sqlite3, subprocess, sys, tempfile, threading, time, traceback, urllib.parse, urllib.request, uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from playwright.sync_api import sync_playwright, expect

P=argparse.ArgumentParser()
for name in ('go','spa','browser','out'): P.add_argument('--'+name,required=True,type=pathlib.Path)
P.add_argument('--connectors', action='store_true', help='also run the B-series scoped MCP contract using a synthetic, explicitly marked library policy')
a=P.parse_args();a.out.mkdir(parents=True,exist_ok=True)
def free():
 with socket.socket() as s: s.bind(('127.0.0.1',0));return s.getsockname()[1]
def digest(path):
 with path.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
repo=pathlib.Path(__file__).resolve().parents[1]; back=free(); checks=[]; shots=[];calls=[]; faults=[]
def test(tag,flag=True):
 if not flag:raise AssertionError(tag)
 checks.append(tag)
def shot(page,tag):
 f=a.out/(tag+'.png');page.screenshot(path=str(f),animations='disabled');shots.append(f.name)
def register(p,name,pwd,dept=None):
 p.locator('#reg-name').fill(name)
 if dept:p.locator('#reg-department').select_option(label=dept)
 p.locator('#reg-email').fill(name+'@example.invalid');p.locator('#reg-password').fill(pwd);p.locator('#reg-confirm').fill(pwd)
 p.locator('form button.primary').click();p.wait_for_url('**/login')
def login(p,name,pwd):
 p.locator('#login-email').fill(name+'@example.invalid');p.locator('#login-password').fill(pwd);p.locator('form button.primary').click();p.wait_for_url('**/platform/**')
def confirm(p):
 btn=p.locator('.t-popconfirm__buttons button:visible,.t-popconfirm button:visible').last;btn.click()
class Proxy(BaseHTTPRequestHandler):
 def log_message(self,*args):pass
 def dispatch(self):
  url=urllib.parse.urlsplit(self.path)
  if url.path.startswith(('/api/','/mcp/','/bank-mcp/')):
   c=HTTPConnection('127.0.0.1',back,timeout=30);n=int(self.headers.get('content-length','0'))
   headers={k:v for k,v in self.headers.items() if k.lower() not in ['host','connection','accept-encoding']};headers['Host']='127.0.0.1:'+str(back)
   try:
    c.request(self.command,self.path,self.rfile.read(n) if n else None,headers);r=c.getresponse();b=r.read()
    calls.append([self.command,url.path,r.status]);self.send_response(r.status);self.send_header('Content-Type',r.headers.get('Content-Type','application/json'));self.send_header('Cache-Control','no-store');self.end_headers();self.wfile.write(b)
   except ConnectionRefusedError:self.send_error(503)
   finally:c.close()
   return
  file=(a.spa/url.path.lstrip('/')).resolve()
  if not file.is_relative_to(a.spa.resolve()):self.send_error(404);return
  if not file.is_file():file=a.spa/'index.html'
  self.send_response(200);self.send_header('Content-Type',mimetypes.guess_type(file.name)[0] or 'text/html');self.end_headers();self.wfile.write(file.read_bytes())
 do_GET=do_POST=do_PUT=do_DELETE=do_PATCH=dispatch
def seed(db,kb):
 # Generated fixture data only, never alter a deployed/user database.
 assert db.name=='synthetic-bank.sqlite' and 'kxz-browser-' in str(db.parent)
 con=sqlite3.connect(db,timeout=10);tenant=con.execute('select tenant_id from knowledge_bases where id=?',(kb,)).fetchone()[0]
 ids=[]
 for title,body,public in [('演练制度（现行）','发布演练：营业交接须双人复核。',True),('演练草稿（不应可见）','未发布原稿，禁止外传。',False)]:
  record,doc,chunk=map(str,(uuid.uuid4(),uuid.uuid4(),uuid.uuid4()));ids.append(doc)
  con.execute('insert into bank_publication_records(tenant_id,kb_id,record_id,author_id,latest_version,active_version) values(?,?,?, ?,1,?)',(tenant,kb,record,'synthetic-author',int(public)))
  con.execute("insert into bank_publication_versions(tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision) values(?,?,?,1,?,'synthetic-author','synthetic-reviewer',?,?,?,1)",(tenant,kb,record,doc,title,'仅用于测试的未发布来源原件','published' if public else 'submitted'))
  con.execute("insert into knowledges(id,tenant_id,knowledge_base_id,title,parse_status,enable_status,type,source,channel) values(?,?,?,?,'completed','enabled','manual','manual','bank_publication')",(doc,tenant,kb,title))
  con.execute("insert into chunks(id,knowledge_id,tenant_id,knowledge_base_id,content,chunk_index,content_revision,is_enabled,index_status,chunk_type,start_at,end_at) values(?,?,?,?,?,0,1,1,'ready','text',0,?)",(chunk,doc,tenant,kb,body,len(body)))
 con.commit();con.close();return ids
def as_user(p,path):
 # Use the actual logged-in employee; never persist or print any HTTP tokens.
 return p.evaluate("""async path=>{let r=await fetch(path,{headers:{Authorization:'Bearer '+localStorage.getItem('weknora_token')}});return {status:r.status,data:await r.text()}}""",path)
state={}
with tempfile.TemporaryDirectory(prefix='kxz-browser-') as tmp, sync_playwright() as pw:
 tmp=pathlib.Path(tmp);db=tmp/'synthetic-bank.sqlite';log=open(tmp/'backend.log','w')
 env={**os.environ,'HOME':str(tmp),'WEKNORA_DEPLOYMENT_PROFILE':'knowledge','WEKNORA_BANK_ENABLED':'true','GIN_MODE':'release','KXZ_ALLOW_FIRST_ADMIN':'true','DB_DRIVER':'sqlite','DB_PATH':str(db),'RETRIEVE_DRIVER':'sqlite','STORAGE_TYPE':'local','LOCAL_STORAGE_BASE_DIR':str(tmp/'files'),'STREAM_MANAGER_TYPE':'memory','WEKNORA_SANDBOX_MODE':'disabled','SERVER_HOST':'127.0.0.1','SERVER_PORT':str(back),'JWT_SECRET':secrets.token_hex(32),'SYSTEM_AES_KEY':secrets.token_hex(16),'LOG_LEVEL':'warn','LANGFUSE_ENABLED':'false'}
 prog=subprocess.Popen([str(a.go.resolve())],cwd=repo,env=env,stdout=log,stderr=log)
 http=ThreadingHTTPServer(('127.0.0.1',0),Proxy);threading.Thread(target=http.serve_forever,daemon=True).start();origin='http://127.0.0.1:'+str(http.server_port)
 browser=pw.chromium.launch(executable_path=str(a.browser.resolve()),args=['--no-sandbox','--disable-dev-shm-usage','--no-proxy-server','--disable-background-networking'])
 def context():
  ctx=browser.new_context(viewport={'width':1440,'height':920},locale='zh-CN',service_workers='block')
  ctx.route('**/*',lambda r:r.continue_() if r.request.url.startswith((origin+'/','data:','blob:')) else r.abort())
  p=ctx.new_page();p.set_default_timeout(8500);p.on('pageerror',lambda e:faults.append(str(e)[:160]));return p
 try:
  for i in range(250):
   if prog.poll() is not None:raise RuntimeError('native server ended before startup')
   try:
    with urllib.request.urlopen(origin+'/api/v1/auth/config',timeout=1) as r:stage=json.load(r)['bank_registration'];break
   except Exception:time.sleep(.15)
  else:raise RuntimeError('native service unavailable')
  test('real server reports first-admin bootstrap',stage['stage']=='first_admin');admin=context();user=context();pwd='Test'+secrets.token_hex(5)+'!'
  admin.goto(origin+'/register');expect(admin.locator('h1')).to_have_text('创建首位管理员');test('first registration never offers a department',admin.locator('#reg-department').count()==0);shot(admin,'01-first-admin')
  register(admin,'DemoAdmin',pwd);login(admin,'DemoAdmin',pwd);admin.goto(origin+'/platform/settings?section=bank-departments');admin.get_by_label('部门名称').fill('运营演练部');admin.get_by_role('button',name='新增部门').click();expect(admin.get_by_text('运营演练部',exact=True)).to_be_visible();test('system admin created real department')
  user.goto(origin+'/register');expect(user.locator('#reg-department')).to_be_visible();test('subsequent user must select enabled real department',user.locator('#reg-department').get_attribute('required') is not None);shot(user,'02-select-department')
  register(user,'DemoReader',pwd,'运营演练部');expect(user.locator('[role=status]')).to_contain_text('申请已提交');test('local registration pending, no session',user.evaluate("!localStorage.getItem('weknora_token')"))
  admin.get_by_role('button',name='注册审核').click();row=admin.locator('li').filter(has_text='DemoReader')
  if not row.count():admin.reload();admin.get_by_role('button',name='注册审核').click()
  row.get_by_role('button',name='通过').click();confirm(admin);expect(admin.get_by_text('员工注册已通过。')).to_be_visible();test('system admin verified applicant')
  user.goto(origin+'/login');login(user,'DemoReader',pwd);expect(user.get_by_text('运营演练部',exact=True).first).to_be_visible();test('approved employee sees correct affiliation')
  user.goto(origin+'/platform/organizations?code=legacy-public');user.wait_for_url('**/platform/knowledge-bases');test('retired org invite URL discards query and cannot open a space','?code' not in user.url and not any(x in user.locator('body').inner_text() for x in ['知识空间','切换空间','创建空间','加入空间']))
  admin.get_by_role('button',name='部门知识库',exact=True).click();admin.get_by_label('知识库名称').fill('运营演练制度库');admin.get_by_role('button',name='新建部门知识库').click();expect(admin.locator('select').filter(has_text='运营演练制度库').first).to_be_visible()
  con=sqlite3.connect(db);kb=con.execute('select id from knowledge_bases where name=?',('运营演练制度库',)).fetchone()[0];con.close();pub,draft=seed(db,kb)
  user.goto(origin+'/platform/granted-libraries/'+kb);expect(user.get_by_text('您没有此资料的查阅权限。')).to_be_visible();test('affiliation alone gives no right to this library')
  admin.locator('.published-access .assign select').select_option(index=1);admin.get_by_role('button',name='授予查阅',exact=True).click();confirm(admin);expect(admin.get_by_text('已授予该员工已发布资料的查阅权限。')).to_be_visible();shot(admin,'03-authorized-employee');test('manager assigned one specific governed library')
  user.goto(origin+'/platform/knowledge-bases?scope=granted');ent=user.get_by_role('link',name='运营演练制度库');expect(ent).to_be_visible();shot(user,'04-employee-shelf');ent.click();reader=user.get_by_role('button',name='演练制度（现行）');expect(reader).to_be_visible()
  test('only released document is visible',user.get_by_text('演练草稿（不应可见）').count()==0)
  reader.click();dlg=user.get_by_role('dialog');expect(dlg).to_be_visible();expect(dlg).to_contain_text('营业交接须双人复核');test('read approved derived content; no download, raw source, or question box',dlg.get_by_text('下载',exact=True).count()==0 and '禁止外传' not in dlg.inner_text() and '仅用于测试的未发布来源原件' not in dlg.inner_text());shot(user,'05-authorized-preview')
  original=as_user(user,'/api/v1/knowledge/'+pub+'/download');test('raw original download endpoint rejects a published-text-only grant',original['status'] in (403,404))
  source=[x[1] for x in calls if '/sources/'+pub in x[1] and x[2]==200][-1];authCheck=as_user(user,'/api/v1/system/admin/bank/departments');test('staff cannot enter system administration',authCheck['status'] in (401,403,404))
  admin.locator('.published-access .assign select').select_option(index=1);admin.get_by_role('button',name='撤销查阅',exact=True).click();confirm(admin);expect(admin.get_by_text('已撤销该员工的直接查阅权限。')).to_be_visible();test('manager revoked reader grant')
  user.reload();expect(user.get_by_text('您没有此资料的查阅权限。')).to_be_visible();test('old direct library URL cannot reopen material after revocation',pub not in user.locator('body').inner_text() and '运营演练制度库' not in user.locator('main').inner_text());shot(user,'06-revoked')
  revoked=as_user(user,source+'?version=1&policy=2&page=1');test('previous backend content route and version no longer release any source',revoked['status'] in (403,404) and '双人复核' not in revoked['data'])
  user.goto(origin+'/platform/knowledge-bases?scope=mine');user.locator('[data-guide="kb-list-create"]').click()
  user.locator('.library-form input').fill('员工演练私库');user.get_by_role('button',name='保存',exact=True).click()
  user.wait_for_url('**/platform/knowledge-bases/*',timeout=15000)
  priv=user.url.split('/knowledge-bases/',1)[1].split('?')[0];test('employee created native personal library without infrastructure keys',str(uuid.UUID(priv))==priv and as_user(user,'/api/v1/knowledge-bases/'+priv)['status']==200)
  reject_private=as_user(admin,'/api/v1/knowledge-bases/'+priv);test('another account cannot read employee private library by direct ID',reject_private['status'] in (403,404) and '员工演练私库' not in reject_private['data'])
  if a.connectors:
   from bank_connector_acceptance import run as verify_connectors
   checks.extend(verify_connectors(origin,db,admin.evaluate("localStorage.getItem('weknora_token')"),user.evaluate("localStorage.getItem('weknora_token')"),kb,pub,draft,priv))
   state['connector_test_fixture']='额外在合成库设置转授策略，并预置一个已解析的个人文档和文本块。连接签发、工具调用、实际读写与撤权均通过本机 HTTP。'
  state['result']='pass'
 except Exception as e:
  state['result']='failed';state['failure']=str(e)[:350];traceback.print_exc()
  for name in ('admin','user'):
   if name in locals():
    p=locals()[name]
    try:shot(p,'failure-'+name);print(name,p.url,p.locator('body').inner_text()[:850])
    except Exception:pass
 finally:
  state.update(browser=browser.version,go_sha256=digest(a.go),index_sha256=digest(a.spa/'index.html'),checks=checks,shots=shots,page_errors=faults,api_status=calls,seeded='仅预置已发布/未发布记录和文本块；没有声称完成解析或模型索引。');(a.out/'result.json').write_text(json.dumps(state,ensure_ascii=False,indent=2));print('RESULT',state['result'],len(checks),browser.version)
  browser.close();http.shutdown();prog.terminate()
  try:prog.wait(12)
  except subprocess.TimeoutExpired:prog.kill()
  log.close()
sys.exit(0 if state.get('result')=='pass' else 1)
