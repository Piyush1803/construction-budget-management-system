package report

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGotenbergSendsFilesAndFields(t *testing.T) {
	var got map[string]string
	var files []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forms/chromium/convert/html" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		got = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			got[k] = v[0]
		}
		for _, fh := range r.MultipartForm.File["files"] {
			f, _ := fh.Open()
			b, _ := io.ReadAll(f)
			files = append(files, fh.Filename+"="+string(b))
		}
		_, _ = w.Write([]byte("%PDF-1.7 fake"))
	}))
	defer srv.Close()

	pdf, err := Gotenberg{URL: srv.URL + "/"}.PDF(context.Background(), []byte("<html>"), []Asset{{"charts.js", []byte("x")}}, "window.chartsReady === true")
	if err != nil || string(pdf) != "%PDF-1.7 fake" {
		t.Fatalf("PDF = %q, %v", pdf, err)
	}
	if len(files) != 2 || files[0] != "index.html=<html>" || files[1] != "charts.js=x" {
		t.Errorf("files = %v", files)
	}
	for k, v := range map[string]string{"paperWidth": "210mm", "paperHeight": "297mm", "printBackground": "true", "waitForExpression": "window.chartsReady === true"} {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestGotenbergErrors(t *testing.T) {
	if _, err := (Gotenberg{}).PDF(context.Background(), nil, nil, ""); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no URL: err = %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "chromium crashed", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	if _, err := (Gotenberg{URL: srv.URL}).PDF(context.Background(), []byte("x"), nil, ""); err == nil {
		t.Error("a 503 must be an error")
	}
}
