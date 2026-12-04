# P3 exploratory prototypes

Research only. Temporary patches applied independently to baseline 2d2def5 and restored after tests. Fixtures use real SQLite and MCP HTTP, no native daemon.


## filter.patch

```diff
diff --git a/internal/control/operation_tools.go b/internal/control/operation_tools.go
index 79b80aa..45a8e51 100644
--- a/internal/control/operation_tools.go
+++ b/internal/control/operation_tools.go
@@ -74,15 +74,18 @@ type operationGetResult struct {
 }

 type operationListInput struct {
-   WorkRef  string `json:"work_ref,omitempty"`
-   AgentRef string `json:"agent_ref,omitempty"`
-   ActorID  string `json:"actor_id,omitempty"`
-   Action   string `json:"action,omitempty"`
-   State    string `json:"state,omitempty"`
-   SinceNS  int64  `json:"since_ns,omitempty"`
-   UntilNS  int64  `json:"until_ns,omitempty"`
-   Limit    int    `json:"limit,omitempty"`
-   Cursor   string `json:"cursor,omitempty"`
+   BoxID        string `json:"box_id,omitempty"`
+   ResourceType string `json:"resource_type,omitempty"`
+   ResourceID   string `json:"resource_id,omitempty"`
+   WorkRef      string `json:"work_ref,omitempty"`
+   AgentRef     string `json:"agent_ref,omitempty"`
+   ActorID      string `json:"actor_id,omitempty"`
+   Action       string `json:"action,omitempty"`
+   State        string `json:"state,omitempty"`
+   SinceNS      int64  `json:"since_ns,omitempty"`
+   UntilNS      int64  `json:"until_ns,omitempty"`
+   Limit        int    `json:"limit,omitempty"`
+   Cursor       string `json:"cursor,omitempty"`
 }

 type operationListResult struct {
@@ -192,7 +195,7 @@ func (s *Service) registerOperationReadTools(server *mcp.Server) {
        }
        page, err := s.Store.ListOperations(ctx, state.OperationQuery{
            Layer: principal.Layer, Requester: principal.ActorID, ActorID: in.ActorID,
-           WorkRef: in.WorkRef, AgentRef: in.AgentRef,
+           WorkRef: in.WorkRef, AgentRef: in.AgentRef, BoxID: in.BoxID, ResourceType: in.ResourceType, ResourceID: in.ResourceID,
            Action: in.Action, State: in.State, SinceNS: in.SinceNS,
            UntilNS: in.UntilNS, Limit: in.Limit, Cursor: in.Cursor,
        })
diff --git a/internal/state/operation_query.go b/internal/state/operation_query.go
index 05829c3..74f2675 100644
--- a/internal/state/operation_query.go
+++ b/internal/state/operation_query.go
@@ -60,17 +60,20 @@ func nextAction(status, action, id string) NextAction {
 // OperationQuery is always authorized BEFORE optional label filters are
 // applied. A caller-provided Agent/work label can never expand visibility.
 type OperationQuery struct {
-   Layer     string
-   Requester string
-   ActorID   string
-   WorkRef   string
-   AgentRef  string
-   Action    string
-   State     string
-   SinceNS   int64
-   UntilNS   int64
-   Limit     int
-   Cursor    string
+   BoxID        string
+   ResourceType string
+   ResourceID   string
+   Layer        string
+   Requester    string
+   ActorID      string
+   WorkRef      string
+   AgentRef     string
+   Action       string
+   State        string
+   SinceNS      int64
+   UntilNS      int64
+   Limit        int
+   Cursor       string
 }

 type OperationPage struct {
@@ -118,6 +121,12 @@ func (q OperationQuery) normalize() (OperationQuery, error) {
    if q.ActorID != "" && !validHexID(q.ActorID) {
        return q, ErrInvalid
    }
+   if q.BoxID != "" && !validActivityBoxID(q.BoxID) {
+       return q, ErrInvalid
+   }
+   if (q.ResourceType == "") != (q.ResourceID == "") || q.ResourceType != "" && (q.ResourceType != "volume" || !validHexID(q.ResourceID)) {
+       return q, ErrInvalid
+   }
    if q.Limit == 0 {
        q.Limit = 20
    }
@@ -165,6 +174,15 @@ func (s *Store) ListOperations(ctx context.Context, query OperationQuery) (Opera
    var args []any
    parts := []string{"layer=?"}
    args = append(args, q.Layer)
+   if q.BoxID != "" {
+       parts = append(parts, "(box_uuid=? OR EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=operations.id AND c.layer=operations.layer AND c.resource_key=?))")
+       args = append(args, q.BoxID, "box:"+q.BoxID)
+   }
+   if q.ResourceType == "volume" {
+       parts = append(parts, "((id=? AND action IN ('volume_create','volume_copy') AND state='SUCCEEDED') OR resource_key=? OR EXISTS(SELECT 1 FROM operation_resource_claims c WHERE c.operation_id=operations.id AND c.layer=operations.layer AND c.resource_key=?))")
+       args = append(args, q.ResourceID, "volume:"+q.ResourceID, "volume:"+q.ResourceID)
+   }
+
    if q.ActorID != "" {
        parts = append(parts, "actor_id=?")
        args = append(args, q.ActorID)

```

