# P4 research-only Go probe and experimental patch

Baseline 2d2def5, no product modification committed. V3 is an exploratory root-only format normalization patch; it deliberately drops rather than executes or retains template metadata. Run only on disposable native lab with matching test fixture.

## Probe

```go
package native
import("context";"crypto/sha256";"fmt";"io";"os";"testing";"time"
incus "github.com/lxc/incus/v7/client"
"github.com/lxc/incus/v7/shared/api")
func TestPR208P4RealImage(t *testing.T){
 if os.Getenv("P4_NATIVE_LAB")!="1"{t.Skip("disposable native lab only")}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Minute);defer cancel()
 c,e:=incus.ConnectIncusUnix("/var/lib/incus/unix.socket",nil);if e!=nil{t.Fatal(e)}
 const fp="205c2df4e9f227077eab21e9d05b5dcc4173613c54740431aa4bab5e5a202e40"
 src,_,e:=c.GetImage(fp);if e!=nil||src.Public||src.Type!="container"{t.Fatal("unexpected image",e)}
 meta,e:=os.CreateTemp("/root/p4","sdk-meta-*");if e!=nil{t.Fatal(e)};defer os.Remove(meta.Name());defer meta.Close()
 root,e:=os.CreateTemp("/root/p4","sdk-root-*");if e!=nil{t.Fatal(e)};defer os.Remove(root.Name());defer root.Close()
 got,e:=c.GetImageFile(fp,incus.ImageFileRequest{MetaFile:meta,RootfsFile:root});if e!=nil{t.Fatal(e)}
 if got.Fingerprint!=fp||got.RootfsSize!=0||got.MetaSize!=src.Size{t.Fatal(got)}
 if _,e=meta.Seek(0,0);e!=nil{t.Fatal(e)};h:=sha256.New();n,e:=io.Copy(h,meta);if e!=nil||fmt.Sprintf("%x",h.Sum(nil))!=fp||n!=got.MetaSize{t.Fatal("digest mismatch",e)}
 t.Logf("pinned SDK export unified bytes=%d fingerprint=%s",n,fp)
 const id="c41e2080000000000000000000000001"
 out,e:=os.CreateTemp("/root/p4","projected-*");if e!=nil{t.Fatal(e)};defer os.Remove(out.Name());defer out.Close()
 if e=writePortableRootImage(ctx,meta,out,"",id,"image");e!=nil{t.Fatal("actual Go projector",e)}
 info,e:=out.Stat();if e!=nil{t.Fatal(e)};t.Logf("projected unified bytes=%d",info.Size())
 if _,e=out.Seek(0,0);e!=nil{t.Fatal(e)}
 op,e:=c.CreateImage(api.ImagesPost{ImagePut:api.ImagePut{Properties:map[string]string{imagePublicationKey:id}}},&incus.ImageCreateArgs{MetaFile:out,Type:"container"});if e!=nil{t.Fatal(e)}
 if e=op.Wait();e!=nil{t.Fatal(e)}
 fin:=op.Get();t.Logf("native operation=%s",fin.ID)
 newfp,_:=fin.Metadata["fingerprint"].(string);if newfp==""||newfp==fp{t.Fatal("not independent")}
 im,_,e:=c.GetImage(newfp);if e!=nil||! (OwnedImageIdentity{PublicationID:id,Fingerprint:newfp}).matches(im){t.Fatal("new private marker",e)}
 old,_,e:=c.GetImage(fp);if e!=nil||old.Properties[imagePublicationKey]==id{t.Fatal("source modified",e)}
 t.Logf("new independent fingerprint=%s marker=%s source unchanged",newfp,id)
}
```

## V3 patch

