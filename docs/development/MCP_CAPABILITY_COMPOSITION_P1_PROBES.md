# P1 exploratory Go probes

Research-only source used in isolated labs; not a product patch or an installed candidate. Native probe targets the disposable local nested daemon and fixture p1-guest.

## Control presence prototype

```go
package control
import(
 "bytes";"context";"encoding/json";"reflect";"strings";"testing"
 "github.com/google/jsonschema-go/jsonschema"
 "github.com/vanishs/boxweave/internal/native"
 "github.com/vanishs/boxweave/internal/state"
)
type p1Create struct {createBoxInput; Description *string `json:"description,omitempty"`}
type p1Update struct {updateBoxInput; Description *string `json:"description,omitempty"`}
type p1Stop struct {operateBoxInput; TimeoutSeconds *int `json:"timeout_seconds,omitempty"`}
type p1CreateIntent struct {state.ScopedCreateIntent; Description *string `json:"description,omitempty"`}
type p1Changes struct {native.InstanceChanges; Description *string `json:"Description,omitempty"`}
func TestPR208P1Presence(t *testing.T){
 for _,x:=range []struct{typ reflect.Type;key string}{{reflect.TypeFor[p1Create](),"description"},{reflect.TypeFor[p1Update](),"description"},{reflect.TypeFor[p1Stop](),"timeout_seconds"}}{s,e:=jsonschema.ForType(x.typ,nil);if e!=nil||s.Properties[x.key]==nil||s.Properties["idempotency_key"]==nil{t.Fatal(x,e)};t.Logf("%s schema includes %s and original key",x.typ,x.key)}
 for _,raw:=range []string{"{}","{\"description\":null}","{\"description\":\"\"}","{\"description\":\"demo\"}"}{var x p1Update;if e:=json.Unmarshal([]byte(raw),&x);e!=nil{t.Fatal(e)};if (raw=="{}"||strings.Contains(raw,"null"))!=(x.Description==nil){t.Fatal(raw)};t.Logf("update %s nil=%t",raw,x.Description==nil)}
 for _,raw:=range []string{"{}","{\"timeout_seconds\":0}","{\"timeout_seconds\":30}"}{var x p1Stop;if e:=json.Unmarshal([]byte(raw),&x);e!=nil{t.Fatal(e)};if (raw=="{}")!=(x.TimeoutSeconds==nil){t.Fatal(raw)};t.Logf("stop %s nil=%t",raw,x.TimeoutSeconds==nil)}
 base:=state.ScopedCreateIntent{Schema:2,Project:"user-1001",Bridge:"incusbr-1001",Name:"demo",CPU:1,MemoryMiB:1024,DiskGiB:10,Options:json.RawMessage("{}")}
 old,e:=safeJSON(base);if e!=nil{t.Fatal(e)};next,e:=safeJSON(p1CreateIntent{ScopedCreateIntent:base});if e!=nil||!bytes.Equal(old,next){t.Fatal("omitted create field changed canonical intent",e)}
 x:="";next,e=safeJSON(p1CreateIntent{ScopedCreateIntent:base,Description:&x});if e!=nil||bytes.Equal(old,next){t.Fatal("explicit empty lost",e)};var round p1CreateIntent;if json.Unmarshal(next,&round)!=nil||round.Description==nil||*round.Description!=""{t.Fatal("roundtrip")}
 x=strings.Repeat("<",512);payload,e:=safeJSON(p1CreateIntent{ScopedCreateIntent:base,Description:&x});if e!=nil{t.Fatal(e)};t.Logf("512 escaping bytes plus representative create intent: %d encoded bytes",len(payload))
 before,_:=safeJSON(native.InstanceChanges{});after,_:=safeJSON(p1Changes{});if !bytes.Equal(before,after){t.Fatal("omitted update field changed intent")}
 _=context.Background()
}
```

## Pinned SDK native probe