## pr208_p3_filter_test.go

```go
package control
import("context";"encoding/json";"net/http";"testing";"time"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/state")
func TestPR208P3Filter(t *testing.T){
 st,ts,raw,viewer:=fixture(t);ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 a,e:=st.VerifyToken(ctx,raw);if e!=nil{t.Fatal(e)}
 box:="b2c122c0-a9f4-4a2f-a63e-3982247e359e";v:="0123456789abcdef0123456789abcdef"
 admit:=func(k,layer,b,claim string)state.Receipt{r,e:=st.AdmitScoped(ctx,state.Admission{Layer:layer,ActorID:a.ID,TokenID:a.ID,Key:k,RequestID:k,Action:"p3_fixture",SafeIntent:[]byte("{}"),BoxUUID:b,Incarnation:b,ResourceKey:claim});if e!=nil{t.Fatal(e)};return r}
 first:=admit("p3-filter-original-0001",testScopedProject,box,"volume:"+v)
 if e=st.CancelQueued(ctx,testScopedProject,first.ID);e!=nil{t.Fatal(e)}
 second:=admit("p3-filter-original-0002",testScopedProject,"","box:"+box)
 _=admit("p3-filter-foreign-0003","user-1002",box,"volume:"+v)
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p3",Version:"1"},nil)
 sess,e:=cli.Connect(ctx,&mcp.StreamableClientTransport{Endpoint:ts.URL+"/mcp",HTTPClient:&http.Client{Transport:bearerTransport{base:http.DefaultTransport,token:viewer}},DisableStandaloneSSE:true,MaxRetries:-1},nil);if e!=nil{t.Fatal(e)};defer sess.Close()
 call:=func(args map[string]any) *mcp.CallToolResult{r,e:=sess.CallTool(ctx,&mcp.CallToolParams{Name:"operation_list",Arguments:args});if e!=nil{t.Fatal(e)};return r}
 page:=func(args map[string]any)state.OperationPage{r:=call(args);if r.IsError{t.Fatal(r)};b,_:=json.Marshal(r.StructuredContent);var x struct{Page state.OperationPage};if e=json.Unmarshal(b,&x);e!=nil{t.Fatal(e)};return x.Page}
 p:=page(map[string]any{"box_id":box,"limit":1});if len(p.Operations)!=1||p.NextCursor==""||p.Operations[0].ID!=first.ID{t.Fatal(p)}
 q:=page(map[string]any{"box_id":box,"limit":1,"cursor":p.NextCursor});if len(q.Operations)!=1||q.NextCursor!=""||q.Operations[0].ID!=second.ID{t.Fatal(q)}
 if !call(map[string]any{"box_id":box,"limit":1,"cursor":p.NextCursor,"resource_type":"volume","resource_id":v}).IsError{t.Fatal("cursor scope")}
 z:=page(map[string]any{"resource_type":"volume","resource_id":v});if len(z.Operations)!=1||z.Operations[0].ID!=first.ID{t.Fatal(z)}
 t.Log("box=2 direct/claim, volume=1; same-layer viewer; foreign excluded; changed filter cursor denied")
}

```

## batch.patch