```diff
diff --git a/internal/native/backup_image.go b/internal/native/backup_image.go
index 9503a1f..c0a1a3f 100644
--- a/internal/native/backup_image.go
+++ b/internal/native/backup_image.go
@@ -14,6 +14,7 @@ import (

    incus "github.com/lxc/incus/v7/client"
    "github.com/lxc/incus/v7/shared/api"
+   "github.com/lxc/incus/v7/shared/osarch"
    "go.yaml.in/yaml/v4"
 )

@@ -158,7 +159,14 @@ func scanPortableRootPass(ctx context.Context, input io.ReadSeeker, output *tar.
            if yaml.Unmarshal(raw, &m) != nil {
                return result, archiveFormatError("ARCHIVE_IMAGE_METADATA")
            }
-           indexArch = m.Architecture
+           id, err := osarch.ArchitectureID(m.Architecture)
+           if err != nil {
+               return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
+           }
+           indexArch, err = osarch.ArchitectureName(id)
+           if err != nil {
+               return result, archiveFormatError("ARCHIVE_ARCHITECTURE")
+           }
            indexSeen = true
            continue
        }
@@ -202,6 +210,12 @@ func scanPortableRootPass(ctx context.Context, input io.ReadSeeker, output *tar.
            }
            continue
        }
+       if kind == "image" && (n == "templates" || strings.HasPrefix(n, "templates/")) {
+           if (n == "templates" && h.Typeflag != tar.TypeDir) || (n != "templates" && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg) {
+               return result, archiveFormatError("ARCHIVE_LAYOUT")
+           }
+           continue
+       }
        if n != rootPrefix && !strings.HasPrefix(n, rootPrefix+"/") {
            // Non-root metadata is not forwarded. Reject dependent data/optimized
            // streams rather than silently interpreting a different archive format.
diff --git a/internal/native/backup_image_test.go b/internal/native/backup_image_test.go
index a67d069..4d37402 100644
--- a/internal/native/backup_image_test.go
+++ b/internal/native/backup_image_test.go
@@ -116,7 +116,7 @@ func TestBackupRootImageProjection(t *testing.T) {
 func TestPortableImageArtifactProjection(t *testing.T) {
    ctx := context.Background()
    entries := []backupTestEntry{
-       {"metadata.yaml", "architecture: x86_64\nproperties:\n  old-owner: never-forward-this-metadata\n", "", tar.TypeReg},
+       {"metadata.yaml", "architecture: amd64\nproperties:\n  old-owner: never-forward-this-metadata\n", "", tar.TypeReg},
        {"rootfs/", "", "", tar.TypeDir},
        {"rootfs/root/", "", "", tar.TypeDir},
        {"rootfs/root/marker", "image-root", "", tar.TypeReg},
@@ -144,8 +144,30 @@ func TestPortableImageArtifactProjection(t *testing.T) {
        t.Fatal("original image metadata leaked", e)
    }
    bad := backupTestTar(t, append(entries, backupTestEntry{"templates/evil.tpl", "x", "", tar.TypeReg}))
-   if _, e = scanPortableRoot(ctx, bytes.NewReader(bad), nil, "", "image"); e == nil {
-       t.Fatal("template metadata accepted")
+   var projected bytes.Buffer
+   if e = writePortableRootImage(ctx, bytes.NewReader(bad), &projected, "", "0123456789abcdef0123456789abcdef", "image"); e != nil {
+       t.Fatal(e)
+   }
+   zr, e := gzip.NewReader(&projected)
+   if e != nil {
+       t.Fatal(e)
+   }
+   tr2 := tar.NewReader(zr)
+   for {
+       h, e := tr2.Next()
+       if e == io.EOF {
+           break
+       }
+       if e != nil {
+           t.Fatal(e)
+       }
+       if h.Name == "templates/evil.tpl" {
+           t.Fatal("template forwarded")
+       }
+   }
+   unsafe := backupTestTar(t, append(entries, backupTestEntry{"templates/link", "", "/etc/passwd", tar.TypeSymlink}))
+   if _, e = scanPortableRoot(ctx, bytes.NewReader(unsafe), nil, "", "image"); e == nil {
+       t.Fatal("template symlink accepted")
    }
 }

```
