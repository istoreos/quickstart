package storage

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/julienschmidt/httprouter"
)
func TestDockerMutationRoutesDenyReadOnlyBeforeProviderOrTaskAccess(t *testing.T){
	router:=httprouter.New();RegisterDockerRoutes(router,dockerapp.New(nil,nil,nil,dockerapp.Store{}))
	for path,body:=range map[string]string{"plans/":`{"kind":"migrate","resourceId":"any"}`,"apply/":`{"plan":{},"idempotencyKey":"eight-chars","confirmation":"any","acknowledged":true}`} {
		r:=httptest.NewRequest("POST","/cgi-bin/luci/istore/storage/v1/docker/"+path,strings.NewReader(body));r.Header.Set("X-Forwarded-Sid","read-only-unit-session");r=r.WithContext(inventory.WithWriteAccess(r.Context(),false));w:=httptest.NewRecorder();router.ServeHTTP(w,r)
		if !bytes.Contains(w.Body.Bytes(),[]byte("PERMISSION_DENIED")){t.Fatal(path,w.Body.String())}
	}
}
