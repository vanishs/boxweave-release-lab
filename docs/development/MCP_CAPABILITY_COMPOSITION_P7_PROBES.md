# P7 research-only Native HTTP counting probes

Exact baseline 2d2def5, actual Go HTTP MCP/SQLite/SDK, synthetic Unix listener in a dedicated test Box. Run test binary as ordinary account with fixture incus group; never use a real daemon socket for this fixture. P7_COUNT_LAB=1 enables test; P7_CANDIDATE=1 selects basic patch expectation; P7_BATCH=1 selects independent list patch expectation. Temporary tracked patches restored.

## pr208_p7_count_test.go

```go
package control
import("context";"encoding/json";"net";"net/http";"net/http/httptest";"os";"path/filepath";"sync";"testing";"time";"strings"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/native"
"github.com/vanishs/boxweave/internal/state")
func TestPR208P7NativeCounts(t *testing.T){
 if os.Getenv("P7_COUNT_LAB")!="1"{t.Skip("dedicated synthetic Unix lab")}
 ctx,cancel:=context.WithTimeout(context.Background(),40*time.Second);defer cancel()
 dir,e:=os.MkdirTemp("","p7-");if e!=nil{t.Fatal(e)};defer os.RemoveAll(dir)
 socket:=filepath.Join(dir,"i.sock");ln,e:=net.Listen("unix",socket);if e!=nil{t.Fatal(e)}
 var mu sync.Mutex;counts:=map[string]int{};connections:=0;wrong:=false
 uid:="b2c122c0-a9f4-4a2f-a63e-3982247e359e"
 dev:=map[string]any{"root":map[string]string{"type":"disk","path":"/","pool":"default","size":"4GiB"},"eth0":map[string]string{"type":"nic","network":"bwtest","security.acls":"acltest","security.acls.default.ingress.action":"reject","security.acls.default.egress.action":"reject","security.ipv4_filtering":"true","security.ipv6_filtering":"true","security.mac_filtering":"true"}}
 cfg:=map[string]string{"volatile.uuid":uid,"limits.cpu":"1","limits.memory":"512MiB"}
 instance:=map[string]any{"name":"p7-fixture","project":testScopedProject,"type":"container","status":"Stopped","config":cfg,"expanded_config":cfg,"devices":dev,"expanded_devices":dev}
 srv:=&http.Server{ConnState:func(_ net.Conn,s http.ConnState){if s==http.StateNew{mu.Lock();connections++;mu.Unlock()}},Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 mu.Lock();counts[r.Method+" "+r.URL.Path]++;bad:=wrong;mu.Unlock()
 w.Header().Set("Content-Type","application/json");w.Header().Set("ETag","fixture-etag")
 var data any
 switch r.URL.Path {
 case "/1.0":data=map[string]any{"api_version":"1.0","api_extensions":[]string{"projects","projects_restrictions","container_exec_recording","instance_get_full","instances","storage"},"auth":"trusted","environment":map[string]any{"server_version":"7.7.0"}}
 case "/1.0/projects":data=[]string{"/1.0/projects/"+testScopedProject}
 case "/1.0/projects/"+testScopedProject:data=map[string]any{"name":testScopedProject,"config":map[string]string{"restricted":"true"}}
 case "/1.0/profiles/default":data=map[string]any{"name":"default","config":map[string]string{},"devices":dev}
 case "/1.0/storage-pools/default":data=map[string]any{"name":"default","status":"Created","driver":"dir"}
 case "/1.0/images/aliases/boxweave-default","/1.0/images/aliases/boxweave-ubuntu-24.04":w.WriteHeader(404);json.NewEncoder(w).Encode(map[string]any{"type":"error","error":"not found","error_code":404});return
 case "/1.0/instances/p7-fixture":
  if r.URL.Query().Get("project")!=testScopedProject{t.Errorf("missing scope: %s",r.URL)}
  if bad{z:=map[string]any{};for k,v:=range instance{z[k]=v};z["config"]=map[string]string{"volatile.uuid":"foreign"};data=z}else{data=instance}
 case "/1.0/instances/p7-fixture2":
  if r.URL.Query().Get("project")!=testScopedProject{t.Errorf("missing scope: %s",r.URL)}
  z:=map[string]any{};for k,v:=range instance{z[k]=v};z["name"]="p7-fixture2";z["config"]=map[string]string{"volatile.uuid":"b2c122c0-a9f4-4a2f-a63e-3982247e359a"};data=z
 default:t.Errorf("unexpected request %s %s",r.Method,r.URL);w.WriteHeader(404);json.NewEncoder(w).Encode(map[string]any{"type":"error","error":"not found","error_code":404});return
 }
 json.NewEncoder(w).Encode(map[string]any{"type":"sync","status":"Success","status_code":200,"metadata":data})
 })}
 go srv.Serve(ln);defer srv.Close()
 st,e:=state.Open(filepath.Join(dir,"state.sqlite"));if e!=nil{t.Fatal(e)};defer st.Close()
 raw,_,e:=st.IssueToken(ctx,time.Hour);if e!=nil{t.Fatal(e)}
 if e=st.RegisterOwnedBox(ctx,uid,testScopedProject,"p7-fixture",uid);e!=nil{t.Fatal(e)}
 svc:=&Service{Store:st,Native:native.Reader{Socket:socket,Project:testScopedProject},BuildVersion:"p7-probe",BuildCommit:"baseline",Listener:"127.0.0.1:18650"};ts:=httptest.NewServer(svc.Handler());defer ts.Close()
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p7",Version:"1"},nil);sess,e:=cli.Connect(ctx,&mcp.StreamableClientTransport{Endpoint:ts.URL+"/mcp",HTTPClient:&http.Client{Transport:bearerTransport{base:http.DefaultTransport,token:raw}},DisableStandaloneSSE:true,MaxRetries:-1},nil);if e!=nil{t.Fatal(e)};defer sess.Close()
 call:=func(name string,args map[string]any)*mcp.CallToolResult{r,e:=sess.CallTool(ctx,&mcp.CallToolParams{Name:name,Arguments:args});if e!=nil{t.Fatal(e)};return r}
 reset:=func(){mu.Lock();counts=map[string]int{};connections=0;mu.Unlock()}
 report:=func(label string,want int){mu.Lock();defer mu.Unlock();sum:=0;for _,n:=range counts{sum+=n};t.Logf("%s requests=%d connections=%d counts=%v",label,sum,connections,counts);if counts["GET /1.0/instances/p7-fixture"]!=want{t.Fatal("instance count")}}
 t.Logf("fixture native preflight: %+v",svc.Native.Read(ctx));report("preflight",0);if e=svc.Native.Strict(ctx);e!=nil{t.Fatal(e)}
 reset();start:=time.Now();r:=call("box_get",map[string]any{"box_id":uid});if r.IsError{t.Fatal(r)};rawResult,_:=json.Marshal(r.StructuredContent);if !strings.Contains(string(rawResult),uid){t.Fatal(string(rawResult))};want:=2;if os.Getenv("P7_CANDIDATE")=="1"{want=1};report("basic",want);t.Logf("basic structured bytes=%d elapsed=%s",len(rawResult),time.Since(start))
 reset();r=call("box_list",map[string]any{});if r.IsError{t.Fatal(r)};report("list one",1)
 reset();r=call("box_get",map[string]any{"box_id":uid,"view":"metrics"});if r.IsError{t.Fatal(r)};report("metrics",1)
 reset();r=call("box_get",map[string]any{"box_id":"b2c122c0-a9f4-4a2f-a63e-3982247e359f"});if !r.IsError{t.Fatal("missing accepted")};report("missing",0)
 reset();mu.Lock();wrong=true;mu.Unlock();r=call("box_get",map[string]any{"box_id":uid});if !r.IsError{t.Fatal("foreign native accepted")};report("replaced",1)

 mu.Lock();wrong=false;mu.Unlock()
 if e=st.RegisterOwnedBox(ctx,"b2c122c0-a9f4-4a2f-a63e-3982247e359a",testScopedProject,"p7-fixture2","b2c122c0-a9f4-4a2f-a63e-3982247e359a");e!=nil{t.Fatal(e)}
 reset();r=call("box_list",map[string]any{});if r.IsError{t.Fatal(r)}
 report("list two",1)
 mu.Lock();n:=0;for _,x:=range counts{n+=x};other:=counts["GET /1.0/instances/p7-fixture2"];mu.Unlock()
 expected:=20;if os.Getenv("P7_BATCH")=="1"{expected=11};if n!=expected||other!=1{t.Fatal(n,other,expected)}
 rawResult,_=json.Marshal(r.StructuredContent);t.Logf("list two structured bytes=%d",len(rawResult))
}

```

