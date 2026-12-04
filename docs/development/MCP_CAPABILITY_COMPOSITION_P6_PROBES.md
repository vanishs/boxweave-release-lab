# P6 research-only stream and file probes

Baseline 2d2def5. Temporary stream limit patch and build-tagged bridge were used solely in local Go experiments and restored. No product API or authorization change.

## stream.patch

```diff
diff --git a/internal/native/file_transfer_stream.go b/internal/native/file_transfer_stream.go
index 2c6ddcb..8a198fd 100644
--- a/internal/native/file_transfer_stream.go
+++ b/internal/native/file_transfer_stream.go
@@ -18,8 +18,11 @@ type GuestTransferObservation struct {

 // Explicit loop prevents remote ReaderFrom/WriterTo from bypassing bounds.
 func transferObserved(ctx context.Context, dst io.Writer, src io.Reader, size int64) (GuestTransferObservation, error) {
+   return transferObservedLimit(ctx, dst, src, size, MaxGuestTransferBytes)
+}
+func transferObservedLimit(ctx context.Context, dst io.Writer, src io.Reader, size, limit int64) (GuestTransferObservation, error) {
    var out GuestTransferObservation
-   if size < 0 || size > MaxGuestTransferBytes {
+   if size < 0 || limit < 0 || size > limit {
        return out, ErrNativeUnsupported
    }
    h := sha256.New()

```

## stage_bridge.go

```go
//go:build pr208p6

package state

import("context";"io";"os";"path/filepath";"strings")
// Research-only bridge. No new admission, resource or authorization API.
func PR208StageProbe(ctx context.Context,dir string,size int64,hash string,produce func(io.Writer)(int64,error))(*os.File,error){
 root,e:=openPrivateStageDirectory(filepath.Join(dir,"private"),true);if e!=nil{return nil,e};defer root.Close()
 id:=strings.Repeat("a",32)
 identity,e:=createPrivateStage(root,id);if e!=nil{return nil,e}
 f,e:=openTransferStage(root,id,identity,os.O_RDWR);if e!=nil{return nil,e};defer f.Close()
 w:=&boundedArchiveWriter{ctx:ctx,f:f}
 n,e:=produce(w);if e!=nil{return nil,e};if n!=size||w.n!=size{return nil,ErrState}
 if e=f.Sync();e!=nil{return nil,e}
 return verifyPrivateStage(ctx,root,id,identity,size,hash,ArtifactMaxBytes)
}

```

## stream_probe_test.go

```go
//go:build pr208p6

package native
import("context";"crypto/sha256";"fmt";"io";"net";"os";"path/filepath";"testing";"errors";"runtime";"github.com/pkg/sftp";"github.com/vanishs/boxweave/internal/state")
func TestPR208P6StageStream(t *testing.T){
 ctx:=context.Background();dir:=t.TempDir()
 const n int64=8<<20
 srcPath:=filepath.Join(dir,"source");f,e:=os.Create(srcPath);if e!=nil{t.Fatal(e)}
 h:=sha256.New();_,e=transferObserved(ctx,io.MultiWriter(f,h),&transferSizedReader{guestStreamBuffer,n},n);f.Close();if e!=nil{t.Fatal(e)}
 hash:=fmt.Sprintf("%x",h.Sum(nil))
 a,b:=net.Pipe();srv,e:=sftp.NewServer(a);if e!=nil{t.Fatal(e)}
 done:=make(chan struct{});go func(){defer close(done);defer srv.Close();_ = srv.Serve()}();defer func(){a.Close();b.Close();<-done}()
 c,e:=sftp.NewClientPipe(b,b);if e!=nil{t.Fatal(e)};defer c.Close()
 rf,e:=c.Open(srcPath);if e!=nil{t.Fatal(e)};defer rf.Close()
 stage,e:=state.PR208StageProbe(ctx,dir,n,hash,func(w io.Writer)(int64,error){o,e:=transferObserved(ctx,w,rf,n);return o.Bytes,e});if e!=nil{t.Fatal(e)};defer stage.Close()
 verify:=func()error{return nil};dst:=filepath.Join(dir,"destination")
 o,e:=publishGuestObserved(ctx,c,dst,n,stage,hash,verify,verify,verify);if e!=nil||o.SHA256!=hash||o.Bytes!=n{t.Fatal(o,e)}
 g,e:=os.Open(dst);if e!=nil{t.Fatal(e)};defer g.Close();h.Reset();got,e:=io.Copy(h,g);if e!=nil||got!=n||fmt.Sprintf("%x",h.Sum(nil))!=hash{t.Fatal("digest")}
 t.Logf("actual SFTP pipe + private stage + exclusive publish/readback: %d bytes SHA256 %s",n,hash)
}
func TestPR208P6ExplicitStreamBudget(t *testing.T){
 ctx:=context.Background();const n int64=96<<20
 h:=sha256.New();zero:=&transferSizedReader{guestStreamBuffer,n};if _,e:=io.CopyBuffer(h,zero,make([]byte,guestStreamBuffer));e!=nil{t.Fatal(e)}
 hash:=fmt.Sprintf("%x",h.Sum(nil));var before,after runtime.MemStats
 runtime.GC();runtime.ReadMemStats(&before)
 f,e:=state.PR208StageProbe(ctx,t.TempDir(),n,hash,func(w io.Writer)(int64,error){o,e:=transferObservedLimit(ctx,w,&transferSizedReader{guestStreamBuffer,n},n,n);return o.Bytes,e})
 runtime.ReadMemStats(&after);if e!=nil{t.Fatal(e)};f.Close()
 t.Logf("96 MiB stage and full digest verification; Go TotalAlloc delta=%d bytes",after.TotalAlloc-before.TotalAlloc)
 if _,e=transferObserved(ctx,io.Discard,&transferSizedReader{guestStreamBuffer,n},n);!errors.Is(e,ErrNativeUnsupported){t.Fatal("legacy bound",e)}
 if _,e=transferObservedLimit(ctx,io.Discard,&transferSizedReader{guestStreamBuffer,n},n,n-1);!errors.Is(e,ErrNativeUnsupported){t.Fatal("explicit bound",e)}
 if _,e=state.PR208StageProbe(ctx,t.TempDir(),3,hash,func(w io.Writer)(int64,error){o,e:=transferObservedLimit(ctx,w,&transferSizedReader{guestStreamBuffer,3},3,3);return o.Bytes,e});e==nil{t.Fatal("bad digest sealed")}
 c,cancel:=context.WithCancel(ctx);cancel();if _,e=transferObservedLimit(c,io.Discard,&transferSizedReader{guestStreamBuffer,3},3,3);!errors.Is(e,context.Canceled){t.Fatal(e)}
}

```

