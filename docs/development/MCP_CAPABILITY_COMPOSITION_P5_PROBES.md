# P5 research-only Go prototypes

Baseline 2d2def5. Temporary Control patch restored after HTTP MCP test. Native observation is a controlled fixture, not a deployed Incus candidate.

## aggregate.patch

```diff
diff --git a/internal/control/box_tools.go b/internal/control/box_tools.go
index dd93db3..b0763e8 100644
--- a/internal/control/box_tools.go
+++ b/internal/control/box_tools.go
@@ -55,33 +55,38 @@ type boxIdentityInput struct {
 }

 type listBoxesInput struct {
-   Limit int    `json:"limit,omitempty"`
-   After string `json:"cursor,omitempty"`
+   BoxIDs []string `json:"box_ids,omitempty"`
+   View   string   `json:"view,omitempty"`
+   Limit  int      `json:"limit,omitempty"`
+   After  string   `json:"cursor,omitempty"`
 }

 type listBoxesResult struct {
+   Items      []p5Item          `json:"items,omitempty"`
    TrackingID string            `json:"tracking_id"`
    Boxes      []native.BoxState `json:"boxes"`
    NextCursor string            `json:"next_cursor,omitempty"`
 }

 type getBoxInput struct {
-   Cursor string `json:"cursor,omitempty"`
-   Limit  int    `json:"limit,omitempty"`
-   BoxID  string `json:"box_id"`
-   View   string `json:"view,omitempty" jsonschema:"metrics: scoped point sample; snapshots/backups: paginated managed root archive children. Omit for basic state."`
-   Detail bool   `json:"detail,omitempty" jsonschema:"Set true to include runtime State, Snapshots, and Backups; otherwise return basic instance information."`
+   Include []string `json:"include,omitempty"`
+   Cursor  string   `json:"cursor,omitempty"`
+   Limit   int      `json:"limit,omitempty"`
+   BoxID   string   `json:"box_id"`
+   View    string   `json:"view,omitempty" jsonschema:"metrics: scoped point sample; snapshots/backups: paginated managed root archive children. Omit for basic state."`
+   Detail  bool     `json:"detail,omitempty" jsonschema:"Set true to include runtime State, Snapshots, and Backups; otherwise return basic instance information."`
 }

 type getBoxResult struct {
-   ArchiveChildren []archiveChildView `json:"archive_children,omitempty"`
-   NextCursor      string             `json:"next_cursor,omitempty"`
-   TrackingID      string             `json:"tracking_id"`
-   Box             native.BoxState    `json:"box"`
-   InstanceFull    map[string]any     `json:"instance_full,omitempty"`
-   Metrics         map[string]any     `json:"metrics,omitempty"`
-   ObservedAt      *time.Time         `json:"observed_at,omitempty"`
-   Attention       attentionSnapshot  `json:"attention"`
+   Sections        map[string]p5Section `json:"sections,omitempty"`
+   ArchiveChildren []archiveChildView   `json:"archive_children,omitempty"`
+   NextCursor      string               `json:"next_cursor,omitempty"`
+   TrackingID      string               `json:"tracking_id"`
+   Box             native.BoxState      `json:"box"`
+   InstanceFull    map[string]any       `json:"instance_full,omitempty"`
+   Metrics         map[string]any       `json:"metrics,omitempty"`
+   ObservedAt      *time.Time           `json:"observed_at,omitempty"`
+   Attention       attentionSnapshot    `json:"attention"`
 }

 type operateBoxInput struct {
@@ -428,6 +433,12 @@ func (s *Service) registerBoxTools(server *mcp.Server) {
            if err != nil {
                return nil, listBoxesResult{}, err
            }
+           if len(in.BoxIDs) > 0 {
+               return s.p5Batch(ctx, principal, in)
+           }
+           if in.View != "" {
+               return nil, listBoxesResult{}, state.ErrInvalid
+           }
            records, next, err := s.Store.ListOwnedBoxes(ctx, principal.Layer, in.After, in.Limit)
            if err != nil {
                return nil, listBoxesResult{}, err
@@ -455,6 +466,9 @@ func (s *Service) registerBoxTools(server *mcp.Server) {
            if err != nil {
                return nil, getBoxResult{}, err
            }
+           if len(in.Include) > 0 {
+               return s.p5Aggregate(ctx, principal, in)
+           }
            if in.View == "snapshots" || in.View == "backups" {
                return s.readArchiveChildren(ctx, req, principal, in)
            }

```

## p5_aggregate.go

