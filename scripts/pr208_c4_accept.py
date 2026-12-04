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
 h=call('host_status',{}); assert h['ready'] and 'pr208' in h['version'],h
 tools=rpc('tools/list',{})['tools'];assert len(tools)==37
 print('C4_DISCOVERY',h['version'],h['commit'],len(tools),flush=True)
 transfer=next(t for t in tools if t['name']=='box_file_transfer')['inputSchema']
 begin_schema=next(x for x in transfer['oneOf'] if x['properties']['mode'].get('enum')==['begin'])
 cap=int(begin_schema['properties']['size']['maximum']);assert cap in (64<<20,128<<20)
 src=effect('box_create',dict(name='c4-source-'+uuid.uuid4().hex[:6],cpu=1,memory_mib=512,disk_gib=5,internet=False,start=True))['box_uuid']
 dst=effect('box_create',dict(name='c4-target-'+uuid.uuid4().hex[:6],cpu=1,memory_mib=512,disk_gib=5,internet=False,start=True))['box_uuid']
 print('C4_BOXES',src,dst,flush=True)
 for b in [src,dst]:effect('box_wait_ready',dict(box_id=b,checks=['running','exec'],timeout_seconds=60))
 p='/tmp/c4fixture'
 effect('box_file_apply',dict(mode='mkdir',box_id=src,path=p))
 effect('box_file_apply',dict(mode='mkdir',box_id=dst,path=p))
 data='hello \u4f60\u597d\n'.encode()
 k=key()
 r=effect('box_file_apply',dict(mode='create',box_id=src,path=p+'/hello.txt',content_text=data.decode(),permissions=384),k=k)
 dup=call('box_file_apply',dict(mode='create',box_id=src,path=p+'/hello.txt',content_base64=base64.b64encode(data).decode(),permissions=384,idempotency_key=k))
 assert dup['operation_id']==r['operation_id'] and dup['duplicate'],dup
 m=call('box_file_list',dict(mode='stat',box_id=src,path=p+'/hello.txt'))['metadata']
 assert m['mode_bits']&511==384,m
 assert read(src,p+'/hello.txt',format='text')['text']==data.decode()
 broken=read(src,p+'/hello.txt',offset=6,length=1,format='text')
 assert broken['format']=='base64' and base64.b64decode(broken['data_base64'])==data[6:7],broken
 reject('box_file_apply',dict(mode='create',box_id=src,path=p+'/bad',content_text='',content_base64='',idempotency_key=key()))
 effect('box_file_apply',dict(mode='batch_create',box_id=src,items=[dict(mode='create',path=p+'/empty',content_text='',permissions=0),dict(mode='create',path=p+'/binary.dat',content_base64='AP+A'),dict(mode='create',path=p+'/skip.txt',content_text='hello excluded')]))
 s=call('box_file_search',dict(mode='text',box_id=src,path=p,query='hello',include=['*.txt'],exclude=['skip.txt'],type='file',min_size=1))
 assert len(s['matches'])==1 and s['matches'][0]['path']=='hello.txt' and s['matches'][0]['uri'] and s['skipped_entries']>=3,s
 print('C4_TEXT_SEARCH_PERMISSIONS_PASS',flush=True)
 artifacts=[]
 for filename,expected in [('hello.txt',data),('empty',b''),('binary.dat',b'\x00\xff\x80')]:
  ar=effect('artifact_apply',dict(action='from_file',source_box_id=src,source_path=p+'/'+filename))
  aid=ar['artifact_id'];artifacts.append(aid)
  d=detail(aid)
  assert d['kind']=='file' and d['state']=='SEALED' and d['size']==len(expected) and d['sha256']==sha(expected),d
  effect('box_file_transfer',dict(mode='from_artifact',artifact_id=aid,destination=dict(box_id=dst,path=p+'/'+filename)))
  assert base64.b64decode(read(dst,p+'/'+filename)['data_base64'])==expected
  if filename=='hello.txt':
   op=effect('box_file_transfer',dict(mode='from_artifact',artifact_id=aid,destination=dict(box_id=dst,path=p+'/'+filename)),want='FAILED')
   assert 'EXCLUSIVE' in op['error_class'],op
   assert base64.b64decode(read(dst,p+'/'+filename)['data_base64'])==expected
 print('C4_DIRECT_SMALL_PASS',flush=True)
 raw=b'abcdefg'
 begin=effect('box_file_transfer',dict(mode='begin',destination=dict(box_id=dst,path=p+'/staged'),size=len(raw),sha256=sha(raw),chunk_bytes=4,max_range_attempts=3))
 tid=begin['operation_id']
 def progress():return call('operation_get',{'operation_id':tid})['transfer_progress']
 pr=progress();assert pr['next_range']['length']==4 and pr['range_attempts_remaining']==3,pr
 reject('box_file_transfer',dict(mode='chunk',transfer_id=tid,offset=1,content_base64='YWJjZA==',sha256=sha(raw[:4]),idempotency_key=key()))
 reject('box_file_transfer',dict(mode='chunk',transfer_id=tid,offset=0,content_base64='YWJjZA==',sha256='0'*64,idempotency_key=key()))
 for off,chunk in [(0,raw[:4]),(4,raw[4:])]:
  effect('box_file_transfer',dict(mode='chunk',transfer_id=tid,offset=off,content_base64=base64.b64encode(chunk).decode(),sha256=sha(chunk)))
 assert progress()['verified_prefix_bytes']==7
 effect('box_file_transfer',dict(mode='commit',transfer_id=tid))
 assert base64.b64decode(read(dst,p+'/staged')['data_base64'])==raw
 ar=effect('artifact_apply',dict(action='begin',kind='image',size=7,sha256=sha(raw),chunk_bytes=4,max_range_attempts=3))
 aid=ar['artifact_id'];artifacts.append(aid)
 assert detail(aid)['next_range']['length']==4
 for off,chunk in [(0,raw[:4]),(4,raw[4:])]:
  effect('artifact_apply',dict(action='chunk',artifact_id=aid,offset=off,size=len(chunk),sha256=sha(chunk),content_base64=base64.b64encode(chunk).decode()))
 assert detail(aid)['blocked_reason']=='AWAITING_COMMIT'
 effect('artifact_apply',dict(action='commit',artifact_id=aid))
 reject('box_file_transfer',dict(mode='from_artifact',artifact_id=aid,destination=dict(box_id=dst,path=p+'/wrong-kind'),idempotency_key=key()))
 print('C4_NEGOTIATED_TRANSFER_PASS',flush=True)
 effect('box_exec',dict(box_id=src,argv=['sh','-c','dd if=/dev/zero of=/tmp/c4fixture/large bs=1048576 count='+str(cap>>20)+' status=none; sha256sum /tmp/c4fixture/large']))
 big=effect('artifact_apply',dict(action='from_file',source_box_id=src,source_path=p+'/large'))['artifact_id'];artifacts.append(big)
 d=detail(big);assert d['size']==cap and d['sha256']==sha(bytes(cap)),d
 effect('box_file_transfer',dict(mode='from_artifact',artifact_id=big,destination=dict(box_id=dst,path=p+'/large')))
 ex=effect('box_exec',dict(box_id=dst,argv=['sha256sum',p+'/large']))
 out=call('operation_output_get',dict(operation_id=ex['operation_id'],stream='stdout',format='text'))
 assert out['text'].split()[0]==d['sha256'],out
 ex=effect('box_exec',dict(box_id=src,argv=['truncate','-s',str(cap+1),p+'/large']))
 reject('artifact_apply',dict(action='from_file',source_box_id=src,source_path=p+'/large',idempotency_key=key()))
 print('C4_CAP_PASS',cap,flush=True)
 effect('box_stop',dict(box_id=src))
 effect('box_delete',dict(box_id=src))
 assert detail(big)['sha256']==d['sha256']
 sample=call('artifact_read',dict(mode='read',artifact_id=big,offset=cap-16,length=16))
 assert base64.b64decode(sample['range']['content_base64'])==bytes(16)
 effect('box_stop',dict(box_id=dst))
 effect('box_delete',dict(box_id=dst))
 for aid in artifacts:effect('artifact_apply',dict(action='delete',artifact_id=aid))
 print('C4_NATIVE_ACCEPTANCE_PASS',flush=True)
finally:cli("token-revoke","-id",token_id)
