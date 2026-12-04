import subprocess,json,urllib.request,uuid,time,base64
def cli(cmd,*args):
 return subprocess.check_output(['runuser','-u','boxweave','--','/usr/local/bin/boxweave',cmd,'-project','user-1001',*args],text=True)
raw=cli('token-create','-ttl','20m')
token=next(s.split()[0].split('=',1)[1] for s in raw.splitlines() if s.startswith('token='))
tid=next(s.split()[0].split('=',1)[1] for s in raw.splitlines() if s.startswith('id='))
token_id=tid
seq=0
def rpc(method,params):
 global seq
 seq+=1
 req=urllib.request.Request('http://127.0.0.1:18650/mcp',json.dumps(dict(jsonrpc='2.0',id=seq,method=method,params=params)).encode(),{'Authorization':'Bearer '+token,'Content-Type':'application/json','Accept':'application/json, text/event-stream'})
 with urllib.request.urlopen(req,timeout=60) as f: data=json.load(f)
 if 'error' in data: raise RuntimeError(str(data['error'].get('code')))
 return data['result']
def call(name,args):
 res=rpc('tools/call',{'name':name,'arguments':args})
 if res.get('isError'): raise RuntimeError((name,res.get('_meta',{}),res.get('content',[])))
 return res.get('structuredContent') or json.loads(res['content'][0]['text'])
def wait(oid):
 for _ in range(180):
  op=call('operation_get',{'operation_id':oid,'wait_ms':1000})['operation']
  if op['state'] in ('SUCCEEDED','FAILED','UNKNOWN','CANCELLED','TIMED_OUT'):
   print('TERMINAL',oid,op['state'],op.get('error_class',''),flush=True)
   assert op['state']=='SUCCEEDED',op
   return op
 raise RuntimeError('unsettled '+oid)
def do(name,args):
 rec=call(name,dict(args,idempotency_key='l1-c2-'+uuid.uuid4().hex,work_ref='PR208-L1-C2-smoke'))
 print('ORIGINAL',name,rec['operation_id'],flush=True)
 return wait(rec['operation_id'])
import hashlib,sys
def sha(b):return hashlib.sha256(b).hexdigest()
def key():return 'pr208-c4-'+uuid.uuid4().hex
def reject(name,args):
 try: call(name,args)
 except RuntimeError: return
 raise AssertionError(('unexpected acceptance',name,args))
def settle(oid,want):
 for _ in range(180):
  op=call('operation_get',{'operation_id':oid,'wait_ms':1000})['operation']
  if op['state'] in ('SUCCEEDED','FAILED','UNKNOWN','CANCELLED','TIMED_OUT'):
   print('TERMINAL',oid,op['state'],op.get('error_class',''),flush=True)
   assert op['state']==want,op
   return op
 raise RuntimeError('unsettled '+oid)
def effect(name,args,want='SUCCEEDED',k=None):
 rec=call(name,dict(args,idempotency_key=k or key(),work_ref='PR208-C4-L1'))
 return settle(rec['operation_id'],want)
def read(b,p,**kw):
 return call('box_file_read',dict(box_id=b,path=p,mode='bytes',**kw))
def detail(a):return call('artifact_read',{'mode':'detail','artifact_id':a})['artifacts'][0]
try:
 h=call('host_status',{});assert h['ready']
 b=effect('box_create',dict(name='c4-resume-'+uuid.uuid4().hex[:6],cpu=1,memory_mib=512,disk_gib=5,internet=False,start=True))['box_uuid']
 effect('box_wait_ready',dict(box_id=b,checks=['running','exec'],timeout_seconds=60))
 raw=b'abcdefghijk'
 k=key()
 begin=dict(mode='begin',destination=dict(box_id=b,path='/tmp/c4-resumed'),size=len(raw),sha256=sha(raw),chunk_bytes=4,max_range_attempts=5)
 tid=effect('box_file_transfer',begin,k=k)['operation_id']
 ak=key()
 ab=dict(action='begin',kind='image',size=len(raw),sha256=sha(raw),chunk_bytes=4,max_range_attempts=5)
 aid=effect('artifact_apply',ab,k=ak)['artifact_id']
 def fc(off,chunk,k=None):return effect('box_file_transfer',dict(mode='chunk',transfer_id=tid,offset=off,content_base64=base64.b64encode(chunk).decode(),sha256=sha(chunk)),k=k)
 def ac(off,chunk,k=None):return effect('artifact_apply',dict(action='chunk',artifact_id=aid,offset=off,size=len(chunk),content_base64=base64.b64encode(chunk).decode(),sha256=sha(chunk)),k=k)
 fk,ck=key(),key()
 f=fc(0,raw[:4],fk);a=ac(0,raw[:4],ck)
 print('C4_BEFORE_RESTART',tid,aid,f['operation_id'],a['operation_id'],flush=True)
 subprocess.run(['systemctl','restart','boxweave.service'],check=True)
 for i in range(30):
  try:
   if call('host_status',{})['ready']:break
  except Exception:time.sleep(1)
 else:raise RuntimeError('not ready')
 p=call('operation_get',{'operation_id':tid})['transfer_progress']
 d=detail(aid)
 assert p['verified_prefix_bytes']==4 and p['next_range']['offset']==4 and d['verified_bytes']==4 and d['next_range']['offset']==4,(p,d)
 assert fc(0,raw[:4],fk)['operation_id']==f['operation_id']
 assert ac(0,raw[:4],ck)['operation_id']==a['operation_id']
 for off in (4,8):fc(off,raw[off:off+4]);ac(off,raw[off:off+4])
 effect('box_file_transfer',dict(mode='commit',transfer_id=tid))
 effect('artifact_apply',dict(action='commit',artifact_id=aid))
 assert base64.b64decode(read(b,'/tmp/c4-resumed')['data_base64'])==raw
 assert base64.b64decode(call('artifact_read',dict(mode='read',artifact_id=aid))['range']['content_base64'])==raw
 effect('box_stop',dict(box_id=b))
 export=effect('artifact_apply',dict(action='from_file',source_box_id=b,source_path='/tmp/c4-resumed'))['artifact_id']
 assert detail(export)['sha256']==sha(raw)
 effect('box_delete',dict(box_id=b))
 for x in (aid,export):effect('artifact_apply',dict(action='delete',artifact_id=x))
 print('C4_RESTART_RESUME_AND_STOPPED_EXPORT_PASS',flush=True)
finally:cli("token-revoke","-id",token_id)
