# P2 exploratory Go projections

Research-only probes on exact baseline; neither is a product patch. The synthetic wire probe uses a temporary in-memory SDK tool, not an additional product Tool.

## Projection and numeric semantics

```go
package control
import("encoding/json";"strings";"testing";"time";"fmt"
"github.com/lxc/incus/v7/shared/api")
type p2Summary struct {
 Architecture string `json:"architecture"`
 Description string `json:"description"`
 StatusCode api.StatusCode `json:"status_code"`
 CreatedAt *time.Time `json:"created_at"`
 LastUsedAt *time.Time `json:"last_used_at"`
}
func p2Time(t time.Time)*time.Time{if t.IsZero()||t.Equal(time.Unix(0,0)){return nil};return &t}
func p2Project(i api.Instance)p2Summary{return p2Summary{i.Architecture,i.Description,i.StatusCode,p2Time(i.CreatedAt),p2Time(i.LastUsedAt)}}
func TestPR208P2Projection(t *testing.T){
 now:=time.Date(2026,12,1,0,0,0,0,time.UTC)
 f:=&api.InstanceFull{Instance:api.Instance{InstancePut:api.InstancePut{Architecture:"x86_64",Config:api.ConfigMap{"cloud-init.user-data":strings.Repeat("synthetic-secret",400)}},Status:"Running",StatusCode:103,CreatedAt:now,LastUsedAt:time.Unix(0,0)},State:&api.InstanceState{Status:"Running",Pid:42,Processes:0}}
 f.State.CPU.Usage=9007199254740993
 f.State.Disk=map[string]api.InstanceStateDisk{"root":{Usage:-1,Total:4096}}
 f.State.Network=map[string]api.InstanceStateNetwork{}
 for i:=0;i<65;i++{f.State.Network[fmt.Sprintf("nic%02d",i)]=api.InstanceStateNetwork{HostName:"host-private",Hwaddr:"synthetic-mac"}}
 full,e:=nativeFullJSON(f);if e!=nil{t.Fatal(e)}
 raw,_:=json.Marshal(full);p:=p2Project(f.Instance);short,_:=json.Marshal(p)
 if !strings.Contains(string(raw),"9007199254740993")||!strings.Contains(string(raw),"synthetic-secret"){t.Fatal("native detail fidelity")}
 if p.LastUsedAt!=nil||p.CreatedAt==nil||!strings.Contains(string(short),"\"description\":\"\"")||strings.Contains(string(short),"synthetic-secret"){t.Fatal("projection semantics")}
 met:=boxMetrics(f);b,_:=json.Marshal(met)
 if met["network_entries_truncated"]!=true||len(met["network_counters"].(map[string]any))!=64||strings.Contains(string(b),"host-private")||strings.Contains(string(b),"synthetic-mac")||strings.Contains(string(b),"\"pid\""){t.Fatal("metrics bounds/scope")}
 if !strings.Contains(string(b),"9007199254740993")||!strings.Contains(string(b),"\"usage_bytes\":0"){t.Fatal("metrics numeric value")}
 t.Logf("synthetic full=%d summary=%d metrics=%d",len(raw),len(short),len(b))
 f.State.Status="Stopped";m:=boxMetrics(f);if m["cpu"]!=nil||m["memory"]!=nil||m["coverage"]!="PARTIAL"{t.Fatal("stopped")}
 f.State=nil;if boxMetrics(f)["coverage"]!="UNAVAILABLE"{t.Fatal("nil state")}
 v:=api.StorageVolumeStateUsage{Used:0,Total:1073741824};vb,_:=json.Marshal(v);if strings.Contains(string(vb),"\"used\""){t.Fatal("upstream omitempty changed")};t.Logf("native volume SDK zero serialization=%s",vb)
}
```

## Optional typed output wire shape

```go
package control
import("context";"encoding/json";"strings";"testing";"time"
"github.com/lxc/incus/v7/shared/api"
"github.com/modelcontextprotocol/go-sdk/mcp"
"github.com/vanishs/boxweave/internal/native")
func TestPR208P2OptionalWire(t *testing.T){
 p:=p2Project(api.Instance{InstancePut:api.InstancePut{Architecture:"x86_64"},StatusCode:102})
 srv:=mcp.NewServer(&mcp.Implementation{Name:"p2-test",Version:"1"},nil)
 type out struct{Box native.BoxState `json:"box"`;Summary *p2Summary `json:"summary,omitempty"`}
 addStrictTool(srv,&mcp.Tool{Name:"p2_probe"},func(_ context.Context,_ *mcp.CallToolRequest,in struct{Detail bool `json:"detail,omitempty"`})(*mcp.CallToolResult,out,error){o:=out{Box:native.BoxState{Name:"fixture"}};if in.Detail{o.Summary=&p};return &mcp.CallToolResult{},o,nil})
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();ct,st:=mcp.NewInMemoryTransports();ss,e:=srv.Connect(ctx,st,nil);if e!=nil{t.Fatal(e)};defer ss.Close()
 cli:=mcp.NewClient(&mcp.Implementation{Name:"p2-client",Version:"1"},nil);cs,e:=cli.Connect(ctx,ct,nil);if e!=nil{t.Fatal(e)};defer cs.Close()
 for _,d:=range []bool{false,true}{r,e:=cs.CallTool(ctx,&mcp.CallToolParams{Name:"p2_probe",Arguments:map[string]any{"detail":d}});if e!=nil||r==nil||r.IsError{t.Fatal(d,e,r)};j,_:=json.Marshal(r.StructuredContent);if strings.Contains(string(j),"\"summary\"")!=d{t.Fatal(string(j))};if d&&!strings.Contains(string(j),"\"last_used_at\":null"){t.Fatal(string(j))};t.Logf("SDK structured detail=%t bytes=%d",d,len(j))}
}
```