```go
package control
import("context";"time"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/native"
"github.com/vanishs/boxweave/internal/state")
var p5Full=func(ctx context.Context,s *Service,b state.OwnedBox)(native.BoxFullObservation,error){return s.Native.GetExactBoxFull(ctx,b.Name,b.UUID)}
type p5Section struct{
 Metrics map[string]any `json:"metrics,omitempty"`
 Activity *state.ActivityResult `json:"activity,omitempty"`
}
type p5Item struct{
 BoxID string `json:"box_id"`
 Status string `json:"status"`
 Box *native.BoxState `json:"box,omitempty"`
 Metrics map[string]any `json:"metrics,omitempty"`
 ObservedAt *time.Time `json:"observed_at,omitempty"`
}
func (s *Service) p5Observe(ctx context.Context,p RequestPrincipal,id string)(native.BoxFullObservation,error){
 b,e:=s.readOwnedLedgerFor(ctx,p,id);if e!=nil{return native.BoxFullObservation{},e}
 if p.Layer!=s.Native.Project||b.Incarnation==""{return native.BoxFullObservation{},native.ErrNotOwned}
 f,e:=p5Full(ctx,s,b);if e!=nil{return f,e}
 n,e:=s.readOwnedLedgerFor(ctx,p,id);if e!=nil{return native.BoxFullObservation{},e};if b!=n||f.Box.UUID!=b.UUID{return native.BoxFullObservation{},native.ErrNotOwned};return f,nil
}
func(s *Service) p5Aggregate(ctx context.Context,p RequestPrincipal,in getBoxInput)(*mcp.CallToolResult,getBoxResult,error){
 var o getBoxResult
 if in.Detail||in.View!=""||in.Cursor!=""||in.Limit!=0||len(in.Include)>2{return nil,o,state.ErrInvalid}
 seen:=map[string]bool{};for _,k:=range in.Include{if (k!="metrics"&&k!="operations")||seen[k]{return nil,o,state.ErrInvalid};seen[k]=true}
 f,e:=s.p5Observe(ctx,p,in.BoxID);if e!=nil{return nil,o,e};o.Box=f.Box;o.ObservedAt=&f.ObservedAt
 o.TrackingID,e=newTrackingID();if e!=nil{return nil,o,e};o.Attention=s.readAttention(ctx,p,in.BoxID);o.Sections=map[string]p5Section{}
 if seen["metrics"]{o.Sections["metrics"]=p5Section{Metrics:boxMetrics(f.InstanceFull)}}
 if seen["operations"]{a,e:=s.Store.ReadActivity(ctx,state.ActivityQuery{Layer:p.Layer,Requester:p.TokenID,View:"overview",BoxUUID:in.BoxID,Limit:5});if e!=nil{return nil,o,e};o.Sections["operations"]=p5Section{Activity:&a}}
 return privateReadReply(ctx,s,p.TokenID,o)
}
func(s *Service) p5Batch(ctx context.Context,p RequestPrincipal,in listBoxesInput)(*mcp.CallToolResult,listBoxesResult,error){
 var o listBoxesResult
 if len(in.BoxIDs)>8||in.After!=""||in.Limit!=0||in.View!="metrics"{return nil,o,state.ErrInvalid}
 seen:=map[string]bool{};for _,id:=range in.BoxIDs{if id==""||seen[id]{return nil,o,state.ErrInvalid};seen[id]=true}
 var e error;o.TrackingID,e=newTrackingID();if e!=nil{return nil,o,e};o.Boxes=[]native.BoxState{}
 for _,id:=range in.BoxIDs{item:=p5Item{BoxID:id,Status:"not_found_or_not_owned"};f,e:=s.p5Observe(ctx,p,id);if e==nil{item.Status="observed";item.Box=&f.Box;item.Metrics=boxMetrics(f.InstanceFull);item.ObservedAt=&f.ObservedAt}else if _,e:=s.readOwnedLedgerFor(ctx,p,id);e==nil{item.Status="unavailable"};o.Items=append(o.Items,item)}
 return privateReadReply(ctx,s,p.TokenID,o)
}

```

## pr208_p5_aggregate_test.go

