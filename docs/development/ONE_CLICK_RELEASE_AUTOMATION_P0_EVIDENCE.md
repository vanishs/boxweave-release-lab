# P0 source prototypes and original receipts

Research only; not production scripts or native acceptance. Existing owned Box pr208-p0-go-survey, UUID 08e95578-f550-4f7a-be7e-4d0041eb720b, /var/tmp/pr220-p0.Ff9Ul8. Exact RC21 source 32bb92b5460313d53e1288cf03b59c53355af745, stable 4b27f01994064d664286e88d16a94deba7b0f838. Go 1.26.10. No controller upgrade or publication.

| Experiment | Operation / native receipt | Result |
| --- | --- | --- |
| Authenticated source discovery + existing SDK test | a32929ec38a7b713cdd7798fbdafd902 / 030aabd6-c692-4b8e-ab41-2c869d22bd52 | Exit 0; both actors/revisions identical, 37 tools, 1 template, 0 concrete resources |
| Original publisher tests + initial capability probe | e81948e5c15dc3ca414e5bf5a52e0280 / 08016460-71e3-4455-bee2-13939ba5ca5a | 15 original tests passed; guest exit 1 because logging capability was already present |
| Corrected canonical and version probes | 8053d9286502911a941bfefb85477c14 / 594e3451-9d98-495a-8ead-a3c7df47daf1 | Exit 0; 8/8 and 14/14 |
| Existing publisher + fault injection | d395d7b47fa5f3c95574eb4b62be1ded / 59298239-3cb6-4d08-a7ff-12a4274f1cce | Exit 0; 21 tests (15 existing + 6 added); observed recovery gap after head drift |
| Historical branch and marker scan | 33d93c1f27ec1c64fb94ddba665612a9 / 1d38a11f-182d-458c-908f-9ecfd41e6676 | Exit 0 |
| Retrieve probe sources | 92a585513eedd5ca88c15a9d2a2929e8 | Exit 0 |

Raw wire hash for both revisions: 24c202ca31f69fbfc6c375c3f198c862b3a474379fd959e71a5edefd3ccf5e21. Canonical hash: 5d4b85ab43f5bc4450702e2120078708562b1d54797213f3d7cc4f5b77ee07ab. Source fixture stamps s1-test/test-commit, not release binary version. Actual installed L0 RC21 and L1 test2 stable host_status independently match published amd64 hashes; source discovery is not installed full wire proof.

## Reproduction

Use separate exact source worktrees. Copy first listing to internal/control/p0220_catalog_wire_test.go. Run P0220_CAPTURE=/private/path/rc.json (or stable.json) go test ./internal/control -count=1 -run '^(TestP0220CatalogWire|TestOfficialMCPHandshakeAndS2ReadTools)$' -v. Run python3 version_probe.py /private/path containing both captures. Run recovery_probe.py with PYTHONPATH pointing to stable checkout scripts. Existing publisher fixture mocks API; never perform live release mutation for this research. Refactor these prototypes during implementation rather than installing verbatim.

## catalog_test.go

SHA-256: e4ac25748eb7ad86a0808fb78c211c684f2025fb153445f2096a9676e28b70cc