```go
package main
import("fmt";"time";incus "github.com/lxc/incus/v7/client";"github.com/lxc/incus/v7/shared/api")
func log(s string,e error){fmt.Printf("%s: %v\n",s,e)}
func wait(o incus.Operation,e error)error{if e!=nil{return e};return o.Wait()}
func ck(ok bool)error{if !ok{return fmt.Errorf("mismatch")};return nil}
func main(){
c,e:=incus.ConnectIncusUnix("/var/lib/incus/unix.socket",nil);if e!=nil{panic(e)}
s,_,e:=c.GetServer();if e!=nil{panic(e)};fmt.Println("server",s.Environment.ServerVersion)
for _,x:=range []string{"instance_get_full","snapshot_expiry_creation","image_compression_algorithm","instance_backup_root_only","instance_snapshot_disk_only_restore","custom_volume_refresh"}{fmt.Println(x,c.HasExtension(x))}
n:="p1-guest"
for _,d:=range []string{"P1 description",""}{i,t,e:=c.GetInstance(n);if e!=nil{panic(e)};p:=i.InstancePut;p.Description=d;e=wait(c.UpdateInstance(n,p,t));if e==nil{j,_,er:=c.GetInstance(n);e=er;if e==nil{e=ck(j.Description==d&&i.Config["volatile.uuid"]==j.Config["volatile.uuid"])}};log("description="+d,e)}
ps,e:=c.GetStoragePools();if e!=nil||len(ps)!=1{panic("pool")};p:=ps[0].Name;v:="p1-volume"
e=c.CreateStoragePoolVolume(p,api.StorageVolumesPost{Name:v,Type:"custom",ContentType:"filesystem",StorageVolumePut:api.StorageVolumePut{Description:"P1 volume",Config:api.ConfigMap{"size":"1GiB"}}});log("volume create",e)
if e==nil{a,t,e:=c.GetStoragePoolVolume(p,"custom",v);if e==nil{e=ck(a.Description=="P1 volume")};log("volume description",e);if e==nil{w:=a.StorageVolumePut;w.Description="";e=c.UpdateStoragePoolVolume(p,"custom",v,w,t);if e==nil{a,_,e=c.GetStoragePoolVolume(p,"custom",v);if e==nil{e=ck(a.Description=="")}};log("volume clear",e)}}
i,t,e:=c.GetInstance(n);if e!=nil{panic(e)};w:=i.InstancePut;w.Devices["p1-data"]=map[string]string{"type":"disk","pool":p,"source":v,"path":"/mnt/p1","readonly":"true"};e=wait(c.UpdateInstance(n,w,t));if e==nil{i,_,e=c.GetInstance(n);if e==nil{e=ck(i.Devices["p1-data"]["readonly"]=="true")}};log("readonly attachment config",e)
e=wait(c.UpdateInstanceState(n,api.InstanceStatePut{Action:"start",Timeout:30},""));log("start",e)
if e==nil{e=wait(c.UpdateInstanceState(n,api.InstanceStatePut{Action:"restart",Timeout:10},""));log("restart",e);e=wait(c.UpdateInstanceState(n,api.InstanceStatePut{Action:"stop",Timeout:5},""));log("stop 5",e)}
i,t,e=c.GetInstance(n);if e!=nil{panic(e)};fmt.Println("final state",i.Status);if i.Status!="Stopped"{return};w=i.InstancePut;delete(w.Devices,"p1-data");log("detach",wait(c.UpdateInstance(n,w,t)))
ex:=time.Now().UTC().Add(time.Hour).Truncate(time.Second)
e=wait(c.CreateInstanceSnapshot(n,api.InstanceSnapshotsPost{Name:"p1-snap",ExpiresAt:&ex}));if e==nil{a,_,er:=c.GetInstanceSnapshot(n,"p1-snap");e=er;if e==nil{e=ck(a.ExpiresAt.Equal(ex))}};log("snapshot expiry",e)
e=wait(c.CreateImage(api.ImagesPost{ImagePut:api.ImagePut{Properties:map[string]string{"description":"P1 image"},ExpiresAt:ex},Source:&api.ImagesPostSource{Type:"instance",Name:n},CompressionAlgorithm:"gzip"},nil));log("image publish",e)
if e==nil{a,e:=c.GetImages();if e==nil{for _,j:=range a{if j.Properties["description"]=="P1 image"{fmt.Println("image expiry",j.ExpiresAt,"expected",ex,"private",!j.Public)}}}}
}
```
