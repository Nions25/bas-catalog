package fetchx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestDecodeGB18030MislabeledGB2312(t *testing.T) {
	raw, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("工作电压 22.2V 电机"))
	if err != nil {
		t.Fatal(err)
	}
	text, enc, how := DecodeBytes(raw, "text/html; charset=gb2312")
	if !strings.Contains(text, "工作电压") {
		t.Errorf("decoded text lost Chinese: %q", text)
	}
	if enc != "gb18030" {
		t.Errorf("encoding = %q, want gb18030", enc)
	}
	if !strings.Contains(how, "gb") {
		t.Errorf("how = %q, want it to mention gb", how)
	}
}

func TestBrowserUAFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), "bas-catalog") {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte("<html><h1>ok</h1></html>"))
	}))
	defer srv.Close()
	res, err := (&Fetcher{Retries: 1, BrowserUA: true}).Do(srv.URL)
	if err != nil || res.Status != 200 || !strings.Contains(res.EncodingSource, "browser-ua") {
		t.Fatalf("fallback failed: %v %+v", err, res)
	}
	res, err = (&Fetcher{Retries: 1}).Do(srv.URL)
	if err == nil && res.Status == 200 {
		t.Fatal("without BrowserUA the crawler UA must stay")
	}
}