```go
package control

import (
 "bytes"
 "encoding/json"
 "io"
 "net/http"
 "os"
 "sort"
 "testing"
)
func TestP0220CatalogWire(t *testing.T) {
 _, ts, a, b := fixture(t)
 var snaps []map[string]any
 for _, token := range []string{a,b} {
  id := 0
  call := func(method string, params map[string]any, notify bool) map[string]any {
   t.Helper()
   id++
   msg := map[string]any{"jsonrpc":"2.0","method":method,"params":params}
   if !notify {msg["id"]=id}
   raw,err:=json.Marshal(msg);if err!=nil{t.Fatal(err)}
   req,err:=http.NewRequest("POST",ts.URL+"/mcp",bytes.NewReader(raw));if err!=nil{t.Fatal(err)}
   req.Header.Set("Authorization","Bearer "+token)
   req.Header.Set("Content-Type","application/json")
   req.Header.Set("Accept","application/json, text/event-stream")
   req.Header.Set("MCP-Protocol-Version","2025-11-25")
   resp,err:=ts.Client().Do(req);if err!=nil{t.Fatal(err)}
   defer resp.Body.Close()
   body,err:=io.ReadAll(io.LimitReader(resp.Body,16<<20));if err!=nil{t.Fatal(err)}
   if notify {if resp.StatusCode!=202 && resp.StatusCode!=204 {t.Fatalf("notification %d",resp.StatusCode)};return nil}
   if resp.StatusCode!=200 {t.Fatalf("%s HTTP %d %s",method,resp.StatusCode,body)}
   var m map[string]any
   dec:=json.NewDecoder(bytes.NewReader(body));dec.UseNumber()
   if err:=dec.Decode(&m);err!=nil{t.Fatalf("%s decode: %v",method,err)}
   if m["error"]!=nil {t.Fatalf("%s: %v",method,m["error"])}
   if m["id"]!=json.Number(string(mustJSONID(id))) || m["jsonrpc"]!="2.0" {t.Fatal("response identity")}
   result,ok:=m["result"].(map[string]any);if !ok {t.Fatalf("%s missing result",method)}
   return result
  }
  init:=call("initialize",map[string]any{"protocolVersion":"2025-11-25","capabilities":map[string]any{},"clientInfo":map[string]any{"name":"p0-catalog","version":"1"}},false)
  if init["protocolVersion"]!="2025-11-25" {t.Fatalf("protocol %v",init["protocolVersion"])}
  call("notifications/initialized",map[string]any{},true)
  list:=func(method,field,key string) []map[string]any {
   entries:=[]map[string]any{}
   seen:=map[string]bool{};cursors:=map[string]bool{};cursor:=""
   for p:=0;p<100;p++ {
    params:=map[string]any{};if cursor!=""{params["cursor"]=cursor}
    r:=call(method,params,false)
    items,ok:=r[field].([]any);if !ok {t.Fatalf("%s missing list",method)}
    for _,v:=range items {m,ok:=v.(map[string]any);if !ok{t.Fatal("entry type")};k,ok:=m[key].(string);if !ok||k==""||seen[k]{t.Fatalf("duplicate/missing key %v",k)};seen[k]=true;entries=append(entries,m)}
    n,ok:=r["nextCursor"];if !ok||n=="" {sort.Slice(entries,func(i,j int)bool{return entries[i][key].(string)<entries[j][key].(string)});return entries}
    next,ok:=n.(string);if !ok||cursors[next]{t.Fatal("invalid cursor")};cursors[next]=true;cursor=next
   }
   t.Fatal("page limit");return nil
  }
  tools:=list("tools/list","tools","name")
  templates:=list("resources/templates/list","resourceTemplates","uriTemplate")
  resources:=list("resources/list","resources","uri")
  if len(tools)==0 || len(templates)==0 {t.Fatal("empty public catalog")}
  snaps=append(snaps,map[string]any{"initialize":init,"tools":tools,"resourceTemplates":templates,"resources":resources})
 }
 x,_:=json.Marshal(snaps[0]);y,_:=json.Marshal(snaps[1]);if !bytes.Equal(x,y){t.Fatal("actor catalog mismatch")}
 if err:=os.WriteFile(os.Getenv("P0220_CAPTURE"),x,0600);err!=nil{t.Fatal(err)}
}
func mustJSONID(i int) []byte {b,_:=json.Marshal(i);return b}
```

## version_probe.py

SHA-256: ea3236ad15a57330f40aca582c69fc9ccf9cb721d0daeeedfcc9ad7785a9a7c2

```python
import copy,hashlib,json,pathlib,sys
d=pathlib.Path(sys.argv[1])
def canonical(data):
    x=copy.deepcopy(data)
    x['initialize']['serverInfo'].pop('version',None)
    for field,key in [('tools','name'),('resourceTemplates','uriTemplate'),('resources','uri')]:
        entries=x[field]
        ids=[e[key] for e in entries]
        if len(set(ids))!=len(ids): raise ValueError('duplicate identity')
        x[field]=sorted(entries,key=lambda e:e[key])
    return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=False).encode()
rc=json.loads((d/'rc.json').read_bytes())
stable=json.loads((d/'stable.json').read_bytes())
assert canonical(rc)==canonical(stable)
base=canonical(stable)
def changed(fn):
    x=copy.deepcopy(stable);fn(x);return canonical(x)!=base
assert not changed(lambda x:x['tools'].reverse())
assert not changed(lambda x:x['initialize']['serverInfo'].__setitem__('version','1.99.1'))
assert changed(lambda x:x['tools'][0].__setitem__('description',x['tools'][0].get('description','')+' changed'))
assert changed(lambda x:x['tools'][0].__setitem__('outputSchema',{'type':'object','properties':{'added':{'type':'boolean'}}}))
assert changed(lambda x:x['tools'][0].__setitem__('annotations',{'readOnlyHint':True}))
assert changed(lambda x:x['resourceTemplates'][0].__setitem__('description','new contract'))
assert changed(lambda x:x['initialize']['capabilities'].pop('logging') if 'logging' in x['initialize']['capabilities'] else x['initialize']['capabilities'].__setitem__('logging',{}))
try:
    canonical({**stable,'tools':stable['tools']+[stable['tools'][0]]})
except ValueError: pass
else: raise AssertionError('duplicate accepted')
print('CANONICAL_REAL_CATALOG_FIXTURE=8/8', hashlib.sha256(base).hexdigest())
# Deliberately small decision model: source/behavior facts are explicit
# inputs, not an automatic proof inferred from a path or unchanged digest.
def plan(last, *, delta, catalog_changed=False, behavior=None, channel='stable', active=None, tags=(), major=False):
    if major or last is None or delta=='unknown' or behavior=='unknown': return 'review'
    if catalog_changed or behavior=='contract': kind='minor'
    elif delta=='product' and behavior=='unchanged': kind='patch'
    elif delta=='nonproduct' and not catalog_changed and behavior=='unchanged': return 'noop'
    else: return 'review'
    a,b,c=last
    core=(a,b+1,0) if kind=='minor' else (a,b,c+1)
    if channel=='stable':
        tag='v'+'.'.join(map(str,core))
        return 'conflict' if tag in tags else tag
    if channel!='rc': return 'review'
    prefix='v'+'.'.join(map(str,core))+'-rc.'
    if active and active[0]>core:return 'review'
    n=max([int(t[len(prefix):]) for t in tags if t.startswith(prefix)]+[0])+1
    return prefix+str(n)
p=(1,0,0)
cases=[
 ('docs',dict(delta='nonproduct',behavior='unchanged'),'noop'),
 ('patch',dict(delta='product',behavior='unchanged'),'v1.0.1'),
 ('minor',dict(delta='product',behavior='unchanged',catalog_changed=True),'v1.1.0'),
 ('semantic minor',dict(delta='product',behavior='contract'),'v1.1.0'),
 ('mixed',dict(delta='product',behavior='contract',catalog_changed=True),'v1.1.0'),
 ('first RC',dict(delta='product',behavior='unchanged',channel='rc'),'v1.0.1-rc.1'),
 ('RC iteration',dict(delta='product',behavior='unchanged',channel='rc',tags=('v1.0.1-rc.1','v1.0.1-rc.2')),'v1.0.1-rc.3'),
 ('RC retarget',dict(delta='product',behavior='contract',channel='rc',active=((1,0,1),2),tags=('v1.0.1-rc.2',)),'v1.1.0-rc.1'),
 ('stable promotion',dict(delta='product',behavior='unchanged',tags=('v1.0.1-rc.3',)),'v1.0.1'),
 ('uncertain semantics',dict(delta='product',behavior='unknown'),'review'),
 ('major',dict(delta='product',behavior='contract',major=True),'review'),
 ('collision',dict(delta='product',behavior='unchanged',tags=('v1.0.1',)),'conflict'),
 ('closed prior core',dict(delta='product',behavior='unchanged',channel='rc',tags=('v1.0.0-rc.21',)),'v1.0.1-rc.1')]
for name,kwargs,want in cases:
    assert plan(p,**kwargs)==want,(name,plan(p,**kwargs),want)
assert plan(None,delta='product',behavior='unchanged')=='review'
print('VERSION_DECISION_FIXTURE=14/14 (explicit reviewed delta inputs)')
```