```diff
diff --git a/internal/control/operation_tools.go b/internal/control/operation_tools.go
index 79b80aa..22af09c 100644
--- a/internal/control/operation_tools.go
+++ b/internal/control/operation_tools.go
@@ -56,11 +56,18 @@ func validPrincipalID(id string) bool {
 }

 type operationGetInput struct {
-   OperationID string `json:"operation_id"`
-   WaitMS      int    `json:"wait_ms,omitempty"`
+   OperationID  string   `json:"operation_id,omitempty"`
+   OperationIDs []string `json:"operation_ids,omitempty"`
+   WaitMS       int      `json:"wait_ms,omitempty"`
 }

+type p3BatchItem struct {
+   ID      string         `json:"operation_id"`
+   Receipt *state.Receipt `json:"receipt,omitempty"`
+   Status  string         `json:"status"`
+}
 type operationGetResult struct {
+   Batch                   []p3BatchItem            `json:"batch,omitempty"`
    TransferProgress        *state.TransferProgress  `json:"transfer_progress,omitempty"`
    TransferProgressError   string                   `json:"transfer_progress_error,omitempty"`
    TrackingID              string                   `json:"tracking_id"`
@@ -115,6 +122,33 @@ func (s *Service) registerOperationReadTools(server *mcp.Server) {
        if err != nil {
            return nil, operationGetResult{}, errors.New("TRACKING_UNAVAILABLE")
        }
+       if len(in.OperationIDs) > 0 {
+           if in.OperationID != "" || in.WaitMS != 0 || len(in.OperationIDs) > 8 {
+               return nil, operationGetResult{}, state.ErrInvalid
+           }
+           seen := map[string]bool{}
+           items := make([]p3BatchItem, 0, len(in.OperationIDs))
+           for _, id := range in.OperationIDs {
+               if !validPrincipalID(id) || seen[id] {
+                   return nil, operationGetResult{}, state.ErrInvalid
+               }
+               seen[id] = true
+               got, e := s.Store.GetScopedOperation(ctx, principal.Layer, principal.ActorID, id)
+               if errors.Is(e, state.ErrNotFound) {
+                   items = append(items, p3BatchItem{ID: id, Status: "not_found_or_not_owned"})
+                   continue
+               }
+               if e != nil {
+                   return nil, operationGetResult{}, e
+               }
+               got = withResourceIDs(got)
+               items = append(items, p3BatchItem{ID: id, Receipt: &got, Status: "observed"})
+           }
+           if e := s.Store.RequireActiveTokenID(ctx, principal.TokenID); e != nil {
+               return nil, operationGetResult{}, e
+           }
+           return &mcp.CallToolResult{}, operationGetResult{TrackingID: tracking, Version: s.BuildVersion, Commit: s.BuildCommit, Batch: items}, nil
+       }
        var result state.Receipt
        deadline := time.Now().Add(time.Duration(in.WaitMS) * time.Millisecond)
        for {

```

## pr208_p3_batch_test.go

```go
package control
import("context";"encoding/json";"net/http";"testing";"time"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/state")
func TestPR208P3Batch(t *testing.T){
 st,ts,raw,viewer:=fixture(t);ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 a,e:=st.VerifyToken(ctx,raw);if e!=nil{t.Fatal(e)}
 admit:=func(k,layer string)string{r,e:=st.AdmitScoped(ctx,state.Admission{Layer:layer,ActorID:a.ID,TokenID:a.ID,Key:k,RequestID:k,Action:"box_exec",SafeIntent:[]byte("{}")});if e!=nil{t.Fatal(e)};return r.ID}
 ids:=[]string{admit("p3-batch-original-0001",testScopedProject),admit("p3-batch-original-0002","user-1002"),admit("p3-batch-original-0003",testScopedProject),"0123456789abcdef0123456789abcdef"}
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p3",Version:"1"},nil);sess,e:=cli.Connect(ctx,&mcp.StreamableClientTransport{Endpoint:ts.URL+"/mcp",HTTPClient:&http.Client{Transport:bearerTransport{base:http.DefaultTransport,token:viewer}},DisableStandaloneSSE:true,MaxRetries:-1},nil);if e!=nil{t.Fatal(e)};defer sess.Close()
 call:=func(args map[string]any)*mcp.CallToolResult{r,e:=sess.CallTool(ctx,&mcp.CallToolParams{Name:"operation_get",Arguments:args});if e!=nil{t.Fatal(e)};return r}
 r:=call(map[string]any{"operation_ids":ids});if r.IsError{t.Fatal(r)};b,_:=json.Marshal(r.StructuredContent);var out operationGetResult;if json.Unmarshal(b,&out)!=nil||len(out.Batch)!=4{t.Fatal(string(b))}
 for i,item:=range out.Batch{if item.ID!=ids[i]||(item.Receipt!=nil)!=(i==0||i==2){t.Fatal(item)}}
 if out.Batch[1].Status!=out.Batch[3].Status{t.Fatal("foreign distinction")}
 if !call(map[string]any{"operation_ids":[]string{ids[0],ids[0]}}).IsError||!call(map[string]any{"operation_ids":ids,"wait_ms":1}).IsError{t.Fatal("bad batch accepted")}
 if call(map[string]any{"operation_id":ids[0]}).IsError{t.Fatal("legacy single read")}
 t.Logf("one real HTTP MCP call, four requested items, two observed/two missing, %d JSON bytes",len(b))
}

```

