package sandboxboot
import (
 "bytes"
 "context"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "github.com/istoreos/quickstart/backend/modules/storage/execution"
 "github.com/istoreos/quickstart/backend/modules/storage/ownership"
)
func TestE3CommitReadOnlyDiagnostic(t *testing.T) {
 boot, task := os.Getenv("QS_E3_COMMIT_BOOT"), os.Getenv("QS_E3_COMMIT_ROOT_TASK")
 if boot == "" { t.Skip("explicit dedicated E3 identity required") }
 if !baseUUIDPattern.MatchString(boot) || os.Geteuid()!=0 {t.Fatal("invalid native scope")}
 dmi,e:=os.ReadFile("/sys/class/dmi/id/product_serial");if e!=nil||strings.TrimSpace(string(dmi))!="QS-M5-ROOTMAINT-20261204"{t.Fatal("foreign guest")}
 actual,e:=os.ReadFile("/proc/sys/kernel/random/boot_id");if e!=nil||strings.TrimSpace(string(actual))!=boot{t.Fatal("foreign boot")}
 root,_,e:=(ownership.SandboxStore{}).Load();if e!=nil||root==nil||root.Phase!="active"||root.ObservedBootID!=boot||root.TaskID!=task||root.Pool.Source.Key!="serial:QS-M5-ROOTMAINT-BATC"{t.Fatal("original owner not verified")}
 paths:=[]string{ownership.SandboxPath,ownership.RootRecoveryPath,ownership.RootMaintenancePath,"/etc/config/fstab","/overlay/upper/etc/config/fstab",filepath.Join(BaseControl,"system-volumes.json"),baseGenerationPath,"/ext_overlay/.quickstart-root.json"}
 tasks,e:=filepath.Glob(filepath.Join(BaseControl,"tasks","*.json"));if e!=nil||len(tasks)==0{t.Fatal("original tasks unavailable")};paths=append(paths,tasks...)
 before:=make([][]byte,len(paths));for i,p:=range paths{before[i],e=os.ReadFile(p);if e!=nil{t.Fatal("original evidence unreadable",e)}}
 defer func(){for i,p:=range paths{after,e:=os.ReadFile(p);if e!=nil||!bytes.Equal(before[i],after){t.Errorf("read-only diagnostic changed original control: %s",p)}}}()
 e=execution.New(nil,filepath.Join(BaseControl,"tasks")).WithHostLease(context.Background(),func(ctx context.Context)error{return CheckCommitContent(ctx)})
 if e!=nil{t.Fatal(e)}
}