## pr208_p6_text_test.go

```go
package control
import("encoding/base64";"reflect";"strings";"testing";"unicode/utf8";"github.com/vanishs/boxweave/internal/native";"github.com/vanishs/boxweave/internal/state")
func TestPR208P6TextIntent(t *testing.T){
 convert:=func(text,b64 *string)(string,error){
 if text!=nil&&b64!=nil{return "",state.ErrInvalid}
 if text!=nil {if !utf8.ValidString(*text)||len(*text)>native.MaxGuestFileBytes{return "",state.ErrInvalid};return base64.StdEncoding.EncodeToString([]byte(*text)),nil}
 if b64!=nil{return *b64,nil};return "",nil
 }
 for _,s:=range []string{"","P6 unicode: \u4e2d\u6587\n","x\x00y"}{
  got,e:=convert(&s,nil);if e!=nil{t.Fatal(e)}
  a,b,e:=prepareFileBatch([]fileApplyItem{{Mode:"create",Path:"/tmp/p6",ContentBase64:got}});if e!=nil{t.Fatal(e)}
  c,d,e:=prepareFileBatch([]fileApplyItem{{Mode:"create",Path:"/tmp/p6",ContentBase64:base64.StdEncoding.EncodeToString([]byte(s))}})
  if e!=nil||!reflect.DeepEqual(a,c)||!reflect.DeepEqual(b,d)||a[0].Bytes!=len(s){t.Fatal(a,c,e)}
 }
 s:="";if _,e:=convert(&s,&s);e==nil{t.Fatal("ambiguous presence")}
 large:=strings.Repeat("\u4e2d",native.MaxGuestFileBytes/3+1);if _,e:=convert(&large,nil);e==nil{t.Fatal("byte cap")}
 t.Log("text and base64 produce identical existing batch digest/intent, explicit empty supported, conflicting inputs and oversized UTF-8 refused")
}

```

## pr208_p6_metadata_test.go

```go
package native
import("net";"os";"path/filepath";"testing";"github.com/pkg/sftp")
func TestPR208P6HandleMetadata(t *testing.T){
 dir:=t.TempDir();a,b:=net.Pipe();srv,e:=sftp.NewServer(a);if e!=nil{t.Fatal(e)}
 done:=make(chan struct{});go func(){defer close(done);defer srv.Close();_ = srv.Serve()}();defer func(){a.Close();b.Close();<-done}()
 c,e:=sftp.NewClientPipe(b,b);if e!=nil{t.Fatal(e)};defer c.Close()
 p:=filepath.Join(dir,"metadata");f,e:=c.OpenFile(p,os.O_WRONLY|os.O_CREATE|os.O_EXCL);if e!=nil{t.Fatal(e)}
 if _,e=f.Write([]byte("metadata"));e!=nil{f.Close();t.Fatal(e)}
 if e=f.Chmod(0640);e!=nil{f.Close();t.Fatal(e)}
 if e=f.Close();e!=nil{t.Fatal(e)}
 st,e:=c.Lstat(p);if e!=nil||st.Mode().Perm()!=0640||st.Size()!=8{t.Fatal(st,e)}
 t.Log("pinned SFTP handle chmod 0640 after exclusive create verified by Lstat")
}

```
