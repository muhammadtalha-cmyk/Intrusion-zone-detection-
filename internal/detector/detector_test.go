package detector

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPContract(t *testing.T) {
	for _, body := range []string{`[{"x":0.1,"y":0.2,"w":0.2,"h":0.4,"score":0.9}]`, `[{"x":-1,"y":0.2,"w":0.2,"h":0.4,"score":0.9}]`, `invalid`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/detect" || r.Header.Get("Content-Type") != "image/jpeg" {
				t.Error("bad request")
			}
			fmt.Fprint(w, body)
		}))
		bs, e := NewHTTP(srv.URL).Detect(context.Background(), []byte("jpeg"))
		if body[0:5] == `[{"x"` && body[6] == '0' {
			if e != nil || len(bs) != 1 {
				t.Fatal("valid response", e)
			}
		} else if e == nil {
			t.Fatal("invalid response accepted")
		}
		srv.Close()
	}
}