## pr208_p3_stream_test.go

```go
package control
import("bytes";"context";"encoding/json";"net/http";"testing";"time";"io"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/state")
func TestPR208P3Streams(t *testing.T){
 st,ts,raw,_:=fixture(t);ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 a,e:=st.VerifyToken(ctx,raw);if e!=nil{t.Fatal(e)}
 box:="b2c122c0-a9f4-4a2f-a63e-3982247e359e"
 r,e:=st.AdmitScoped(ctx,state.Admission{Layer:testScopedProject,ActorID:a.ID,TokenID:a.ID,Key:"pr208-p3-stream-original-01",RequestID:"p3",Action:"box_exec",BoxUUID:box,Incarnation:box,SafeIntent:[]byte("{}")});if e!=nil{t.Fatal(e)}
 p:="/1.0/instances/removed/logs/exec-output/exec_11111111-2222-3333-4444-555555555555."
 exit:=7;if e=st.SaveExecOutput(ctx,r.ID,p+"stdout",p+"stderr",&exit);e!=nil{t.Fatal(e)}
 svc:=&Service{Store:st}
 for _,s:=range []string{"stdout","stderr"}{
 b:=[]byte("abcÃ©XYZ");if s=="stderr"{b=[]byte{0xff,0,1}}
 read:=func(_ context.Context,_ string,o,n int64)([]byte,bool,error){if o>=int64(len(b)){return nil,true,nil};end:=min(o+n,int64(len(b)));return b[o:end],end==int64(len(b)),nil}
 if e=svc.captureExecStream(ctx,r.ID,s,p+s,read);e!=nil{t.Fatal(e)}
 }
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p3",Version:"1"},nil);sess,e:=cli.Connect(ctx,&mcp.StreamableClientTransport{Endpoint:ts.URL+"/mcp",HTTPClient:&http.Client{Transport:bearerTransport{base:http.DefaultTransport,token:raw}},DisableStandaloneSSE:true,MaxRetries:-1},nil);if e!=nil{t.Fatal(e)};defer sess.Close()
 call:=func(args map[string]any)*mcp.CallToolResult{r,e:=sess.CallTool(ctx,&mcp.CallToolParams{Name:"operation_output_get",Arguments:args});if e!=nil{t.Fatal(e)};return r}
 if !call(map[string]any{"operation_id":r.ID}).IsError{t.Fatal("missing stream accepted")}
 for _,s:=range []string{"stdout","stderr"}{
 got:=call(map[string]any{"operation_id":r.ID,"stream":s,"format":"text","limit":4});if got.IsError{t.Fatal(got)}
 b,_:=json.Marshal(got.StructuredContent);var out operationOutputResult;if json.Unmarshal(b,&out)!=nil||out.ExitCode==nil||*out.ExitCode!=7||out.CommandSuccess==nil||*out.CommandSuccess{t.Fatal(string(b))}
 if out.Format!="base64"||out.FormatFallback!="PAGE_NOT_VALID_UTF8"{t.Fatal(string(b))}
 t.Logf("stream=%s next_offset=%d ended=%t fallback=%s",s,out.NextOffset,out.Ended,out.FormatFallback)
 }
 // Bounded last-N observed bytes: stream scan with cap, not arbitrary seek.
 data:=[]byte("0123456789");scan:=func(max,n int)([]byte,bool){b,e:=io.ReadAll(io.LimitReader(bytes.NewReader(data),int64(max+1)));if e!=nil{t.Fatal(e)};complete:=len(b)<=max;if !complete{b=b[:max]};return b[maxInt(0,len(b)-n):],complete}
 b,ok:=scan(10,3);if string(b)!="789"||!ok{t.Fatal(b,ok)}
 b,ok=scan(6,3);if string(b)!="345"||ok{t.Fatal(b,ok)}
 t.Log("tail complete=789; bounded prefix tail=345, not end-of-stream")
}
func maxInt(a,b int)int{if a>b{return a};return b}

```
