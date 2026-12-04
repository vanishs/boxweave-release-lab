# P9 research-only Go probes

Exact baseline 2d2def5. Test-only sources; temporary SQLite database and synthetic rows, no production DDL or behavior changes. The scale probe measures a candidate predicate only, not full scoped operation_list, and does not establish complete resource lineage.

## internal/control/pr208_p9_contract_test.go

```go
package control
import("bytes";"encoding/json";"strings";"testing";"github.com/vanishs/boxweave/internal/state")
func TestPR208P9IntentCrossLayer(t *testing.T){
 base:=state.ScopedCreateIntent{Schema:2,Project:"user-1001",Bridge:"incusbr-1001",Name:"p9-fixture",CPU:1,MemoryMiB:1024,DiskGiB:10,Options:json.RawMessage("{}")}
 type candidate struct{state.ScopedCreateIntent;Description *string `json:"description,omitempty"`}
 old,e:=safeJSON(base);if e!=nil{t.Fatal(e)}
 omitted,e:=safeJSON(candidate{ScopedCreateIntent:base});if e!=nil||!bytes.Equal(old,omitted){t.Fatal("omission",e)}
 d:="";raw,e:=safeJSON(candidate{base,&d});if e!=nil{t.Fatal(e)}
 var legacy state.ScopedCreateIntent;if e=json.Unmarshal(raw,&legacy);e!=nil{t.Fatal(e)}
 back,_:=json.Marshal(legacy);if bytes.Equal(raw,back){t.Fatal("old canonical parser should differ")}
 t.Logf("new explicit empty metadata passes Control serialization but old canonical parser drops it: %d vs %d bytes",len(raw),len(back))
 for _,n:=range []int{512,700,1024}{d=strings.Repeat("<",n);wire,_:=json.Marshal(candidate{base,&d});_,e=safeJSON(candidate{base,&d});t.Logf("description=%d UTF-8 bytes encoded intent=%d accepted=%t",n,len(wire),e==nil);if (e==nil)!=(len(wire)<=4096){t.Fatal(e)}}
}

```

## internal/state/pr208_p9_scale_test.go

```go
package state
import("context";"path/filepath";"strings";"testing";"time";"sort";"os")
func TestPR208P9QueryScale(t *testing.T){
 dir:=t.TempDir();if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)};s,e:=Open(filepath.Join(dir,"p9.db"));if e!=nil{t.Fatal(e)};defer s.Close()
 // Synthetic rows only, exact current DDL, not valid effect receipts.
 _,e=s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<50000)
 INSERT INTO operations(id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,box_uuid,incarnation,state,created_at,updated_at)
 SELECT printf('%032x',i),printf('%032x',i),'p9',CASE WHEN i%5=0 THEN 'foreign' ELSE 'p9' END,'actor','token',printf('%032x',i),'box_exec','digest','{}',CASE WHEN i>=49001 AND i%17=0 THEN 'wanted' ELSE 'other' END,'fixture','SUCCEEDED',i,i FROM n`);if e!=nil{t.Fatal(e)}
 _,e=s.db.Exec(`INSERT INTO operation_resource_claims(operation_id,layer,resource_key) SELECT id,layer,'box:wanted' FROM operations WHERE created_at>=49001 AND created_at%19=0`);if e!=nil{t.Fatal(e)}
 ctx:=context.Background()
 direct:="SELECT id FROM operations WHERE layer=? AND box_uuid=? ORDER BY created_at,id LIMIT 20"
 combined:="SELECT id FROM operations WHERE layer=? AND (box_uuid=? OR EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=operations.id AND c.layer=operations.layer AND c.resource_key='box:wanted')) ORDER BY created_at,id LIMIT 20"
 run:=func(label,q string){
  rows,e:=s.db.QueryContext(ctx,"EXPLAIN QUERY PLAN "+q,"p9","wanted");if e!=nil{t.Fatal(e)}
  var plans []string;for rows.Next(){var a,b,c int;var p string;if e=rows.Scan(&a,&b,&c,&p);e!=nil{t.Fatal(e)};plans=append(plans,p)};rows.Close()
  var durations []time.Duration
  for i:=0;i<7;i++{start:=time.Now();r,e:=s.db.QueryContext(ctx,q,"p9","wanted");if e!=nil{t.Fatal(e)};n:=0;for r.Next(){var id string;if e=r.Scan(&id);e!=nil{t.Fatal(e)};n++};if e=r.Err();e!=nil{t.Fatal(e)};r.Close();if n!=20{t.Fatal(n)};durations=append(durations,time.Since(start))}
  sort.Slice(durations,func(i,j int)bool{return durations[i]<durations[j]});t.Logf("%s median=%s plan=%s",label,durations[3],strings.Join(plans," | "))
 }
 run("direct existing",direct);run("combined existing",combined)
 _,e=s.db.Exec("CREATE INDEX p9_experimental_box_time ON operations(layer,box_uuid,created_at,id)");if e!=nil{t.Fatal(e)}
 run("direct indexed",direct);run("combined indexed",combined)
 union:="SELECT id FROM (SELECT id,created_at FROM operations WHERE layer=?1 AND box_uuid=?2 UNION SELECT o.id,o.created_at FROM operation_resource_claims c JOIN operations o ON o.id=c.operation_id AND o.layer=c.layer WHERE c.layer=?1 AND c.resource_key='box:'||?2) ORDER BY created_at,id LIMIT 20"
 collect:=func(q string)string{r,e:=s.db.QueryContext(ctx,q,"p9","wanted");if e!=nil{t.Fatal(e)};defer r.Close();var ids []string;for r.Next(){var id string;if e=r.Scan(&id);e!=nil{t.Fatal(e)};ids=append(ids,id)};if e=r.Err();e!=nil{t.Fatal(e)};return strings.Join(ids,",")}
 if collect(combined)!=collect(union){t.Fatal("result mismatch")}
 run("combined union indexed",union)

}

```