```go
package control
import("context";"encoding/json";"net/http";"testing";"time";"strings"
"github.com/lxc/incus/v7/shared/api"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/native"
"github.com/vanishs/boxweave/internal/state")
func TestPR208P5Aggregate(t *testing.T){
 st,ts,raw,viewer:=fixture(t);ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 a,e:=st.VerifyToken(ctx,raw);if e!=nil{t.Fatal(e)}
 own:="b2c122c0-a9f4-4a2f-a63e-3982247e359e";bad:="b2c122c0-a9f4-4a2f-a63e-3982247e359f";foreign:="b2c122c0-a9f4-4a2f-a63e-3982247e359a";missing:="b2c122c0-a9f4-4a2f-a63e-3982247e359b"
 for i,x:=range []string{own,bad,foreign}{layer:=testScopedProject;if i==2{layer="user-1002"};if e=st.RegisterOwnedBox(ctx,x,layer,"p5-"+x,x);e!=nil{t.Fatal(e)}}
 r,e:=st.AdmitScoped(ctx,state.Admission{Layer:testScopedProject,ActorID:a.ActorID,TokenID:a.ID,Key:"p5-aggregate-fixture-0001",RequestID:"p5",Action:"box_exec",SafeIntent:[]byte("{}"),BoxUUID:own,Incarnation:own});if e!=nil{t.Fatal(e)}
 prev:=p5Full;defer func(){p5Full=prev}();calls:=0
 p5Full=func(_ context.Context,_ *Service,b state.OwnedBox)(native.BoxFullObservation,error){calls++;if b.UUID!=own{return native.BoxFullObservation{},native.ErrUnverified};return native.BoxFullObservation{Box:native.BoxState{UUID:b.UUID,Name:b.Name,NativeState:"Stopped"},ObservedAt:time.Now().UTC(),InstanceFull:&api.InstanceFull{Instance:api.Instance{InstancePut:api.InstancePut{Config:api.ConfigMap{"cloud-init.user-data":"fixture-secret"}},Status:"Stopped"},State:&api.InstanceState{Status:"Stopped"}}},nil}
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p5",Version:"1"},nil)
 sess,e:=cli.Connect(ctx,&mcp.StreamableClientTransport{Endpoint:ts.URL+"/mcp",HTTPClient:&http.Client{Transport:bearerTransport{base:http.DefaultTransport,token:viewer}},DisableStandaloneSSE:true,MaxRetries:-1},nil);if e!=nil{t.Fatal(e)};defer sess.Close()
 call:=func(name string,args map[string]any)*mcp.CallToolResult{r,e:=sess.CallTool(ctx,&mcp.CallToolParams{Name:name,Arguments:args});if e!=nil{t.Fatal(e)};return r}
 res:=call("box_get",map[string]any{"box_id":own,"include":[]string{"metrics","operations"}});if res.IsError{t.Fatal(res)}
 b,_:=json.Marshal(res.StructuredContent);if calls!=1||strings.Contains(string(b),"fixture-secret")||!strings.Contains(string(b),r.ID){t.Fatal(calls,string(b))}
 var o getBoxResult;if json.Unmarshal(b,&o)!=nil||o.Sections["operations"].Activity==nil||o.Sections["metrics"].Metrics["coverage"]!="PARTIAL"{t.Fatal(string(b))}
 t.Logf("aggregate one observation, native+SQLite sources, %d structured bytes",len(b))
 res=call("box_list",map[string]any{"box_ids":[]string{own,bad,foreign,missing},"view":"metrics"});if res.IsError{t.Fatal(res)}
 b,_=json.Marshal(res.StructuredContent);var out listBoxesResult;if json.Unmarshal(b,&out)!=nil||len(out.Items)!=4||calls!=3{t.Fatal(calls,string(b))}
 if out.Items[0].Status!="observed"||out.Items[1].Status!="unavailable"||out.Items[2].Status!=out.Items[3].Status||out.Items[2].Box!=nil||out.Items[3].Box!=nil{t.Fatal(string(b))}
 t.Logf("batch 4 items, 2 eligible observation attempts, foreign/missing indistinguishable, %d bytes",len(b))
 if !call("box_get",map[string]any{"box_id":own,"include":[]string{"metrics"},"view":"metrics"}).IsError||!call("box_get",map[string]any{"box_id":own,"include":[]string{"unknown"}}).IsError{t.Fatal("bad include")}
 tools,e:=sess.ListTools(ctx,nil);if e!=nil||len(tools.Tools)!=37{t.Fatal("inventory",e)}
}

```

## pr208_p5_filter_test.go

```go
package control
import("path";"strings";"testing";"github.com/vanishs/boxweave/internal/native")
func TestPR208P5FileFilter(t *testing.T){
 type row struct{rel string;m native.GuestFileMetadata}
 rows:=[]row{{"src/main.go",native.GuestFileMetadata{Type:"file",Size:16}},{"src/large.go",native.GuestFileMetadata{Type:"file",Size:8202}},{"vendor/lib.go",native.GuestFileMetadata{Type:"file",Size:21}},{"docs/readme.md",native.GuestFileMetadata{Type:"file",Size:27}},{"src/binary.bin",native.GuestFileMetadata{Type:"file",Size:3}}}
 eligible:=func(r row)bool{m,e:=path.Match("*.go",path.Base(r.rel));return e==nil&&m&&!strings.HasPrefix(r.rel,"vendor/")&&r.m.Type=="file"&&r.m.Size<=1024}
 count,bytes:=0,int64(0);for _,r:=range rows{if eligible(r){count++;bytes+=r.m.Size}}
 if count!=1||bytes!=16{t.Fatal(count,bytes)}
 w:=fileWalk{limit:1,rows:[]workflowMap{}}
 if !w.appendRow(workflowMap{"path":"src/main.go"},nil)||w.appendRow(workflowMap{"path":"src/extra.go"},nil){t.Fatal("budget")}
 out:=workflowMap{};w.finish(out,"matches")
 if out["complete"]!=false||out["incomplete_reason"]!="result_budget"{t.Fatal(out)}
 t.Logf("metadata filter selected %d file, %d candidate bytes, actual walker result budget preserved",count,bytes)
}

```