## recovery_probe.py

SHA-256: 0b9ae3264cd295cd8d53651982a4015f853908ead4c0a59a708e5a3407729486

```python
import unittest
from unittest.mock import patch
from pathlib import Path
import v1_stable_release_ci as ci
from test_v1_stable_gate import StableGateTests, ROOT, SOURCE
class Probe(unittest.TestCase):
    setUp=StableGateTests.setUp
    verify=StableGateTests.verify
    release_fixture=StableGateTests.release_fixture
    def lost(self, predicate):
        state=self.release_fixture()
        original=ci.gh.side_effect
        fired=False
        def fail_after(*args):
            nonlocal fired
            result=original(*args)
            if not fired and predicate(args):
                fired=True
                raise ValueError("synthetic response lost after committed effect")
            return result
        ci.gh.side_effect=fail_after
        with self.assertRaisesRegex(ValueError,"response lost"):
            ci.publish(ROOT,self.assets)
        self.assertTrue(fired)
        ci.gh.side_effect=original
        self.assertEqual(ci.publish(ROOT,self.assets)["publication"],"PUBLISHED_EXACT_READBACK")
        self.assertFalse(state["release"]["draft"])
        self.assertEqual(sum(c[:2]==("release","upload") for c in state["calls"]),6)
        self.assertEqual(sum("draft=false" in c for c in state["calls"]),1)
    def test_lost_tag(self):
        self.lost(lambda a:a[1].endswith("/git/refs"))
    def test_lost_draft(self):
        self.lost(lambda a:a[1].endswith("/releases") and "POST" in a)
    def test_lost_upload(self):
        self.lost(lambda a:a[:2]==("release","upload"))
    def test_lost_publish(self):
        self.lost(lambda a:"draft=false" in a)
    def test_base_drift_before_publication(self):
        state=self.release_fixture()
        ci.protected_source.side_effect=[SOURCE,SOURCE,SOURCE,"f"*40]
        with self.assertRaisesRegex(ValueError,"source changed before publication"):
            ci.publish(ROOT,self.assets)
        self.assertTrue(state["release"]["draft"])
        self.assertFalse(any("draft=false" in c for c in state["calls"]))
    def test_recovery_gap_after_publication(self):
        state=self.release_fixture()
        ci.publish(ROOT,self.assets)
        state["calls"].clear()
        ci.protected_source.side_effect=ValueError("protected v1 HEAD advanced")
        with self.assertRaisesRegex(ValueError,"HEAD advanced"):
            ci.publish(ROOT,self.assets)
        self.assertEqual(state["calls"],[])
        self.assertFalse(state["release"]["draft"])
        print("OBSERVED_GAP: existing publisher blocks exact public readback after head drift")
if __name__=="__main__":
    unittest.main(verbosity=2)
```