## basic.patch

```diff
diff --git a/internal/control/box_tools.go b/internal/control/box_tools.go
index dd93db3..8571234 100644
--- a/internal/control/box_tools.go
+++ b/internal/control/box_tools.go
@@ -464,7 +464,7 @@ func (s *Service) registerBoxTools(server *mcp.Server) {
            if in.Detail || in.View == "metrics" {
                return s.readDetailedBox(ctx, req, principal, in.BoxID, in.View == "metrics")
            }
-           box, err := s.readOwned(ctx, req, in.BoxID)
+           box, err := s.readOwnedLedgerFor(ctx, principal, in.BoxID)
            if err != nil {
                return nil, getBoxResult{}, err
            }

```

## list.patch

```diff
diff --git a/internal/control/box_tools.go b/internal/control/box_tools.go
index dd93db3..4648887 100644
--- a/internal/control/box_tools.go
+++ b/internal/control/box_tools.go
@@ -437,12 +437,13 @@ func (s *Service) registerBoxTools(server *mcp.Server) {
            if err != nil {
                return nil, listBoxesResult{}, err
            }
+           refs := make([]native.P7BoxRef, 0, len(records))
            for _, rec := range records {
-               status, _, e := s.Native.GetExactBox(ctx, rec.Name, rec.UUID)
-               if e != nil {
-                   return nil, listBoxesResult{}, e
-               }
-               out.Boxes = append(out.Boxes, status)
+               refs = append(refs, native.P7BoxRef{Name: rec.Name, UUID: rec.UUID})
+           }
+           out.Boxes, err = s.Native.P7List(ctx, refs)
+           if err != nil {
+               return nil, listBoxesResult{}, err
            }
            return privateReadReply(ctx, s, principal.TokenID, out)
        })

```

## pr208_p7_list.go

```go
package native

import "context"

type P7BoxRef struct{ Name, UUID string }

func (r Reader) P7List(ctx context.Context, refs []P7BoxRef) ([]BoxState, error) {
    out := make([]BoxState, 0, len(refs))
    if len(refs) == 0 {
        return out, nil
    }
    c, e := r.confined(ctx)
    if e != nil {
        return nil, e
    }
    for _, ref := range refs {
        if !safeName.MatchString(ref.Name) || ref.UUID == "" {
            return nil, ErrNotOwned
        }
        i, _, e := c.GetInstance(ref.Name)
        if e != nil {
            return nil, e
        }
        if i == nil || i.Name != ref.Name || i.Config["volatile.uuid"] != ref.UUID || (i.Project != "" && i.Project != r.Project) {
            return nil, ErrNotOwned
        }
        out = append(out, observedBoxState(r.Project, ref.Name, ref.UUID, i))
    }
    return out, nil
}

```
